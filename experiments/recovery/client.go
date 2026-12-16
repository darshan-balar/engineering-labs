package main

import (
	"context"
	"math"
	"math/rand/v2"
	"sync"
	"time"
)

// Sender makes one attempt at a payment.
type Sender func(ctx context.Context, id string) error

// Policy decides how a client retries a payment.
type Policy struct {
	Name        string
	MaxAttempts int
	Timeout     time.Duration                 // per attempt
	Backoff     func(retry int) time.Duration // wait before retry 1, 2, ...; nil means no wait
	Budget      *Budget                       // nil means unlimited retries
}

// Pay tries a payment until it succeeds or the policy says stop. Every attempt
// uses the same transaction ID. An error means "unknown", not "not charged".
func (p Policy) Pay(ctx context.Context, id string, send Sender) error {
	for attempt := 1; ; attempt++ {
		attemptCtx, cancel := context.WithTimeout(ctx, p.Timeout)
		err := send(attemptCtx, id)
		cancel()
		if err == nil {
			if p.Budget != nil {
				p.Budget.Earn()
			}
			return nil
		}
		if attempt >= p.MaxAttempts || (p.Budget != nil && !p.Budget.Spend()) {
			return err
		}
		if p.Backoff != nil {
			time.Sleep(p.Backoff(attempt))
		}
	}
}

// Budget is a token bucket shared by all payments of one client. A retry costs
// one token and a success earns part of one. First attempts are always free.
type Budget struct {
	mu               sync.Mutex
	tokens, max, per int // in thousandths, because ten times 0.1 is not 1 in floating point
}

func NewBudget(max, perSuccess float64) *Budget {
	m := int(math.Round(max * 1000))
	return &Budget{tokens: m, max: m, per: int(math.Round(perSuccess * 1000))}
}

func (b *Budget) Spend() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.tokens < 1000 {
		return false
	}
	b.tokens -= 1000
	return true
}

func (b *Budget) Earn() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.tokens = min(b.max, b.tokens+b.per)
}

// FullJitter waits a random time between 0 and min(limit, base * 2^(retry-1)).
func FullJitter(base, limit time.Duration) func(int) time.Duration {
	return func(retry int) time.Duration {
		ceiling := base
		for i := 1; i < retry && ceiling < limit; i++ {
			ceiling *= 2
		}
		return rand.N(min(limit, ceiling) + 1)
	}
}
