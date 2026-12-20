package main

import (
	"fmt"
	"time"

	"github.com/darshan-balar/engineering-labs/rate-limit-lab/limiter"
)

// The API has 10 workers. Orders take 50 ms of worker time and reports 1 s, so
// it can serve 200 order requests per second.
func backendConfig() BackendConfig {
	return BackendConfig{
		Workers: 10,
		Queue:   200,
		Cost: map[limiter.Class]time.Duration{
			limiter.Critical:  50 * time.Millisecond,
			limiter.Normal:    50 * time.Millisecond,
			limiter.Sheddable: time.Second,
		},
	}
}

// Client timeouts: callers give up on orders after 1 s and on reports after 5 s.
func timeout(c limiter.Class) time.Duration {
	if c == limiter.Sheddable {
		return 5 * time.Second
	}
	return time.Second
}

const (
	tenants       = 20
	writesPerSec  = 2.5  // per tenant: 50/s in total
	readsPerSec   = 2.5  // per tenant: 50/s in total
	reportsPerSec = 0.05 // per tenant: 1/s in total
	// Normal load uses 5 + 1 = 6 of 10 workers.

	globalRate     = 150 // naive cap: below the 200/s capacity, leaving room for reports
	tenantRate     = 20  // per tenant per second, 8x normal use
	tenantBurst    = 40
	tenantInFlight = 3 // requests in progress per tenant
	nonCritical    = 7 // non-critical requests in flight; keeps 3 of 10 workers for orders
)

func tenantName(i int) string { return fmt.Sprintf("tenant-%02d", i) }

// Setup is one way of protecting the API. Each adds a layer to the one before,
// except the last two, which add different shedders to "+ reserve".
type Setup struct {
	Name     string
	DropGone bool
	Config   func(*Backend) limiter.Config
}

func Setups() []Setup {
	layers := func(n int) func(*Backend) limiter.Config {
		return func(*Backend) limiter.Config {
			var c limiter.Config
			if n >= 1 {
				c.TenantRate = limiter.NewRateLimiter(tenantRate, tenantBurst)
			}
			if n >= 2 {
				c.TenantInFlight = limiter.NewConcurrencyLimiter(tenantInFlight)
			}
			if n >= 3 {
				c.Reserve = limiter.NewConcurrencyLimiter(nonCritical)
			}
			return c
		}
	}
	return []Setup{
		{Name: "none", Config: layers(0)},
		{Name: "global cap", Config: func(*Backend) limiter.Config {
			return limiter.Config{Global: limiter.NewRateLimiter(globalRate, globalRate)}
		}},
		{Name: "tenant rate", Config: layers(1)},
		{Name: "+ concurrency", Config: layers(2)},
		{Name: "+ reserve", Config: layers(3)},
		{Name: "+ stripe shedder", Config: func(b *Backend) limiter.Config {
			c := layers(3)(b)
			c.Shedder = limiter.NewUtilizationShedder(b.Utilization)
			return c
		}},
		{Name: "+ deadline shedder", DropGone: true, Config: func(b *Backend) limiter.Config {
			c := layers(3)(b)
			c.Shedder = limiter.NewDeadlineShedder(b.QueueWait, map[limiter.Class]time.Duration{
				limiter.Critical:  500 * time.Millisecond, // half the client timeout
				limiter.Normal:    150 * time.Millisecond,
				limiter.Sheddable: 50 * time.Millisecond,
			})
			return c
		}},
	}
}

// Stream is steady random (Poisson) traffic from one tenant for one class.
type Stream struct {
	Tenant   string
	Class    limiter.Class
	Rate     float64       // requests per second
	From, To time.Duration // when it sends; To 0 means until the end
}

// Scenario is normal traffic plus one incident between EventFrom and EventTo.
type Scenario struct {
	Name, Description  string
	Total              time.Duration
	EventFrom, EventTo time.Duration
	Offender           string   // the tenant causing the incident, if one is
	Extra              []Stream // traffic added by the incident
	Slowdown           float64  // during the incident, work takes this many times longer
}

func normalTraffic() []Stream {
	var s []Stream
	for i := range tenants {
		t := tenantName(i)
		s = append(s,
			Stream{Tenant: t, Class: limiter.Critical, Rate: writesPerSec},
			Stream{Tenant: t, Class: limiter.Normal, Rate: readsPerSec},
			Stream{Tenant: t, Class: limiter.Sheddable, Rate: reportsPerSec},
		)
	}
	return s
}

func Scenarios() []Scenario {
	short := func(sc Scenario) Scenario {
		sc.Total, sc.EventFrom, sc.EventTo = 40*time.Second, 10*time.Second, 30*time.Second
		for i := range sc.Extra {
			sc.Extra[i].From, sc.Extra[i].To = sc.EventFrom, sc.EventTo
		}
		return sc
	}
	monthEnd := Scenario{Name: "month-end", Description: "every tenant runs reports at once: 10 reports/s in total, each tenant within its limits"}
	for i := range tenants {
		monthEnd.Extra = append(monthEnd.Extra, Stream{Tenant: tenantName(i), Class: limiter.Sheddable, Rate: 0.5 - reportsPerSec})
	}
	return []Scenario{
		short(Scenario{
			Name: "noisy", Description: "one tenant's script loops: 400 reads/s",
			Offender: "noisy", Extra: []Stream{{Tenant: "noisy", Class: limiter.Normal, Rate: 400}},
		}),
		short(Scenario{
			Name: "expensive", Description: "one tenant asks for 8 reports/s, under its rate limit",
			Offender: "reporter", Extra: []Stream{{Tenant: "reporter", Class: limiter.Sheddable, Rate: 8}},
		}),
		short(monthEnd),
		{
			Name: "slow-db", Description: "a dependency slows down: every request takes 3x as long, for 180 s",
			Total: 220 * time.Second, EventFrom: 10 * time.Second, EventTo: 190 * time.Second, Slowdown: 3,
		},
	}
}
