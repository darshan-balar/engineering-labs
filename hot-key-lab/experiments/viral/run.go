package main

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/darshan-balar/engineering-labs/hot-key-lab/coalesce"
	"github.com/darshan-balar/engineering-labs/hot-key-lab/route"
)

// Kind says where a request's channel sits relative to the hot one.
type Kind int

const (
	Hot      Kind = iota
	Neighbor      // a normal channel stored on the same node as the hot one
	Other         // a normal channel on another node
)

// record is one request as the caller saw it.
type record struct {
	at        time.Duration // when it was sent, from the start of the run
	kind      Kind
	impatient bool
	status    int // 0 if the caller gave up
	latency   time.Duration
}

type Result struct {
	Setup      string
	Records    []record
	HotQueries []int // hot-channel queries that reached the database, by second
	Neighbors  int   // normal channels that share the hot channel's node
}

// RunScenario runs every setup at the same time, each with its own database
// and its own data service instances.
func RunScenario(sc Scenario, sts []Setup, seed uint64) []Result {
	out := make([]Result, len(sts))
	var wg sync.WaitGroup
	for i, st := range sts {
		wg.Go(func() { out[i] = runOne(sc, st, seed) })
	}
	wg.Wait()
	return out
}

func runOne(sc Scenario, st Setup, seed uint64) Result {
	quit := make(chan struct{})
	defer close(quit)
	start := time.Now()
	db := NewDB(dbConfig(), start, quit)
	hotNode := db.NodeFor(hotChannel)
	if sc.HotNodeSlowdown > 0 {
		db.SetSlowdown(hotNode, sc.HotNodeSlowdown)
	}

	// The data service instances, each its own HTTP server. HTTP/2 without
	// TLS, so a caller that gives up cancels its request on the server too.
	var urls, names []string
	for i := range instances {
		svc := &Service{db: db}
		if st.Coalesce {
			svc.group = &coalesce.Group[struct{}]{Mode: st.Mode, Timeout: sharedTimeout}
		}
		srv := httptest.NewUnstartedServer(svc)
		srv.Config.Protocols = h2c()
		srv.Config.HTTP2 = &http.HTTP2Config{MaxConcurrentStreams: 100_000}
		srv.Start()
		defer srv.Close()
		urls = append(urls, srv.URL)
		names = append(names, fmt.Sprint("instance-", i))
	}
	client := &http.Client{Transport: &http.Transport{Protocols: h2c(), HTTP2: &http.HTTP2Config{MaxConcurrentStreams: 100_000}}}
	defer client.CloseIdleConnections()

	kinds := map[string]Kind{hotChannel: Hot}
	neighbors := 0
	for i := range normalChannels {
		ch := channelName(i)
		if db.NodeFor(ch) == hotNode {
			kinds[ch] = Neighbor
			neighbors++
		} else {
			kinds[ch] = Other
		}
	}

	var (
		mu   sync.Mutex
		recs []record
		wg   sync.WaitGroup
	)
	pick := func(ch string, at time.Duration, rng *rand.Rand) string {
		broken := at >= sc.RouteBrokenFrom && at < sc.RouteBrokenTo
		if st.Route && !broken {
			return urls[route.Pick(ch, names)]
		}
		return urls[rng.IntN(len(urls))]
	}
	// stream sends Poisson arrivals on one channel: rate(t) requests/s, where
	// the rate changes only at the times in changes. New requests go out on
	// schedule whatever happened to earlier ones.
	stream := func(id uint64, ch string, rate func(time.Duration) float64, changes ...time.Duration) {
		rng := rand.New(rand.NewPCG(seed, id))
		for at := time.Duration(0); ; {
			next := at + time.Duration(rng.ExpFloat64()/rate(at)*float64(time.Second))
			// If the gap crosses a rate change, restart the draw there.
			// Arrivals are memoryless, so this is exact.
			if i := slices.IndexFunc(changes, func(c time.Duration) bool { return at < c && next >= c }); i >= 0 {
				at = changes[i]
				continue
			}
			at = next
			if at >= sc.Total {
				return
			}
			time.Sleep(time.Until(start.Add(at)))
			impatient := ch == hotChannel && rng.Float64() < sc.ImpatientShare
			target := pick(ch, at, rng)
			wg.Go(func() {
				r := send(client, target, ch, impatient, sc.ImpatientTimeout)
				r.at, r.kind = at, kinds[ch]
				mu.Lock()
				recs = append(recs, r)
				mu.Unlock()
			})
		}
	}

	var streams sync.WaitGroup
	for i := range normalChannels {
		streams.Go(func() { stream(uint64(i), channelName(i), func(time.Duration) float64 { return normalRate }) })
	}
	streams.Go(func() {
		stream(1_000_000, hotChannel, func(at time.Duration) float64 {
			if at >= sc.SpikeFrom && at < sc.SpikeTo {
				return sc.HotRate
			}
			return normalRate
		}, sc.SpikeFrom, sc.SpikeTo)
	})
	streams.Wait()
	wg.Wait()
	return Result{Setup: st.Name, Records: recs, HotQueries: db.QueriesPerSecond(hotChannel), Neighbors: neighbors}
}

func h2c() *http.Protocols {
	p := new(http.Protocols)
	p.SetUnencryptedHTTP2(true)
	return p
}

func send(c *http.Client, base, ch string, impatient bool, impatientTimeout time.Duration) record {
	r := record{impatient: impatient}
	timeout := callerTimeout
	if impatient {
		timeout = impatientTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/messages?channel="+url.QueryEscape(ch), nil)
	if err != nil {
		panic(err)
	}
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

// Stats summarizes one kind of request sent between from and to.
type Stats struct {
	Sent int
	OK   float64       // share that succeeded
	P99  time.Duration // of the ones that succeeded
}

// Window summarizes requests of kind k sent between from and to. With
// patientOnly, callers who chose to give up early are left out.
func (r Result) Window(k Kind, from, to time.Duration, patientOnly bool) Stats {
	var s Stats
	var ok int
	var lat []time.Duration
	for _, rec := range r.Records {
		if rec.kind != k || rec.at < from || rec.at >= to || (patientOnly && rec.impatient) {
			continue
		}
		s.Sent++
		if rec.status == http.StatusOK {
			ok++
			lat = append(lat, rec.latency)
		}
	}
	if s.Sent > 0 {
		s.OK = float64(ok) / float64(s.Sent)
	}
	if len(lat) > 0 {
		slices.Sort(lat)
		s.P99 = lat[len(lat)*99/100]
	}
	return s
}

// HotQueryRate gives the average hot-channel queries/s that reached the
// database between from and to.
func (r Result) HotQueryRate(from, to time.Duration) float64 {
	sum := 0
	for s := int(from / time.Second); s < int(to/time.Second); s++ {
		if s < len(r.HotQueries) {
			sum += r.HotQueries[s]
		}
	}
	return float64(sum) / (to - from).Seconds()
}
