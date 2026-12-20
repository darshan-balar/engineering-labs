package limiter

import "sync"

// ConcurrencyLimiter caps how many requests per key are in progress at once.
// Per tenant it is Stripe's concurrent requests limiter. With one shared key for
// all non-critical traffic it is Stripe's fleet usage load shedder.
type ConcurrencyLimiter struct {
	limit int
	mu    sync.Mutex
	n     map[string]int
}

func NewConcurrencyLimiter(limit int) *ConcurrencyLimiter {
	return &ConcurrencyLimiter{limit: limit, n: map[string]int{}}
}

// Acquire takes a slot for key. Call Release when the request is done.
func (c *ConcurrencyLimiter) Acquire(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.n[key] >= c.limit {
		return false
	}
	c.n[key]++
	return true
}

func (c *ConcurrencyLimiter) Release(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.n[key]--
	if c.n[key] <= 0 {
		delete(c.n, key)
	}
}
