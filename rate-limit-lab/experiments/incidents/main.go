// Command incidents runs four incidents against a shared API, once for each
// way of protecting it, and prints how the other tenants fared.
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/darshan-balar/engineering-labs/rate-limit-lab/limiter"
)

func main() {
	only := flag.String("scenario", "", "run only this scenario: noisy, expensive, month-end or slow-db")
	csvPath := flag.String("csv", "", "write other tenants' write success by second to this CSV file")
	seed := flag.Uint64("seed", 1, "random seed for arrival times")
	flag.Parse()

	var rows [][]string
	ran := false
	for _, sc := range Scenarios() {
		if *only != "" && sc.Name != *only {
			continue
		}
		ran = true
		fmt.Fprintf(os.Stderr, "running %s (%v)...\n", sc.Name, sc.Total)
		results := RunScenario(sc, Setups(), *seed)
		printTable(sc, results)
		for _, r := range results {
			for sec, v := range r.WritesBySecond(sc.Total) {
				rows = append(rows, []string{sc.Name, r.Setup, strconv.Itoa(sec), strconv.FormatFloat(100*v, 'f', 1, 64)})
			}
		}
	}
	if !ran {
		fmt.Fprintf(os.Stderr, "unknown scenario %q\n", *only)
		os.Exit(2)
	}
	if *csvPath != "" {
		if err := writeCSV(*csvPath, rows); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}

func printTable(sc Scenario, results []Result) {
	fmt.Printf("\n### %s: %s\n\n", sc.Name, sc.Description)
	fmt.Printf("Other tenants' requests sent during the incident (%v to %v):\n\n", sc.EventFrom, sc.EventTo)
	header := []string{"setup", "writes OK", "reads OK", "reports OK", "write p99"}
	long := sc.EventTo-sc.EventFrom > time.Minute
	if long {
		header = append(header, "writes OK, first 30 s", "writes OK, last 30 s", "writes got 429", "reports OK after the incident")
	}
	if sc.Offender != "" {
		header = append(header, "offender served/s")
	}
	header = append(header, "others rejected with a worker free")
	fmt.Println("| " + strings.Join(header, " | ") + " |")
	fmt.Println("|" + strings.Repeat("---|", len(header)))
	for _, r := range results {
		w := r.Window(sc.EventFrom, sc.EventTo)
		row := []string{
			r.Setup,
			pct(w.OK[limiter.Critical]),
			pct(w.OK[limiter.Normal]),
			pct(w.OK[limiter.Sheddable]),
			ms(w.WriteP99),
		}
		if long {
			early := r.Window(sc.EventFrom, sc.EventFrom+30*time.Second)
			late := r.Window(sc.EventTo-30*time.Second, sc.EventTo)
			after := r.Window(sc.EventTo, sc.Total)
			row = append(row, pct(early.OK[limiter.Critical]), pct(late.OK[limiter.Critical]),
				pct(w.Limited[limiter.Critical]), pct(after.OK[limiter.Sheddable]))
		}
		if sc.Offender != "" {
			row = append(row, fmt.Sprintf("%.0f of %.0f", w.OffenderOK, w.OffenderSent))
		}
		row = append(row, strconv.FormatInt(r.FreeRejects, 10))
		fmt.Println("| " + strings.Join(row, " | ") + " |")
	}
}

func pct(v float64) string { return fmt.Sprintf("%.1f%%", 100*v) }

func ms(d time.Duration) string {
	if d == 0 {
		return "-"
	}
	return fmt.Sprintf("%d ms", d.Milliseconds())
}

func writeCSV(path string, rows [][]string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	w.Write([]string{"scenario", "setup", "second", "writes_ok_pct"})
	w.WriteAll(rows)
	if err := w.Error(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
