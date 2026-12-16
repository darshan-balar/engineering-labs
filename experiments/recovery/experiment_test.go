package main

import (
	"testing"
	"testing/synctest"
	"time"
)

func seconds(successPercent ...int) []Second {
	var out []Second
	for _, p := range successPercent {
		out = append(out, Second{Started: 100, Succeeded: p})
	}
	return out
}

func TestRecoveryTime(t *testing.T) {
	tests := []struct {
		name   string
		series []Second
		want   int
		ok     bool
	}{
		{"immediately", seconds(100, 0, 100, 100, 100), 0, true},
		{"after two bad seconds", seconds(100, 0, 0, 50, 100, 100, 100), 2, true},
		{"ignores a short good spell", seconds(100, 0, 100, 100, 0, 100, 100, 100), 3, true},
		{"never", seconds(100, 0, 0, 0, 0, 0), 0, false},
		{"good spell cut off by the end of the run", seconds(100, 0, 0, 100, 100), 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := RecoveryTime(tt.series, 2, 3) // outage ends at second 2, need 3 good seconds
			if got != tt.want || ok != tt.ok {
				t.Errorf("got %d, %v; want %d, %v", got, ok, tt.want, tt.ok)
			}
		})
	}
}

// With no outage every policy should behave the same: no failures, no extra calls.
func TestRunCountsHealthyTraffic(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := DefaultConfig()
		cfg.Before, cfg.Outage, cfg.After = 10*time.Second, 0, 10*time.Second
		s := NewServer(cfg.Server)
		defer s.Close()
		r := Run(cfg, Policies()[1], s, s.Pay)

		started, succeeded, calls := r.Totals()
		if started < 1400 || started > 1800 { // 80/sec for 20s, random arrivals
			t.Errorf("started = %d, want about 1600", started)
		}
		if succeeded != started || calls != started {
			t.Errorf("started %d, succeeded %d, calls %d; want all equal", started, succeeded, calls)
		}
		if len(r.Seconds) != 20 {
			t.Errorf("got %d seconds, want 20", len(r.Seconds))
		}
	})
}

func TestRunNeverChargesTwiceAndReportsUnknownPayments(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := DefaultConfig()
		cfg.Before, cfg.Outage, cfg.After = 5*time.Second, 5*time.Second, 10*time.Second
		s := NewServer(cfg.Server)
		defer s.Close()
		r := Run(cfg, Policies()[1], s, s.Pay)
		if r.ChargedTwice != 0 {
			t.Errorf("%d payments charged twice", r.ChargedTwice)
		}
		if r.ChargedButReportedFailed == 0 {
			t.Error("want some payments that were charged although every attempt timed out")
		}
	})
}

// The main finding, on a fake clock. If a change to the model flips it, we want to know.
func TestOnlyLimitedRetriesRecoverFromTheOutage(t *testing.T) {
	want := map[string]bool{
		"no retries":                true,
		"immediate retries":         false,
		"backoff + jitter":          false,
		"backoff + jitter + budget": true,
	}
	for _, p := range Policies() {
		t.Run(p.Name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				cfg := DefaultConfig()
				s := NewServer(cfg.Server)
				defer s.Close()
				r := Run(cfg, p, s, s.Pay)
				if _, ok := RecoveryTime(r.Seconds, 30, recoveryWindow); ok != want[p.Name] {
					t.Errorf("recovered = %v, want %v", ok, want[p.Name])
				}
				if r.ChargedTwice != 0 {
					t.Errorf("%d payments charged twice", r.ChargedTwice)
				}
			})
		})
	}
}
