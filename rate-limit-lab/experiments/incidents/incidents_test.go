package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/darshan-balar/engineering-labs/rate-limit-lab/limiter"
)

func TestClassify(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		want         limiter.Class
	}{
		{"POST", "/orders", limiter.Critical},
		{"GET", "/orders", limiter.Normal},
		{"GET", "/report", limiter.Sheddable},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set(apiKeyHeader, "t1")
		if tenant, c := Classify(r); tenant != "t1" || c != tc.want {
			t.Errorf("%s %s: got %q %v, want t1 %v", tc.method, tc.path, tenant, c, tc.want)
		}
	}
}

func TestBackendDropsWorkWhoseCallerHasGone(t *testing.T) {
	cfg := backendConfig()
	cfg.Workers = 1
	cfg.Cost[limiter.Critical] = 200 * time.Millisecond
	for _, dropGone := range []bool{false, true} {
		cfg.DropGone = dropGone
		b := NewBackend(cfg)
		srv := httptest.NewServer(b)

		// Fill the only worker, then queue a request whose caller leaves at once.
		go func() {
			if resp, err := http.Post(srv.URL+"/orders", "", nil); err == nil {
				resp.Body.Close()
			}
		}()
		time.Sleep(20 * time.Millisecond)
		req := httptest.NewRequest("POST", "/orders", nil)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		b.ServeHTTP(httptest.NewRecorder(), req.WithContext(ctx))

		// The first request has about 180 ms left. The third then takes 200 ms
		// more if the abandoned one is skipped (about 380 ms in all) and 400 ms
		// more if it is processed (about 580 ms).
		start := time.Now()
		resp, err := http.Post(srv.URL+"/orders", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		took := time.Since(start)
		srv.Close()
		b.Close()

		skipped := took < 480*time.Millisecond
		if skipped != dropGone {
			t.Errorf("DropGone=%v: third request took %v", dropGone, took)
		}
	}
}

// A short noisy-neighbor run: without limits the other tenants' writes fail;
// with a per-tenant rate limit they succeed.
func TestNoisyNeighbor(t *testing.T) {
	if testing.Short() {
		t.Skip("runs for 6 s")
	}
	sc := Scenarios()[0]
	sc.Total, sc.EventFrom, sc.EventTo = 6*time.Second, 1*time.Second, 5*time.Second
	sc.Extra[0].From, sc.Extra[0].To = sc.EventFrom, sc.EventTo
	setups := Setups()
	results := RunScenario(sc, []Setup{setups[0], setups[2]}, 1)

	// Skip the first second of the incident, while the queue fills.
	none := results[0].Window(2*time.Second, sc.EventTo).OK[limiter.Critical]
	limited := results[1].Window(2*time.Second, sc.EventTo).OK[limiter.Critical]
	if none > 0.5 {
		t.Errorf("no limiter: %.0f%% of other tenants' writes succeeded, want under 50%%", 100*none)
	}
	if limited < 0.95 {
		t.Errorf("tenant rate limit: %.0f%% of other tenants' writes succeeded, want at least 95%%", 100*limited)
	}
}
