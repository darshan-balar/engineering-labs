package main

import (
	"context"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/darshan-balar/engineering-labs/rate-limit-lab/limiter"
)

// record is one request as the caller saw it.
type record struct {
	at      time.Duration // when it was sent, from the start of the run
	tenant  string
	class   limiter.Class
	status  int // 0 if the caller timed out
	latency time.Duration
}

type Result struct {
	Setup        string
	Records      []record
	FreeRejects  int64 // other tenants' requests rejected while a worker was free and nothing was queued
	OffenderName string
}

// RunScenario runs every setup at the same time, each against its own server.
func RunScenario(sc Scenario, setups []Setup, seed uint64) []Result {
	results := make([]Result, len(setups))
	var wg sync.WaitGroup
	for i, st := range setups {
		wg.Go(func() { results[i] = runOne(sc, st, seed) })
	}
	wg.Wait()
	return results
}

func runOne(sc Scenario, st Setup, seed uint64) Result {
	bc := backendConfig()
	bc.DropGone = st.DropGone
	b := NewBackend(bc)
	defer b.Close()

	var free atomic.Int64
	cfg := st.Config(b)
	cfg.OnReject = func(r limiter.Rejection) {
		if r.Tenant != sc.Offender && b.Busy() < bc.Workers && b.Queued() == 0 {
			free.Add(1)
		}
	}

	// HTTP/2 without TLS, so a caller that gives up cancels its stream (and the
	// server sees it) without closing and reopening connections.
	srv := httptest.NewUnstartedServer(limiter.Middleware(cfg, Classify, b))
	srv.Config.Protocols = h2c()
	srv.Config.HTTP2 = &http.HTTP2Config{MaxConcurrentStreams: 100_000}
	srv.Start()
	defer srv.Close()
	client := &http.Client{Transport: &http.Transport{Protocols: h2c(), HTTP2: &http.HTTP2Config{MaxConcurrentStreams: 100_000}}}
	defer client.CloseIdleConnections()

	recs := generate(sc, client, srv.URL, b, seed)
	return Result{Setup: st.Name, Records: recs, FreeRejects: free.Load(), OffenderName: sc.Offender}
}

func h2c() *http.Protocols {
	p := new(http.Protocols)
	p.SetUnencryptedHTTP2(true)
	return p
}

// generate sends every stream's traffic, and applies the scenario's slowdown.
// New requests arrive on schedule whatever happened to earlier ones.
func generate(sc Scenario, c *http.Client, url string, b *Backend, seed uint64) []record {
	start := time.Now()
	var (
		mu   sync.Mutex
		recs []record
		wg   sync.WaitGroup
	)
	for i, s := range append(normalTraffic(), sc.Extra...) {
		wg.Go(func() {
			rng := rand.New(rand.NewPCG(seed, uint64(i)))
			to := s.To
			if to == 0 {
				to = sc.Total
			}
			for at := s.From; ; {
				at += time.Duration(rng.ExpFloat64() / s.Rate * float64(time.Second))
				if at >= to {
					return
				}
				time.Sleep(time.Until(start.Add(at)))
				wg.Go(func() {
					r := send(c, url, s, at)
					mu.Lock()
					recs = append(recs, r)
					mu.Unlock()
				})
			}
		})
	}
	if sc.Slowdown > 0 {
		wg.Go(func() {
			time.Sleep(time.Until(start.Add(sc.EventFrom)))
			b.SetSlowdown(sc.Slowdown)
			time.Sleep(time.Until(start.Add(sc.EventTo)))
			b.SetSlowdown(1)
		})
	}
	wg.Wait()
	return recs
}

func send(c *http.Client, url string, s Stream, at time.Duration) record {
	r := record{at: at, tenant: s.Tenant, class: s.Class}
	ctx, cancel := context.WithTimeout(context.Background(), timeout(s.Class))
	defer cancel()
	method, path := http.MethodGet, "/orders"
	switch s.Class {
	case limiter.Critical:
		method = http.MethodPost
	case limiter.Sheddable:
		path = "/report"
	}
	req, err := http.NewRequestWithContext(ctx, method, url+path, nil)
	if err != nil {
		panic(err)
	}
	req.Header.Set(apiKeyHeader, s.Tenant)
	t0 := time.Now()
	resp, err := c.Do(req)
	if err != nil {
		return r
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	r.status, r.latency = resp.StatusCode, time.Since(t0)
	return r
}

// Window summarizes the requests sent between from and to.
type Window struct {
	OK           map[limiter.Class]float64 // share of other tenants' requests that succeeded
	Limited      map[limiter.Class]float64 // share answered 429 by a per-tenant limit
	WriteP99     time.Duration             // other tenants' successful writes
	OffenderOK   float64                   // offender's successful requests per second
	OffenderSent float64
}

func (r Result) Window(from, to time.Duration) Window {
	w := Window{OK: map[limiter.Class]float64{}, Limited: map[limiter.Class]float64{}}
	sent := map[limiter.Class]int{}
	ok := map[limiter.Class]int{}
	limited := map[limiter.Class]int{}
	var lat []time.Duration
	var offOK, offSent int
	for _, rec := range r.Records {
		if rec.at < from || rec.at >= to {
			continue
		}
		if rec.tenant == r.OffenderName && r.OffenderName != "" {
			offSent++
			if rec.status == http.StatusOK {
				offOK++
			}
			continue
		}
		sent[rec.class]++
		if rec.status == http.StatusTooManyRequests {
			limited[rec.class]++
		}
		if rec.status == http.StatusOK {
			ok[rec.class]++
			if rec.class == limiter.Critical {
				lat = append(lat, rec.latency)
			}
		}
	}
	for c, n := range sent {
		w.OK[c] = float64(ok[c]) / float64(n)
		w.Limited[c] = float64(limited[c]) / float64(n)
	}
	if len(lat) > 0 {
		slices.Sort(lat)
		w.WriteP99 = lat[(len(lat)*99)/100]
	}
	secs := (to - from).Seconds()
	w.OffenderOK, w.OffenderSent = float64(offOK)/secs, float64(offSent)/secs
	return w
}

// WritesBySecond gives the share of other tenants' writes that succeeded, by second sent.
func (r Result) WritesBySecond(total time.Duration) []float64 {
	n := int(total / time.Second)
	ok, sent := make([]int, n), make([]int, n)
	for _, rec := range r.Records {
		if rec.class != limiter.Critical || rec.tenant == r.OffenderName {
			continue
		}
		i := int(rec.at / time.Second)
		if i >= n {
			continue
		}
		sent[i]++
		if rec.status == http.StatusOK {
			ok[i]++
		}
	}
	out := make([]float64, n)
	for i := range n {
		if sent[i] > 0 {
			out[i] = float64(ok[i]) / float64(sent[i])
		}
	}
	return out
}
