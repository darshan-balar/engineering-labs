// Command viral sends a viral spike at one channel and measures how each data
// service setup protects the database. See the README for the setup.
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"os"
	"strconv"
	"time"
)

func main() {
	only := flag.String("scenario", "", "run one scenario: viral, slow-db, routing-breaks or impatient")
	csvPath := flag.String("csv", "", "also write hot-channel database queries per second to this file")
	seed := flag.Uint64("seed", 1, "random seed for arrivals")
	flag.Parse()

	var w *csv.Writer
	if *csvPath != "" {
		f, err := os.Create(*csvPath)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer f.Close()
		w = csv.NewWriter(f)
		defer w.Flush()
		w.Write([]string{"scenario", "setup", "second", "hot_db_queries"})
	}

	ran := false
	for _, sc := range scenarios() {
		if *only != "" && sc.Name != *only {
			continue
		}
		ran = true
		fmt.Printf("## %s: %s\n\n", sc.Name, sc.Desc)
		results := RunScenario(sc, setups, *seed)
		report(sc, results)
		if w != nil {
			for _, r := range results {
				for s, n := range r.HotQueries {
					if time.Duration(s)*time.Second < sc.Total {
						w.Write([]string{sc.Name, r.Setup, strconv.Itoa(s), strconv.Itoa(n)})
					}
				}
			}
		}
	}
	if !ran {
		fmt.Fprintf(os.Stderr, "no scenario named %q\n", *only)
		os.Exit(2)
	}
}

func report(sc Scenario, results []Result) {
	from, to := sc.SpikeFrom, sc.SpikeTo
	patient := sc.ImpatientShare > 0
	hotLabel := "hot OK"
	if patient {
		hotLabel = "hot OK (patient callers)"
	}
	fmt.Printf("During the spike (%v to %v). Neighbors: the %d normal channels on the hot channel's node.\n\n",
		from, to, results[0].Neighbors)
	fmt.Printf("| setup | hot DB queries/s | %s | hot p99 | neighbors OK | neighbors p99 | other channels OK |\n", hotLabel)
	fmt.Println("|---|---|---|---|---|---|---|")
	for _, r := range results {
		hot := r.Window(Hot, from, to, patient)
		nb := r.Window(Neighbor, from, to, false)
		ot := r.Window(Other, from, to, false)
		fmt.Printf("| %s | %.0f | %s | %s | %s | %s | %s |\n",
			r.Setup, r.HotQueryRate(from, to), pct(hot.OK), ms(hot.P99), pct(nb.OK), ms(nb.P99), pct(ot.OK))
	}
	if sc.RouteBrokenTo > 0 {
		fmt.Printf("\nHot DB queries/s with routing working (%v-%v, %v-%v) vs broken (%v-%v):\n\n",
			from, sc.RouteBrokenFrom, sc.RouteBrokenTo, to, sc.RouteBrokenFrom, sc.RouteBrokenTo)
		fmt.Println("| setup | routing working | routing broken |")
		fmt.Println("|---|---|---|")
		for _, r := range results {
			working := (r.HotQueryRate(from, sc.RouteBrokenFrom)*(sc.RouteBrokenFrom-from).Seconds() +
				r.HotQueryRate(sc.RouteBrokenTo, to)*(to-sc.RouteBrokenTo).Seconds()) /
				((sc.RouteBrokenFrom - from) + (to - sc.RouteBrokenTo)).Seconds()
			fmt.Printf("| %s | %.0f | %.0f |\n", r.Setup, working, r.HotQueryRate(sc.RouteBrokenFrom, sc.RouteBrokenTo))
		}
	}
	fmt.Println()
}

func pct(f float64) string { return strconv.FormatFloat(f*100, 'f', 1, 64) + "%" }

func ms(d time.Duration) string {
	if d == 0 {
		return "-"
	}
	return strconv.FormatInt(d.Milliseconds(), 10) + " ms"
}
