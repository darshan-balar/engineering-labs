package limiter

import (
	"math/rand/v2"
	"sync"
	"time"
)

// UtilizationShedder is a Go port of the worker utilization load shedder in
// Stripe's gist (gist.github.com/ptarjan/e38f45f2dfe601419ca3af937fff574d).
//
// It keeps a shedding amount between Resting and 1. While utilization is above
// BadAbove the amount rises, while it is below GoodBelow it falls, and in
// between it stays put; it moves at most 1/Ramp per second. An amount of 0 or
// less sheds nothing, so from Resting it takes Delay of full utilization
// before anything is shed. Being slow is deliberate: it stops the shedder from
// flapping.
type UtilizationShedder struct {
	GoodBelow, BadAbove float64
	Delay, Ramp         time.Duration
	Resting             float64

	util func() float64 // busy workers / all workers, 0 to 1
	now  func() time.Time
	rand func() float64

	mu     sync.Mutex
	amount float64
	last   time.Time
}

// NewUtilizationShedder uses the gist's values. It starts at Resting, as on a
// server that has been healthy for a while.
func NewUtilizationShedder(util func() float64) *UtilizationShedder {
	s := &UtilizationShedder{
		GoodBelow: 0.7,
		BadAbove:  0.8,
		Delay:     28 * time.Second,
		Ramp:      120 * time.Second,
		util:      util,
		now:       time.Now,
		rand:      rand.Float64,
	}
	// -28/120 = -0.233. The gist computes this with Ruby integer division,
	// which gives -1: see TestGistIntegerDivision.
	s.Resting = -s.Delay.Seconds() / s.Ramp.Seconds()
	s.amount = s.Resting
	return s
}

// Amount updates and returns the shedding amount.
func (s *UtilizationShedder) Amount() float64 {
	u := s.util()
	var a float64
	switch {
	case u < s.GoodBelow:
		a = u/s.GoodBelow - 1
	case u < s.BadAbove:
		a = 0
	default:
		a = (u - s.BadAbove) / (1 - s.BadAbove)
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.last.IsZero() {
		dt := clamp(now.Sub(s.last).Seconds(), 0, s.Delay.Seconds())
		s.amount = clamp(s.amount+dt*clamp(a, -1, 1)/s.Ramp.Seconds(), s.Resting, 1)
	}
	s.last = now
	return s.amount
}

// Shed reports whether to drop a request of class c. As the amount goes from 0
// to 0.5, sheddable requests are dropped with rising probability; from 0.5 to 1,
// normal requests are too. Critical requests are never dropped.
func (s *UtilizationShedder) Shed(c Class) bool {
	amount := s.Amount()
	var p float64
	switch c {
	case Sheddable:
		p = clamp(2*amount, 0, 1)
	case Normal:
		p = clamp(2*amount-1, 0, 1)
	}
	return p > 0 && s.rand() < p
}

// DeadlineShedder rejects a request when recent requests have waited in the
// queue longer than its class should wait. Less important classes get less
// patience, so they are shed first, and it reacts within one queue wait rather
// than after tens of seconds. Pair it with a server that skips queued work
// whose caller has already gone (AWS: "keeping an eye on the clock").
type DeadlineShedder struct {
	wait    func() time.Duration // how long recent requests waited for a worker
	maxWait map[Class]time.Duration
}

func NewDeadlineShedder(wait func() time.Duration, maxWait map[Class]time.Duration) *DeadlineShedder {
	return &DeadlineShedder{wait: wait, maxWait: maxWait}
}

func (d *DeadlineShedder) Shed(c Class) bool { return d.wait() > d.maxWait[c] }
