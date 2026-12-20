package limiter

import (
	"math"
	"net/http"
	"strconv"
	"time"
)

// Shedder decides from the state of the whole server, not one tenant.
type Shedder interface{ Shed(Class) bool }

// Config chooses which checks run. Nil fields are skipped. Checks run in the
// order of the fields, cheapest and most specific first.
type Config struct {
	Global         *RateLimiter        // one bucket for everyone: the naive version
	TenantRate     *RateLimiter        // Stripe's request rate limiter
	TenantInFlight *ConcurrencyLimiter // Stripe's concurrent requests limiter
	Reserve        *ConcurrencyLimiter // Stripe's fleet usage load shedder: caps non-critical requests in flight
	Shedder        Shedder             // last line of defense

	// Shadow logs what would be rejected but lets everything through: Stripe's
	// dark launch, Uber's shadow mode.
	Shadow   bool
	OnReject func(Rejection)
}

type Rejection struct {
	Check  string
	Tenant string
	Class  Class
	Shadow bool
}

// Classify names the tenant and class of a request.
type Classify func(*http.Request) (tenant string, class Class)

// Middleware runs the checks in cfg before next. A rate or concurrency limit
// per tenant answers 429 (you sent too much); a load shedder answers 503 (we are
// overloaded). Both set Retry-After. A check that panics lets the request
// through: a broken limiter must not take the API down.
func Middleware(cfg Config, classify Classify, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tenant, class := classify(r)
		var release []func()
		defer func() {
			for _, f := range release {
				f()
			}
		}()

		// rejected reports whether the request was turned away.
		rejected := func(check string, code int, retryAfter time.Duration) bool {
			if cfg.OnReject != nil {
				cfg.OnReject(Rejection{Check: check, Tenant: tenant, Class: class, Shadow: cfg.Shadow})
			}
			if cfg.Shadow {
				return false
			}
			w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(retryAfter.Seconds())))))
			http.Error(w, check, code)
			return true
		}
		rateLimited := func(l *RateLimiter, key, check string) bool {
			var wait time.Duration
			ok := allow(func() bool {
				var ok bool
				ok, wait = l.Allow(key)
				return ok
			})
			return !ok && rejected(check, http.StatusTooManyRequests, wait)
		}
		noSlot := func(l *ConcurrencyLimiter, key, check string, code int) bool {
			if allow(func() bool { return l.Acquire(key) }) {
				release = append(release, func() { l.Release(key) })
				return false
			}
			return rejected(check, code, time.Second)
		}

		if cfg.Global != nil && rateLimited(cfg.Global, "", "global rate") {
			return
		}
		if cfg.TenantRate != nil && rateLimited(cfg.TenantRate, tenant, "tenant rate") {
			return
		}
		if cfg.TenantInFlight != nil && noSlot(cfg.TenantInFlight, tenant, "tenant concurrency", http.StatusTooManyRequests) {
			return
		}
		if cfg.Reserve != nil && class != Critical && noSlot(cfg.Reserve, "non-critical", "reserve", http.StatusServiceUnavailable) {
			return
		}
		if cfg.Shedder != nil && !allow(func() bool { return !cfg.Shedder.Shed(class) }) &&
			rejected("shedder", http.StatusServiceUnavailable, time.Second) {
			return
		}
		next.ServeHTTP(w, r)
	})
}

// allow runs one check and treats a panic as "allow" (fail open).
func allow(check func() bool) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = true
		}
	}()
	return check()
}
