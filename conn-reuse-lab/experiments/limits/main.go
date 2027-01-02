// Command limits finds when Go 1.27's automatic body draining keeps an HTTP/1
// connection and when it doesn't. See the README for the setup.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/darshan-balar/engineering-labs/conn-reuse-lab/probe"
)

const (
	oldGo = "go1.26.12"
	newGo = "go1.27.5"
	image = "conn-reuse-lab"
	dir   = "experiments/limits"
)

var rtts = []int{1, 20, 100} // ms, there and back

// sizes are the bodies used to find where Go 1.27 stops keeping the connection.
var sizes = []string{"10 KB", "12 KB", "16 KB", "24 KB", "32 KB", "48 KB", "64 KB", "80 KB", "100 KB", "200 KB"}

const closeOnly = "close only"

type job struct {
	version string
	rtt     int
	body    string
	client  string
}

func main() {
	log.SetFlags(0)
	n := flag.Int("n", 100, "requests per case")
	runs := flag.Int("runs", 3, "times to run each case")
	parallel := flag.Int("parallel", 24, "cases to run at once, each in its own container (repeats share it)")
	rtt := flag.Int("rtt", 0, "run one round trip only: 1, 20 or 100")
	body := flag.String("body", "", `run one body only, such as "100 KB"`)
	csvPath := flag.String("csv", "", "also write every run to this file")
	flag.Parse()
	if *n < 1 || *runs < 1 || *parallel < 1 {
		log.Fatal("-n, -runs and -parallel must be at least 1")
	}

	js := jobs(*rtt, *body)
	if len(js) == 0 {
		log.Fatal("no case matches -rtt and -body")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := buildImage(ctx); err != nil {
		log.Fatal(err)
	}
	start := time.Now()
	all, err := runAll(ctx, js, *n, *runs, *parallel)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("%d cases in %v", len(js), time.Since(start).Round(time.Second))
	fmt.Printf("%d requests per case, one after another. %d run(s) of each case.\n\n", *n, *runs)
	fmt.Print(report(all))
	if *csvPath != "" {
		f, err := os.Create(*csvPath)
		if err != nil {
			log.Fatal(err)
		}
		if err := errors.Join(writeCSV(f, all), f.Close()); err != nil {
			log.Fatal(err)
		}
	}
}

// jobs lists the cases, slowest network first so the long ones start early.
func jobs(rtt int, body string) []job {
	var js []job
	add := func(j job) {
		if (rtt == 0 || rtt == j.rtt) && (body == "" || body == j.body) && !slices.Contains(js, j) {
			js = append(js, j)
		}
	}
	for _, r := range slices.Backward(rtts) {
		for _, b := range probe.Bodies() {
			for _, c := range probe.Clients() {
				add(job{oldGo, r, b.Name, c.Name})
				add(job{newGo, r, b.Name, c.Name})
			}
		}
		for _, b := range sizes {
			add(job{newGo, r, b, closeOnly})
		}
	}
	return js
}

// buildImage builds the worker with both Go versions into one image.
func buildImage(ctx context.Context) error {
	tmp, err := os.MkdirTemp("", "conn-reuse-lab")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	for _, f := range []string{"Dockerfile", "entrypoint.sh"} {
		data, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil {
			return fmt.Errorf("run this from the conn-reuse-lab folder: %w", err)
		}
		if err := os.WriteFile(filepath.Join(tmp, f), data, 0o644); err != nil {
			return err
		}
	}
	for _, v := range []string{oldGo, newGo} {
		cmd := exec.CommandContext(ctx, "go", "build", "-o", filepath.Join(tmp, "worker-"+v), "./"+dir+"/worker")
		cmd.Env = append(os.Environ(), "GOTOOLCHAIN="+v, "GOOS=linux", "GOARCH="+runtime.GOARCH, "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("build with %s: %w\n%s", v, err, out)
		}
	}
	if out, err := exec.CommandContext(ctx, "docker", "build", "-q", "-t", image, tmp).CombinedOutput(); err != nil {
		return fmt.Errorf("docker build: %w\n%s", err, out)
	}
	return nil
}

// runAll runs the jobs, a few at a time, and stops at the first failure.
func runAll(ctx context.Context, js []job, n, runs, parallel int) ([]Outcome, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	all := make([][]Outcome, len(js))
	slots := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, j := range js {
		slots <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			o, err := runJob(ctx, j, n, runs)
			if err != nil {
				cancel(fmt.Errorf("%s, %d ms, %s, %s: %w", j.version, j.rtt, j.body, j.client, err))
				return
			}
			all[i] = o
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	return slices.Concat(all...), nil
}

func runJob(ctx context.Context, j job, n, runs int) ([]Outcome, error) {
	each := strconv.FormatFloat(float64(j.rtt)/2, 'f', -1, 64)
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--init", "--cap-add", "NET_ADMIN", image,
		each, "/worker-"+j.version, "-body", j.body, "-client", j.client,
		"-n", strconv.Itoa(n), "-runs", strconv.Itoa(runs))
	// docker passes the signal on, so the container stops too.
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 10 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return parse(j, out, n, runs)
}
