// Package limiter has the checks from Stripe's "Scaling your API with rate
// limiters" as net/http middleware, plus a deadline-based shedder from AWS's
// "Using load shedding to avoid overload". Everything is in process memory.
package limiter

// Class is how important a request is. Less important classes are shed first.
type Class int

const (
	Critical  Class = iota // e.g. creating an order: never shed by the load shedders
	Normal                 // e.g. reading orders
	Sheddable              // e.g. a report that can be run again later
)

func (c Class) String() string {
	switch c {
	case Critical:
		return "critical"
	case Normal:
		return "normal"
	default:
		return "sheddable"
	}
}

func clamp(v, lo, hi float64) float64 { return max(lo, min(hi, v)) }
