package main

import (
	"strings"
	"testing"
	"time"

	"github.com/darshan-balar/engineering-labs/conn-reuse-lab/probe"
)

func outcome(version string, run, conns int, each time.Duration) Outcome {
	r := probe.Result{GoVersion: version, Body: "100 KB", Client: "close only", NewConns: conns, RTT: 105 * time.Millisecond}
	for range 100 {
		r.Latencies = append(r.Latencies, each)
		r.Total += each
	}
	return Outcome{job{version, 100, "100 KB", closeOnly}, run, r}
}

func TestSpan(t *testing.T) {
	for _, c := range []struct {
		in   []int
		want string
	}{{[]int{100, 100, 100}, "100"}, {[]int{6, 4, 5}, "4–6"}, {[]int{1}, "1"}, {nil, "-"}} {
		if got := span(c.in); got != c.want {
			t.Errorf("span(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestPercentile(t *testing.T) {
	var ds []time.Duration
	for i := 100; i >= 1; i-- {
		ds = append(ds, time.Duration(i)*time.Millisecond)
	}
	if got := percentile(ds, 0.5); got != 50*time.Millisecond {
		t.Errorf("median %v, want 50ms", got)
	}
	if got := percentile(ds, 0.99); got != 99*time.Millisecond {
		t.Errorf("p99 %v, want 99ms", got)
	}
	if ds[0] != 100*time.Millisecond {
		t.Error("percentile must not reorder its input")
	}
}

func TestReportShowsBothVersions(t *testing.T) {
	out := report([]Outcome{
		outcome(oldGo, 1, 100, 320*time.Millisecond),
		outcome(newGo, 1, 100, 310*time.Millisecond),
		outcome(newGo, 2, 98, 330*time.Millisecond),
		outcome(newGo, 3, 99, 320*time.Millisecond),
	})
	for _, want := range []string{"105 ms", "| 100 KB | close only | 100 | 98–100 | 320 ms | 320 ms |", "| 100 KB | - | - | 98–100 |"} {
		if !strings.Contains(out, want) {
			t.Errorf("report is missing %q:\n%s", want, out)
		}
	}
}

func TestParseRejectsTheWrongResult(t *testing.T) {
	j := job{newGo, 100, "100 B", closeOnly}
	good := `[{"GoVersion":"go1.27.5","Body":"100 B","Client":"close only","NewConns":1,"Latencies":[1]}]`
	if got, err := parse(j, []byte(good), 1, 1); err != nil || len(got) != 1 || got[0].run != 1 {
		t.Errorf("good result: %+v, %v", got, err)
	}
	for name, bad := range map[string]string{
		"wrong Go":          strings.Replace(good, "1.27.5", "1.26.12", 1),
		"wrong body":        strings.Replace(good, "100 B", "1 MB", 1),
		"too few latencies": strings.Replace(good, `"Latencies":[1]`, `"Latencies":[]`, 1),
		"too few runs":      "[]",
		"no output":         "",
	} {
		if _, err := parse(j, []byte(bad), 1, 1); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestJobsCoverEveryCaseOnce(t *testing.T) {
	// 2 versions, 5 bodies, 3 clients, plus the 8 sizes not already in there.
	if got := len(jobs(0, "")); got != 3*(2*5*3+8) {
		t.Errorf("%d jobs, want %d", got, 3*(2*5*3+8))
	}
	if got := len(jobs(100, "100 KB")); got != 2*3 {
		t.Errorf("%d filtered jobs, want 6", got)
	}
}
