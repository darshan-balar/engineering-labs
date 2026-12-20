package limiter

import (
	"sync"
	"time"
)

// RateLimiter is a token bucket per key, stored as a single timestamp per key
// (GCRA, as in Brandur Leach's "Rate Limiting, Cells, and GCRA"). A key can send
// burst requests at once, then rate per second.
type RateLimiter struct {
	interval  time.Duration // time to earn one token back
	tolerance time.Duration // interval × burst
	now       func() time.Time

	mu  sync.Mutex
	tat map[string]time.Time // theoretical arrival time: when the key's bucket is full again
}

func NewRateLimiter(rate float64, burst int) *RateLimiter {
	interval := time.Duration(float64(time.Second) / rate)
	return &RateLimiter{
		interval:  interval,
		tolerance: interval * time.Duration(burst),
		now:       time.Now,
		tat:       map[string]time.Time{},
	}
}

// Allow takes one token for key. If there is none, it returns false and how long
// until there will be one.
func (l *RateLimiter) Allow(key string) (bool, time.Duration) {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	tat := l.tat[key]
	if tat.Before(now) {
		tat = now
	}
	next := tat.Add(l.interval)
	if wait := next.Add(-l.tolerance).Sub(now); wait > 0 {
		return false, wait
	}
	l.tat[key] = next
	return true, 0
}
