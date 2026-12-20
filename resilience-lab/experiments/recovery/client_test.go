package main

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

// failing returns a sender that fails the first n calls, and counts calls.
func failing(n int, calls *int) Sender {
	return func(context.Context, string) error {
		*calls++
		if *calls <= n {
			return errors.New("failed")
		}
		return nil
	}
}

func TestPolicyStopsAfterFirstSuccess(t *testing.T) {
	calls := 0
	p := Policy{MaxAttempts: 4, Timeout: time.Second}
	if err := p.Pay(t.Context(), "tx1", failing(2, &calls)); err != nil {
		t.Errorf("Pay = %v, want success", err)
	}
	if calls != 3 {
		t.Errorf("calls = %d, want 3", calls)
	}
}

func TestPolicyGivesUpAfterMaxAttempts(t *testing.T) {
	calls := 0
	p := Policy{MaxAttempts: 4, Timeout: time.Second}
	if err := p.Pay(t.Context(), "tx1", failing(99, &calls)); err == nil {
		t.Error("Pay succeeded, want the last error")
	}
	if calls != 4 {
		t.Errorf("calls = %d, want 4", calls)
	}
}

func TestPolicyReusesTransactionID(t *testing.T) {
	var ids []string
	p := Policy{MaxAttempts: 3, Timeout: time.Second}
	p.Pay(t.Context(), "tx1", func(_ context.Context, id string) error {
		ids = append(ids, id)
		return errors.New("failed")
	})
	if len(ids) != 3 || ids[0] != "tx1" || ids[1] != "tx1" || ids[2] != "tx1" {
		t.Errorf("ids = %v, want tx1 three times", ids)
	}
}

func TestPolicyTimesOutEachAttempt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := Policy{MaxAttempts: 2, Timeout: time.Second}
		start := time.Now()
		err := p.Pay(t.Context(), "tx1", func(ctx context.Context, _ string) error {
			<-ctx.Done()
			return ctx.Err()
		})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Pay = %v, want deadline exceeded", err)
		}
		if got := time.Since(start); got != 2*time.Second {
			t.Errorf("took %v, want 2s", got)
		}
	})
}

func TestPolicyWaitsBetweenAttempts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		p := Policy{MaxAttempts: 3, Timeout: time.Second, Backoff: func(retry int) time.Duration {
			return time.Duration(retry) * time.Second
		}}
		start := time.Now()
		p.Pay(t.Context(), "tx1", failing(99, &calls))
		if got := time.Since(start); got != 3*time.Second { // 1s before retry 1, 2s before retry 2
			t.Errorf("took %v, want 3s", got)
		}
	})
}

func TestEmptyBudgetStopsRetriesButNotFirstAttempts(t *testing.T) {
	p := Policy{MaxAttempts: 4, Timeout: time.Second, Budget: NewBudget(2, 0.1)}
	calls := 0
	p.Pay(t.Context(), "tx1", failing(99, &calls))
	if calls != 3 {
		t.Errorf("first payment made %d calls, want 3 (1 + 2 budgeted retries)", calls)
	}
	calls = 0
	p.Pay(t.Context(), "tx2", failing(99, &calls))
	if calls != 1 {
		t.Errorf("second payment made %d calls, want 1", calls)
	}
}

func TestTenSuccessesEarnOneRetry(t *testing.T) {
	b := NewBudget(1, 0.1)
	if !b.Spend() || b.Spend() {
		t.Fatal("a budget of 1 should allow exactly one retry")
	}
	for range 9 {
		b.Earn()
	}
	if b.Spend() {
		t.Error("9 successes earned a retry, want 10")
	}
	b.Earn()
	if !b.Spend() {
		t.Error("10 successes did not earn a retry")
	}
}

func TestBudgetDoesNotGrowPastItsMaximum(t *testing.T) {
	b := NewBudget(1, 0.1)
	for range 100 {
		b.Earn()
	}
	if !b.Spend() || b.Spend() {
		t.Error("want exactly one retry from a full budget of 1")
	}
}

func TestPolicyEarnsBudgetOnSuccess(t *testing.T) {
	b := NewBudget(1, 1)
	b.Spend()
	calls := 0
	Policy{MaxAttempts: 1, Timeout: time.Second, Budget: b}.Pay(t.Context(), "tx1", failing(0, &calls))
	if !b.Spend() {
		t.Error("a successful payment did not refill the budget")
	}
}

func TestFullJitterStaysInRangeAndVaries(t *testing.T) {
	backoff := FullJitter(100*time.Millisecond, time.Second)
	for retry, limit := range map[int]time.Duration{1: 100 * time.Millisecond, 2: 200 * time.Millisecond, 10: time.Second, 200: time.Second} {
		seen := map[time.Duration]bool{}
		var largest time.Duration
		for range 1000 {
			d := backoff(retry)
			if d < 0 || d > limit {
				t.Fatalf("retry %d: delay %v outside 0..%v", retry, d, limit)
			}
			seen[d] = true
			largest = max(largest, d)
		}
		if len(seen) < 100 || largest < limit*8/10 {
			t.Errorf("retry %d: %d distinct delays up to %v, want them spread over 0..%v", retry, len(seen), largest, limit)
		}
	}
}
