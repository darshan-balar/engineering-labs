package limiter

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }
func newClock() *clock                   { return &clock{t: time.Unix(1_000_000, 0)} }
func fixedUtil(u float64) func() float64 { return func() float64 { return u } }
func neverRand() float64                 { return 0.999999 }
func alwaysRand() float64                { return 0 }

func TestRateLimiterBurstThenRate(t *testing.T) {
	c := newClock()
	l := NewRateLimiter(10, 5)
	l.now = c.now
	for i := range 5 {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("request %d of the burst was rejected", i+1)
		}
	}
	ok, wait := l.Allow("a")
	if ok || wait != 100*time.Millisecond {
		t.Fatalf("6th request: got ok=%v wait=%v, want rejected with 100ms wait", ok, wait)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("another key shares the bucket")
	}
	c.advance(100 * time.Millisecond)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("no token after one interval")
	}
	if ok, _ := l.Allow("a"); ok {
		t.Fatal("two tokens after one interval")
	}
	// Idle for a long time: the bucket refills to burst, not beyond.
	c.advance(time.Hour)
	allowed := 0
	for range 20 {
		if ok, _ := l.Allow("a"); ok {
			allowed++
		}
	}
	if allowed != 5 {
		t.Fatalf("after idling, %d requests allowed at once, want 5", allowed)
	}
}

func TestConcurrencyLimiter(t *testing.T) {
	l := NewConcurrencyLimiter(2)
	for range 2 {
		if !l.Acquire("a") {
			t.Fatal("rejected under the limit")
		}
	}
	if l.Acquire("a") {
		t.Fatal("allowed over the limit")
	}
	if !l.Acquire("b") {
		t.Fatal("another key shares the limit")
	}
	l.Release("a")
	if !l.Acquire("a") {
		t.Fatal("slot not released")
	}
}

// secondsUntil steps the shedder one second at a time and returns how long the
// amount takes to reach target. Shedding starts once the amount passes 0.
func secondsUntil(s *UtilizationShedder, c *clock, target float64) int {
	s.Amount()
	for sec := 1; sec <= 1000; sec++ {
		c.advance(time.Second)
		if s.Amount() >= target-1e-9 {
			return sec
		}
	}
	return -1
}

func newTestShedder(u float64) (*UtilizationShedder, *clock) {
	c := newClock()
	s := NewUtilizationShedder(fixedUtil(u))
	s.now = c.now
	return s, c
}

func TestUtilizationShedderTiming(t *testing.T) {
	// From rest at full utilization: 28 s before any shedding, then 60 s more
	// until all sheddable traffic is dropped (amount 0.5).
	s, c := newTestShedder(1)
	if got := secondsUntil(s, c, 0); got != 28 {
		t.Errorf("full utilization: shedding starts after %d s, want 28", got)
	}
	if got := secondsUntil(s, c, 0.5); got != 60 {
		t.Errorf("then %d s more to shed all sheddable traffic, want 60", got)
	}

	// Inside the dead zone the amount does not move.
	s, c = newTestShedder(0.75)
	if got := secondsUntil(s, c, 0); got != -1 {
		t.Errorf("utilization 0.75 started shedding after %d s", got)
	}
}

// The gist sets RESTING_SHED_AMOUNT = -NUMBER_OF_SECONDS_BEFORE_SHEDDING_STARTS /
// NUMBER_OF_SECONDS_TO_SHED_ALL_TRAFFIC, i.e. -28 / 120 on integers. Ruby rounds
// integer division down, so the value is -1 (checked with `ruby -e 'p(-28/120)'`).
// A server resting there waits far longer before it sheds.
func TestGistIntegerDivision(t *testing.T) {
	for _, tc := range []struct {
		util              float64
		intended, withBug int
	}{
		{util: 1, intended: 28, withBug: 120},
		{util: 0.9, intended: 56, withBug: 240},
	} {
		s, c := newTestShedder(tc.util)
		if got := secondsUntil(s, c, 0); got != tc.intended {
			t.Errorf("utilization %.1f, intended resting value: %d s, want %d", tc.util, got, tc.intended)
		}
		s, c = newTestShedder(tc.util)
		s.Resting, s.amount = -1, -1
		if got := secondsUntil(s, c, 0); got != tc.withBug {
			t.Errorf("utilization %.1f, gist's resting value -1: %d s, want %d", tc.util, got, tc.withBug)
		}
	}
}

func TestUtilizationShedderOrder(t *testing.T) {
	s, c := newTestShedder(0.75) // dead zone: the amount stays where we put it
	s.rand = alwaysRand
	s.Resting, s.amount = 0, 0.5 // all sheddable, no normal traffic
	s.Amount()
	c.advance(time.Millisecond)
	if !s.Shed(Sheddable) || s.Shed(Normal) || s.Shed(Critical) {
		t.Error("at amount 0.5, want only sheddable traffic dropped")
	}
	s.amount = 1
	if !s.Shed(Normal) || s.Shed(Critical) {
		t.Error("at amount 1, want normal traffic dropped and critical kept")
	}
	s.rand = neverRand
	s.amount = 0.25 // sheddable dropped with probability 0.5
	if s.Shed(Sheddable) {
		t.Error("dropped although the random draw was above the probability")
	}
}

func TestDeadlineShedder(t *testing.T) {
	wait := 200 * time.Millisecond
	d := NewDeadlineShedder(func() time.Duration { return wait }, map[Class]time.Duration{
		Critical: 500 * time.Millisecond, Normal: 150 * time.Millisecond, Sheddable: 50 * time.Millisecond,
	})
	if d.Shed(Critical) || !d.Shed(Normal) || !d.Shed(Sheddable) {
		t.Error("200ms wait: want normal and sheddable shed, critical kept")
	}
	wait = 0
	if d.Shed(Sheddable) {
		t.Error("shed with an empty queue")
	}
}

func classifyHeader(r *http.Request) (string, Class) {
	if r.Method == http.MethodPost {
		return r.Header.Get("Tenant"), Critical
	}
	return r.Header.Get("Tenant"), Normal
}

func do(h http.Handler, method, tenant string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/", nil)
	req.Header.Set("Tenant", tenant)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

var ok = http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})

func TestMiddlewareStatusCodes(t *testing.T) {
	h := Middleware(Config{TenantRate: NewRateLimiter(1, 1)}, classifyHeader, ok)
	if rec := do(h, "GET", "a"); rec.Code != 200 {
		t.Fatalf("first request: %d", rec.Code)
	}
	rec := do(h, "GET", "a")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "1" {
		t.Fatalf("over the tenant rate: got %d, Retry-After %q; want 429 and 1", rec.Code, rec.Header().Get("Retry-After"))
	}

	reserve := NewConcurrencyLimiter(0) // no room at all for non-critical traffic
	h = Middleware(Config{Reserve: reserve}, classifyHeader, ok)
	if rec := do(h, "GET", "a"); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("non-critical over the reserve: got %d, want 503", rec.Code)
	}
	if rec := do(h, "POST", "a"); rec.Code != 200 {
		t.Fatalf("critical request blocked by the reserve: %d", rec.Code)
	}
}

func TestMiddlewareReleasesSlots(t *testing.T) {
	l := NewConcurrencyLimiter(1)
	h := Middleware(Config{TenantInFlight: l}, classifyHeader, ok)
	for range 3 {
		if rec := do(h, "GET", "a"); rec.Code != 200 {
			t.Fatalf("sequential requests rejected: %d", rec.Code)
		}
	}
}

func TestMiddlewareShadow(t *testing.T) {
	var logged []Rejection
	h := Middleware(Config{
		TenantRate: NewRateLimiter(1, 1),
		Shadow:     true,
		OnReject:   func(r Rejection) { logged = append(logged, r) },
	}, classifyHeader, ok)
	for range 3 {
		if rec := do(h, "GET", "a"); rec.Code != 200 {
			t.Fatalf("shadow mode rejected a request: %d", rec.Code)
		}
	}
	if len(logged) != 2 || logged[0].Check != "tenant rate" || !logged[0].Shadow {
		t.Fatalf("want 2 shadow rejections logged, got %+v", logged)
	}
}

type panicShedder struct{}

func (panicShedder) Shed(Class) bool { panic("limiter bug") }

func TestMiddlewareFailsOpen(t *testing.T) {
	h := Middleware(Config{Shedder: panicShedder{}}, classifyHeader, ok)
	if rec := do(h, "GET", "a"); rec.Code != 200 {
		t.Fatalf("a panicking check blocked the request: %d", rec.Code)
	}
}
