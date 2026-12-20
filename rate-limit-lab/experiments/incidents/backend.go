package main

import (
	"context"
	"math"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/darshan-balar/engineering-labs/rate-limit-lab/limiter"
)

// The API: POST /orders (critical), GET /orders (normal), GET /report (sheddable).
// The caller's API key names the tenant.
const apiKeyHeader = "X-API-Key"

func Classify(r *http.Request) (string, limiter.Class) {
	tenant := r.Header.Get(apiKeyHeader)
	switch {
	case r.Method == http.MethodPost:
		return tenant, limiter.Critical
	case r.URL.Path == "/report":
		return tenant, limiter.Sheddable
	default:
		return tenant, limiter.Normal
	}
}

type BackendConfig struct {
	Workers  int
	Queue    int                             // requests that can wait for a worker; more get 503
	Cost     map[limiter.Class]time.Duration // worker time per request
	DropGone bool                            // skip queued requests whose caller has gone
}

// Backend is the API's server: a fixed pool of workers behind one FIFO queue.
// Like many real servers it does queued work even after the caller has given
// up, unless DropGone is set.
type Backend struct {
	cfg   BackendConfig
	queue chan *job
	busy  atomic.Int64
	slow  atomic.Uint64 // float64 bits: work takes this many times longer
	quit  chan struct{}
	wg    sync.WaitGroup

	mu   sync.Mutex
	wait time.Duration // moving average of how long requests waited for a worker
	util float64       // moving average of busy workers / all workers
}

type job struct {
	class   limiter.Class
	ctx     context.Context
	queued  time.Time
	dropped bool
	done    chan struct{}
}

func NewBackend(cfg BackendConfig) *Backend {
	b := &Backend{cfg: cfg, queue: make(chan *job, cfg.Queue), quit: make(chan struct{})}
	b.SetSlowdown(1)
	for range cfg.Workers {
		b.wg.Go(b.work)
	}
	b.wg.Go(b.sample)
	return b
}

func (b *Backend) Close() {
	close(b.quit)
	b.wg.Wait()
}

func (b *Backend) SetSlowdown(f float64) { b.slow.Store(math.Float64bits(f)) }
func (b *Backend) slowdown() float64     { return math.Float64frombits(b.slow.Load()) }

// Busy and Queued give the state right now; Utilization and QueueWait are
// smoothed over about a second.
func (b *Backend) Busy() int   { return int(b.busy.Load()) }
func (b *Backend) Queued() int { return len(b.queue) }

func (b *Backend) Utilization() float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.util
}

func (b *Backend) QueueWait() time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.wait
}

func (b *Backend) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_, class := Classify(r)
	j := &job{class: class, ctx: r.Context(), queued: time.Now(), done: make(chan struct{})}
	select {
	case b.queue <- j:
	default:
		http.Error(w, "queue full", http.StatusServiceUnavailable)
		return
	}
	select {
	case <-j.done:
		if j.dropped {
			http.Error(w, "caller gone", http.StatusServiceUnavailable)
		}
	case <-r.Context().Done():
		// The caller gave up. The job stays in the queue.
	}
}

func (b *Backend) work() {
	for {
		select {
		case <-b.quit:
			return
		case j := <-b.queue:
			waited := time.Since(j.queued)
			b.mu.Lock()
			b.wait += (waited - b.wait) / 20
			b.mu.Unlock()
			if b.cfg.DropGone && j.ctx.Err() != nil {
				j.dropped = true
				close(j.done)
				continue
			}
			b.busy.Add(1)
			time.Sleep(time.Duration(float64(b.cfg.Cost[j.class]) * b.slowdown()))
			b.busy.Add(-1)
			close(j.done)
		}
	}
}

func (b *Backend) sample() {
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-b.quit:
			return
		case <-t.C:
			u := float64(b.busy.Load()) / float64(b.cfg.Workers)
			b.mu.Lock()
			b.util += (u - b.util) / 10
			b.mu.Unlock()
		}
	}
}
