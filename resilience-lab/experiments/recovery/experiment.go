package main

import (
	"context"
	"fmt"
	"math/rand/v2"
	"sync"
	"time"
)

type Config struct {
	Server                ServerConfig
	Rate                  float64 // new payments per second
	Before, Outage, After time.Duration
}

// DefaultConfig gives a server that can do 100 payments/sec and receives 80.
func DefaultConfig() Config {
	return Config{
		Server: ServerConfig{
			Workers:   10,
			Queue:     300,
			Service:   100 * time.Millisecond,
			Duplicate: 100 * time.Millisecond,
		},
		Rate:   80,
		Before: 10 * time.Second,
		Outage: 20 * time.Second,
		After:  60 * time.Second,
	}
}

// Policies returns the strategies to compare, each with fresh state.
func Policies() []Policy {
	const timeout = time.Second
	backoff := FullJitter(200*time.Millisecond, 5*time.Second)
	return []Policy{
		{Name: "no retries", MaxAttempts: 1, Timeout: timeout},
		{Name: "immediate retries", MaxAttempts: 4, Timeout: timeout},
		{Name: "backoff + jitter", MaxAttempts: 4, Timeout: timeout, Backoff: backoff},
		{Name: "backoff + jitter + budget", MaxAttempts: 4, Timeout: timeout, Backoff: backoff, Budget: NewBudget(50, 0.1)},
	}
}

// Second counts one second of a run.
type Second struct {
	Started   int // payments that started in this second
	Succeeded int // how many of those succeeded in the end
	Calls     int // requests sent in this second, including retries
}

type Result struct {
	Seconds                  []Second
	Calls                    int // all requests, including retries sent after the last second
	ChargedTwice             int
	ChargedButReportedFailed int // charged, although every attempt failed for the caller
}

func (r Result) Totals() (started, succeeded, calls int) {
	for _, s := range r.Seconds {
		started += s.Started
		succeeded += s.Succeeded
	}
	return started, succeeded, r.Calls
}

// Run sends steady traffic through one policy, with an outage in the middle.
// New payments keep arriving whether or not earlier ones succeeded.
func Run(cfg Config, p Policy, s *Server, send Sender) Result {
	total := cfg.Before + cfg.Outage + cfg.After
	r := Result{Seconds: make([]Second, int(total/time.Second))}
	var mu sync.Mutex // guards r and failed
	var failed []string
	start := time.Now()

	countingSend := func(ctx context.Context, id string) error {
		mu.Lock()
		r.Calls++
		if i := int(time.Since(start) / time.Second); i < len(r.Seconds) {
			r.Seconds[i].Calls++
		}
		mu.Unlock()
		return send(ctx, id)
	}

	var wg sync.WaitGroup
	if cfg.Outage > 0 {
		wg.Go(func() {
			time.Sleep(cfg.Before)
			s.SetDown(true)
			time.Sleep(cfg.Outage)
			s.SetDown(false)
		})
	}

	rng := rand.New(rand.NewPCG(1, 1)) // the same arrival times for every policy
	payments := 0
	for at := time.Duration(0); ; payments++ {
		at += time.Duration(rng.ExpFloat64() / cfg.Rate * float64(time.Second))
		if at >= total {
			break
		}
		time.Sleep(at - time.Since(start))
		id, second := fmt.Sprintf("tx-%d", payments), int(at/time.Second)
		wg.Go(func() {
			err := p.Pay(context.Background(), id, countingSend)
			mu.Lock()
			defer mu.Unlock()
			r.Seconds[second].Started++
			if err == nil {
				r.Seconds[second].Succeeded++
			} else {
				failed = append(failed, id)
			}
		})
	}
	wg.Wait()
	for !s.Idle() { // let the server finish abandoned work before checking charges
		time.Sleep(50 * time.Millisecond)
	}

	for i := range payments {
		if s.Charges(fmt.Sprintf("tx-%d", i)) > 1 {
			r.ChargedTwice++
		}
	}
	for _, id := range failed {
		if s.Charges(id) > 0 {
			r.ChargedButReportedFailed++
		}
	}
	return r
}

// RecoveryTime returns how many seconds after the outage the service was healthy
// again: the start of the first window in which at least 99% of payments succeed.
func RecoveryTime(series []Second, outageEnd, window int) (int, bool) {
	for i := outageEnd; i+window <= len(series); i++ {
		started, succeeded := 0, 0
		for _, s := range series[i : i+window] {
			started += s.Started
			succeeded += s.Succeeded
		}
		if succeeded*100 >= started*99 {
			return i - outageEnd, true
		}
	}
	return 0, false
}
