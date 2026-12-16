package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

func TestServerChargesOnceWhenRetryArrivesAfterFirstFinished(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewServer(ServerConfig{Workers: 2, Queue: 10, Service: 100 * time.Millisecond, Duplicate: 100 * time.Millisecond})
		defer s.Close()
		for range 2 {
			if err := s.Pay(t.Context(), "tx1"); err != nil {
				t.Fatalf("Pay = %v, want success", err)
			}
		}
		if got := s.Charges("tx1"); got != 1 {
			t.Errorf("charges = %d, want 1", got)
		}
	})
}

func TestServerChargesOnceWhenRetryArrivesWhileFirstIsRunning(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewServer(ServerConfig{Workers: 2, Queue: 10, Service: 100 * time.Millisecond, Duplicate: 100 * time.Millisecond})
		defer s.Close()
		first := make(chan error, 1)
		go func() { first <- s.Pay(t.Context(), "tx1") }()
		time.Sleep(50 * time.Millisecond) // the first attempt is now halfway through
		if err := s.Pay(t.Context(), "tx1"); err != nil {
			t.Errorf("retry = %v, want success", err)
		}
		if err := <-first; err != nil {
			t.Errorf("first = %v, want success", err)
		}
		if got := s.Charges("tx1"); got != 1 {
			t.Errorf("charges = %d, want 1", got)
		}
	})
}

func TestServerStillChargesAfterCallerTimesOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewServer(ServerConfig{Workers: 1, Queue: 10, Service: 100 * time.Millisecond})
		defer s.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
		defer cancel()
		if err := s.Pay(ctx, "tx1"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Pay = %v, want deadline exceeded", err)
		}
		time.Sleep(time.Second)
		if got := s.Charges("tx1"); got != 1 {
			t.Errorf("charges = %d, want 1: the work finishes even though nobody is waiting", got)
		}
	})
}

func TestServerRejectsWhenQueueIsFull(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewServer(ServerConfig{Workers: 1, Queue: 1, Service: time.Second})
		defer s.Close()
		for _, id := range []string{"running", "queued"} {
			go s.Pay(t.Context(), id)
			synctest.Wait()
		}
		if err := s.Pay(t.Context(), "extra"); !errors.Is(err, ErrOverloaded) {
			t.Errorf("Pay = %v, want ErrOverloaded", err)
		}
		time.Sleep(5 * time.Second)
	})
}

func TestServerDoesNoWorkDuringOutage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewServer(ServerConfig{Workers: 1, Queue: 10, Service: 100 * time.Millisecond})
		defer s.Close()
		s.SetDown(true)
		done := make(chan error, 1)
		go func() { done <- s.Pay(t.Context(), "tx1") }()
		time.Sleep(20 * time.Second)
		if got := s.Charges("tx1"); got != 0 {
			t.Errorf("charges during outage = %d, want 0", got)
		}
		s.SetDown(false)
		if err := <-done; err != nil {
			t.Errorf("after outage = %v, want success", err)
		}
	})
}

func TestServerHandlesKnownDuplicateAtDuplicateCost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewServer(ServerConfig{Workers: 1, Queue: 10, Service: 100 * time.Millisecond, Duplicate: 10 * time.Millisecond})
		defer s.Close()
		s.Pay(t.Context(), "tx1")
		start := time.Now()
		s.Pay(t.Context(), "tx1")
		if got := time.Since(start); got != 10*time.Millisecond {
			t.Errorf("duplicate took %v, want 10ms", got)
		}
	})
}

func TestHTTPStatusCodes(t *testing.T) {
	s := NewServer(ServerConfig{Workers: 1, Queue: 1, Service: time.Millisecond})
	defer s.Close()
	ts := httptest.NewServer(s)
	defer ts.Close()
	send := HTTPSender(ts.Client(), ts.URL)
	if err := send(t.Context(), "tx1"); err != nil {
		t.Errorf("send = %v, want success", err)
	}
	if got := s.Charges("tx1"); got != 1 {
		t.Errorf("charges = %d, want 1", got)
	}

	s.SetDown(true)
	for _, id := range []string{"a", "b", "c"} {
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		send(ctx, id)
	}
	if err := send(t.Context(), "extra"); !errors.Is(err, ErrOverloaded) {
		t.Errorf("send to full server = %v, want ErrOverloaded", err)
	}

	resp, err := ts.Client().Post(ts.URL, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("missing transaction ID = %d, want 400", resp.StatusCode)
	}
}
