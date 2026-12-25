// Package coalesce merges identical requests that are in flight at the same
// time into one call, the way Discord's data services do for message reads.
//
// It is not a cache: once a call returns, the next request starts a new one.
package coalesce

import (
	"context"
	"sync"
	"time"
)

// Mode says whose context the shared call runs under.
type Mode int

const (
	// Leader runs the shared call under the first caller's context, as a plain
	// singleflight wrapper does. If that caller gives up, the call is
	// cancelled and everyone waiting on it gets the error.
	Leader Mode = iota

	// Detached runs the shared call under its own context with its own
	// timeout. A caller that gives up stops waiting without affecting the
	// others; the call is cancelled only when nobody is waiting any more.
	Detached
)

// Group merges calls by key.
type Group[T any] struct {
	Mode    Mode
	Timeout time.Duration // Detached only: limit for the shared call

	mu    sync.Mutex
	calls map[string]*call[T]
}

type call[T any] struct {
	done    chan struct{}
	val     T
	err     error
	waiters int                // Detached: callers still waiting
	cancel  context.CancelFunc // Detached: cancels the shared call
}

// Do returns the result of fn for key. If a call for key is already in
// flight, Do waits for it instead of calling fn again; shared reports that.
func (g *Group[T]) Do(ctx context.Context, key string, fn func(context.Context) (T, error)) (v T, shared bool, err error) {
	g.mu.Lock()
	if c, ok := g.calls[key]; ok {
		c.waiters++
		g.mu.Unlock()
		v, err = g.wait(ctx, key, c)
		return v, true, err
	}
	if g.calls == nil {
		g.calls = map[string]*call[T]{}
	}
	c := &call[T]{done: make(chan struct{}), waiters: 1}
	callCtx := ctx
	if g.Mode == Detached {
		callCtx, c.cancel = context.WithTimeout(context.WithoutCancel(ctx), g.Timeout)
	}
	g.calls[key] = c
	g.mu.Unlock()

	go func() {
		c.val, c.err = fn(callCtx)
		g.mu.Lock()
		if g.calls[key] == c {
			delete(g.calls, key)
		}
		g.mu.Unlock()
		if c.cancel != nil {
			c.cancel()
		}
		close(c.done)
	}()
	v, err = g.wait(ctx, key, c)
	return v, false, err
}

func (g *Group[T]) wait(ctx context.Context, key string, c *call[T]) (T, error) {
	select {
	case <-c.done:
		return c.val, c.err
	case <-ctx.Done():
		if g.Mode == Detached {
			g.mu.Lock()
			c.waiters--
			if c.waiters == 0 {
				// Nobody wants the answer: stop the call, and make sure a
				// newcomer starts a fresh one instead of joining this one.
				if g.calls[key] == c {
					delete(g.calls, key)
				}
				c.cancel()
			}
			g.mu.Unlock()
		}
		var zero T
		return zero, ctx.Err()
	}
}
