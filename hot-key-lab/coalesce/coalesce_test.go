package coalesce

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// slowCall returns a call that takes d (or stops early if its context ends)
// and counts how many times it ran.
func slowCall(d time.Duration, runs *atomic.Int64) func(context.Context) (string, error) {
	return func(ctx context.Context) (string, error) {
		runs.Add(1)
		select {
		case <-time.After(d):
			return "messages", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

func TestConcurrentCallsShareOneRun(t *testing.T) {
	for _, mode := range []Mode{Leader, Detached} {
		g := &Group[string]{Mode: mode, Timeout: time.Second}
		var runs atomic.Int64
		var wg sync.WaitGroup
		var shared atomic.Int64
		for range 100 {
			wg.Go(func() {
				v, s, err := g.Do(context.Background(), "chan", slowCall(50*time.Millisecond, &runs))
				if err != nil || v != "messages" {
					t.Errorf("mode %d: got %q, %v", mode, v, err)
				}
				if s {
					shared.Add(1)
				}
			})
			time.Sleep(100 * time.Microsecond) // all arrive within ~10 ms, inside the 50 ms call
		}
		wg.Wait()
		if runs.Load() != 1 || shared.Load() != 99 {
			t.Errorf("mode %d: runs = %d, shared = %d; want 1 and 99", mode, runs.Load(), shared.Load())
		}
	}
}

func TestNotACache(t *testing.T) {
	g := &Group[string]{}
	var runs atomic.Int64
	for range 3 {
		g.Do(context.Background(), "chan", slowCall(time.Millisecond, &runs))
	}
	if runs.Load() != 3 {
		t.Errorf("runs = %d, want 3: calls that don't overlap must not be merged", runs.Load())
	}
}

func TestDifferentKeysDontMerge(t *testing.T) {
	g := &Group[string]{}
	var runs atomic.Int64
	var wg sync.WaitGroup
	for _, k := range []string{"a", "b", "c"} {
		wg.Go(func() { g.Do(context.Background(), k, slowCall(20*time.Millisecond, &runs)) })
	}
	wg.Wait()
	if runs.Load() != 3 {
		t.Errorf("runs = %d, want 3", runs.Load())
	}
}

func TestErrorIsShared(t *testing.T) {
	g := &Group[string]{}
	boom := errors.New("timeout")
	start := make(chan struct{})
	fn := func(context.Context) (string, error) { <-start; return "", boom }
	var wg sync.WaitGroup
	var failed atomic.Int64
	for range 10 {
		wg.Go(func() {
			if _, _, err := g.Do(context.Background(), "chan", fn); errors.Is(err, boom) {
				failed.Add(1)
			}
		})
	}
	time.Sleep(20 * time.Millisecond)
	close(start)
	wg.Wait()
	if failed.Load() != 10 {
		t.Errorf("%d of 10 callers got the error, want all 10", failed.Load())
	}
}

// The leader gives up after 10 ms; the call takes 50 ms. In Leader mode the
// patient callers lose their answer too. In Detached mode they don't.
func TestLeaderLeaving(t *testing.T) {
	for _, tc := range []struct {
		mode     Mode
		wantGood int64
	}{{Leader, 0}, {Detached, 5}} {
		g := &Group[string]{Mode: tc.mode, Timeout: time.Second}
		var runs, good atomic.Int64
		var wg sync.WaitGroup
		leaderCtx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		defer cancel()
		wg.Go(func() { g.Do(leaderCtx, "chan", slowCall(50*time.Millisecond, &runs)) })
		time.Sleep(time.Millisecond)
		for range 5 {
			wg.Go(func() {
				if _, _, err := g.Do(context.Background(), "chan", slowCall(50*time.Millisecond, &runs)); err == nil {
					good.Add(1)
				}
			})
		}
		wg.Wait()
		if good.Load() != tc.wantGood {
			t.Errorf("mode %d: %d patient callers succeeded, want %d", tc.mode, good.Load(), tc.wantGood)
		}
	}
}

func TestDetachedCancelsWhenEveryoneLeaves(t *testing.T) {
	g := &Group[string]{Mode: Detached, Timeout: time.Second}
	stopped := make(chan struct{})
	fn := func(ctx context.Context) (string, error) {
		<-ctx.Done()
		close(stopped)
		return "", ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	go g.Do(ctx, "chan", fn)
	time.Sleep(5 * time.Millisecond)
	cancel()
	select {
	case <-stopped:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("shared call kept running after its only caller left")
	}

	// A newcomer starts a fresh call rather than joining the cancelled one.
	var runs atomic.Int64
	if v, _, err := g.Do(context.Background(), "chan", slowCall(time.Millisecond, &runs)); err != nil || v != "messages" {
		t.Errorf("newcomer got %q, %v", v, err)
	}
}

func TestDetachedTimeout(t *testing.T) {
	g := &Group[string]{Mode: Detached, Timeout: 20 * time.Millisecond}
	var runs atomic.Int64
	_, _, err := g.Do(context.Background(), "chan", slowCall(time.Second, &runs))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the shared call's own timeout", err)
	}
}
