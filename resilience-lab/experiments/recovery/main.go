// Recovery experiment: after a 20 second outage, which retry strategy lets an
// overloaded payment service recover by itself?
//
// Run: go run ./experiments/recovery
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync"
	"text/tabwriter"
	"time"
)

const recoveryWindow = 5 // seconds of at least 99% success that count as recovered

func main() {
	cfg := DefaultConfig()
	flag.DurationVar(&cfg.Server.Duplicate, "duplicate", cfg.Server.Duplicate, "worker time for an already charged transaction ID")
	flag.IntVar(&cfg.Server.Queue, "queue", cfg.Server.Queue, "requests that can wait on the server")
	flag.DurationVar(&cfg.After, "after", cfg.After, "how long to watch after the outage")
	out := flag.String("csv", "", "write per-second results to this file")
	flag.Parse()

	policies := Policies()
	results := make([]Result, len(policies))
	fmt.Printf("Running %d strategies side by side for %v...\n\n", len(policies), cfg.Before+cfg.Outage+cfg.After)

	var wg sync.WaitGroup
	for i, p := range policies {
		wg.Go(func() { // each strategy gets its own server
			s := NewServer(cfg.Server)
			defer s.Close()
			ts := httptest.NewServer(s)
			defer ts.Close()
			client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 1000}}
			defer client.CloseIdleConnections()
			results[i] = Run(cfg, p, s, HTTPSender(client, ts.URL))
		})
	}
	wg.Wait()

	outageEnd := int((cfg.Before + cfg.Outage) / time.Second)
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 3, ' ', 0)
	fmt.Fprintln(w, "strategy\trecovered after\tpayments OK\tcalls per payment\tcharged but reported failed\tcharged twice")
	for i, p := range policies {
		r := results[i]
		recovered := "never"
		if secs, ok := RecoveryTime(r.Seconds, outageEnd, recoveryWindow); ok {
			recovered = fmt.Sprintf("%d s", secs)
		}
		started, succeeded, calls := r.Totals()
		fmt.Fprintf(w, "%s\t%s\t%.1f%%\t%.2f\t%d\t%d\n", p.Name, recovered,
			100*float64(succeeded)/float64(started), float64(calls)/float64(started),
			r.ChargedButReportedFailed, r.ChargedTwice)
	}
	w.Flush()

	if *out != "" {
		if err := writeCSV(*out, policies, results); err != nil {
			log.Fatal(err)
		}
	}
}

func writeCSV(path string, policies []Policy, results []Result) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	w.Write([]string{"second", "strategy", "started", "succeeded", "calls"})
	for i, p := range policies {
		for sec, s := range results[i].Seconds {
			w.Write([]string{strconv.Itoa(sec), p.Name, strconv.Itoa(s.Started), strconv.Itoa(s.Succeeded), strconv.Itoa(s.Calls)})
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	return f.Close()
}
