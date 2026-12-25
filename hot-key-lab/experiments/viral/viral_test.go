package main

import (
	"testing"
	"time"
)

// A shorter spike than the real runs, checking the main effects hold.
func shortScenario() Scenario {
	return Scenario{Name: "test", Total: 6 * time.Second, SpikeFrom: time.Second, SpikeTo: 5 * time.Second, HotRate: 1000}
}

func bySetup(rs []Result) map[string]Result {
	m := map[string]Result{}
	for _, r := range rs {
		m[r.Setup] = r
	}
	return m
}

func TestSpike(t *testing.T) {
	if testing.Short() {
		t.Skip("6 s run")
	}
	sc := shortScenario()
	// Same rate as the real runs. Without coalescing about 20% of neighbor
	// requests should succeed (400/2000), but only about 38 are sent, so the
	// measured share moves a lot (0.21 to 0.45 in five runs). The 0.7 limit
	// below leaves room for that and is still far from a healthy ~1.
	sc.HotRate = 2000
	rs := bySetup(RunScenario(sc, setups, 1))
	from, to := sc.SpikeFrom, sc.SpikeTo

	none, routed := rs["none"], rs["coalescing + routing"]
	if q := none.HotQueryRate(from, to); q < 1800 {
		t.Errorf("none: %.0f hot queries/s reached the database, want about 2000 (every request)", q)
	}
	if q := routed.HotQueryRate(from, to); q > 150 {
		t.Errorf("coalescing + routing: %.0f hot queries/s, want at most ~100 (one per 10 ms read)", q)
	}
	if q, r := rs["coalescing"].HotQueryRate(from, to), routed.HotQueryRate(from, to); q < 2*r {
		t.Errorf("coalescing without routing: %.0f queries/s, want well above routing's %.0f", q, r)
	}
	if ok := none.Window(Neighbor, from, to, false).OK; ok > 0.7 {
		t.Errorf("none: neighbors' success %.2f, want the hot channel to drag them down", ok)
	}
	if ok := routed.Window(Neighbor, from, to, false).OK; ok < 0.99 {
		t.Errorf("coalescing + routing: neighbors' success %.2f, want ~1", ok)
	}
	if ok := none.Window(Other, from, to, false).OK; ok < 0.99 {
		t.Errorf("none: other nodes' success %.2f, want ~1 (the damage stays on the hot node)", ok)
	}
}

func TestImpatientLeader(t *testing.T) {
	if testing.Short() {
		t.Skip("6 s run")
	}
	sc := shortScenario()
	sc.HotNodeSlowdown, sc.ImpatientShare, sc.ImpatientTimeout = 15, 0.2, 100*time.Millisecond
	rs := bySetup(RunScenario(sc, setups[2:], 1))
	leader := rs["coalescing + routing"].Window(Hot, sc.SpikeFrom, sc.SpikeTo, true).OK
	detached := rs["+ detached read"].Window(Hot, sc.SpikeFrom, sc.SpikeTo, true).OK
	if detached < 0.99 {
		t.Errorf("detached: patient callers' success %.3f, want ~1", detached)
	}
	if leader > 0.97 {
		t.Errorf("leader: patient callers' success %.3f, want leaders giving up to fail some of them", leader)
	}
}
