package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/darshan-balar/engineering-labs/conn-reuse-lab/probe"
)

// Outcome is the result of one run of a job.
type Outcome struct {
	job
	run int
	probe.Result
}

// parse reads a worker's output and checks it is the case we asked for.
func parse(j job, out []byte, n, runs int) ([]Outcome, error) {
	var rs []probe.Result
	if err := json.Unmarshal(out, &rs); err != nil {
		return nil, fmt.Errorf("read result: %w", err)
	}
	if len(rs) != runs {
		return nil, fmt.Errorf("asked for %d runs, got %d", runs, len(rs))
	}
	var all []Outcome
	for i, r := range rs {
		if r.GoVersion != j.version || r.Body != j.body || r.Client != j.client || len(r.Latencies) != n {
			return nil, fmt.Errorf("asked for %s, %s, %s, %d requests; got %s, %s, %s, %d",
				j.version, j.body, j.client, n, r.GoVersion, r.Body, r.Client, len(r.Latencies))
		}
		all = append(all, Outcome{j, i + 1, r})
	}
	return all, nil
}

// report prints one table per round trip: new connections, as the range over
// the repeated runs, and the mean time per request, as the median of the runs.
func report(all []Outcome) string {
	var s strings.Builder
	for _, rtt := range rtts {
		var measured []time.Duration
		for _, o := range all {
			if o.rtt == rtt {
				measured = append(measured, o.RTT)
			}
		}
		if len(measured) == 0 {
			continue
		}
		fmt.Fprintf(&s, "## %d ms round trip (measured: %s, from %s to %s)\n\n", rtt,
			ms(percentile(measured, 0.5)), ms(slices.Min(measured)), ms(slices.Max(measured)))
		fmt.Fprintf(&s, "| body | client | connections, %s | connections, %s | time per request, %s | time per request, %s |\n",
			oldGo, newGo, oldGo, newGo)
		s.WriteString("|---|---|---|---|---|---|\n")
		for _, b := range probe.Bodies() {
			for _, c := range probe.Clients() {
				oldConns, oldTime := cell(all, job{version: oldGo, rtt: rtt, body: b.Name, client: c.Name})
				newConns, newTime := cell(all, job{version: newGo, rtt: rtt, body: b.Name, client: c.Name})
				if oldConns == "-" && newConns == "-" {
					continue
				}
				fmt.Fprintf(&s, "| %s | %s | %s | %s | %s | %s |\n", b.Name, c.Name, oldConns, newConns, oldTime, newTime)
			}
		}
		s.WriteString("\n")
	}
	s.WriteString(limits(all))
	return s.String()
}

// limits prints the connections Go 1.27 opened for each body size, close only.
func limits(all []Outcome) string {
	var s strings.Builder
	fmt.Fprintf(&s, "## Where %s stops keeping the connection (close only, connections opened)\n\n| body |", newGo)
	for _, rtt := range rtts {
		fmt.Fprintf(&s, " %d ms round trip |", rtt)
	}
	s.WriteString("\n|---" + strings.Repeat("|---", len(rtts)) + "|\n")
	for _, b := range sizes {
		fmt.Fprintf(&s, "| %s |", b)
		for _, rtt := range rtts {
			conns, _ := cell(all, job{newGo, rtt, b, closeOnly})
			fmt.Fprintf(&s, " %s |", conns)
		}
		s.WriteString("\n")
	}
	return s.String()
}

func cell(all []Outcome, want job) (conns, each string) {
	var ns []int
	var ds []time.Duration
	for _, o := range all {
		if o.job == want {
			ns = append(ns, o.NewConns)
			ds = append(ds, o.Total/time.Duration(len(o.Latencies)))
		}
	}
	if len(ns) == 0 {
		return "-", "-"
	}
	return span(ns), ms(percentile(ds, 0.5))
}

func writeCSV(w io.Writer, all []Outcome) error {
	c := csv.NewWriter(w)
	c.Write([]string{"go", "rtt_asked_ms", "rtt_measured_ms", "body", "client", "run", "requests", "new_connections", "first_ms", "median_ms", "p99_ms", "total_ms"})
	f := func(d time.Duration) string { return strconv.FormatFloat(d.Seconds()*1000, 'f', 2, 64) }
	for _, o := range all {
		c.Write([]string{o.version, strconv.Itoa(o.rtt), f(o.RTT), o.body, o.client, strconv.Itoa(o.run),
			strconv.Itoa(len(o.Latencies)), strconv.Itoa(o.NewConns),
			f(o.Latencies[0]), f(percentile(o.Latencies, 0.5)), f(percentile(o.Latencies, 0.99)), f(o.Total)})
	}
	c.Flush()
	return c.Error()
}

func span(ns []int) string {
	if len(ns) == 0 {
		return "-"
	}
	lo, hi := slices.Min(ns), slices.Max(ns)
	if lo == hi {
		return strconv.Itoa(lo)
	}
	return fmt.Sprintf("%d–%d", lo, hi)
}

// percentile is the nearest-rank percentile.
func percentile(ds []time.Duration, p float64) time.Duration {
	s := slices.Sorted(slices.Values(ds))
	return s[max(0, int(math.Ceil(p*float64(len(s))))-1)]
}

func ms(d time.Duration) string {
	if d < 10*time.Millisecond {
		return strconv.FormatFloat(d.Seconds()*1000, 'f', 1, 64) + " ms"
	}
	return strconv.FormatInt(d.Round(time.Millisecond).Milliseconds(), 10) + " ms"
}
