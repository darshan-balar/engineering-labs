// Package probe sends requests one at a time to an HTTP/1 server and counts
// how many connections they needed.
package probe

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Body is one kind of response: a JSON object and a newline, Size bytes in all.
type Body struct {
	Name string
	Size int
	Late time.Duration // if set, the newline is sent this long after the object
	fail int           // if set, respond with this status (for tests)
}

func Bodies() []Body {
	return []Body{
		{Name: "100 B", Size: 100},
		{Name: "10 KB", Size: 10 << 10},
		{Name: "100 KB", Size: 100 << 10},
		{Name: "1 MB", Size: 1 << 20},
		{Name: "late newline", Size: 100, Late: 2 * time.Millisecond},
	}
}

// Client is what the caller does with a response body before closing it.
type Client struct {
	Name string
	Use  func(io.Reader) error
}

func Clients() []Client {
	return []Client{
		{"close only", func(io.Reader) error { return nil }},
		{"decode JSON", func(r io.Reader) error {
			var v struct{ M string }
			return json.NewDecoder(r).Decode(&v)
		}},
		{"read everything", func(r io.Reader) error {
			_, err := io.Copy(io.Discard, r)
			return err
		}},
	}
}

// FindBody returns the body with this name. Besides those in Bodies, any whole
// number of KB works, such as "48 KB".
func FindBody(name string) (Body, error) {
	for _, b := range Bodies() {
		if b.Name == name {
			return b, nil
		}
	}
	num, ok := strings.CutSuffix(name, " KB")
	if kb, err := strconv.Atoi(num); ok && err == nil && kb > 0 {
		return Body{Name: name, Size: kb << 10}, nil
	}
	return Body{}, fmt.Errorf("no body named %q", name)
}

func FindClient(name string) (Client, error) {
	i := slices.IndexFunc(Clients(), func(c Client) bool { return c.Name == name })
	if i < 0 {
		return Client{}, fmt.Errorf("no client named %q", name)
	}
	return Clients()[i], nil
}

type Result struct {
	GoVersion string
	Body      string
	Client    string
	RTT       time.Duration // measured, not the delay asked for
	NewConns  int
	Latencies []time.Duration // one per request, from sending it to closing its body
	Total     time.Duration
}

// Run sends n requests, each after the one before has been closed.
func Run(b Body, c Client, n int) (Result, error) {
	rtt, err := roundTrip()
	if err != nil {
		return Result{}, fmt.Errorf("measure round trip: %w", err)
	}
	var conns atomic.Int64
	s, client := newServer(b, &conns)
	defer s.Close()
	defer client.CloseIdleConnections()

	r := Result{GoVersion: runtime.Version(), Body: b.Name, Client: c.Name, RTT: rtt}
	start := time.Now()
	for i := range n {
		t := time.Now()
		if err := get(client, s.URL, c); err != nil {
			return Result{}, fmt.Errorf("request %d: %w", i+1, err)
		}
		r.Latencies = append(r.Latencies, time.Since(t))
	}
	r.Total = time.Since(start)
	r.NewConns = int(conns.Load())
	return r, nil
}

func get(client *http.Client, url string, c Client) error {
	resp, err := client.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("status %s", resp.Status)
	}
	return c.Use(resp.Body)
}

// newServer starts a TLS server that speaks only HTTP/1.1, and a client with
// its own connection pool. It adds each new connection to conns, if not nil.
func newServer(b Body, conns *atomic.Int64) (*httptest.Server, *http.Client) {
	const open, end = `{"M":"`, `"}`
	object := open + strings.Repeat("x", b.Size-len(open)-len(end)-1) + end

	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if b.fail != 0 {
			w.WriteHeader(b.fail)
			return
		}
		if b.Late == 0 {
			w.Header().Set("Content-Length", strconv.Itoa(b.Size))
			io.WriteString(w, object+"\n")
			return
		}
		io.WriteString(w, object)
		w.(http.Flusher).Flush()
		time.Sleep(b.Late)
		io.WriteString(w, "\n")
	}))
	s.Config.ConnState = func(_ net.Conn, st http.ConnState) {
		if st == http.StateNew && conns != nil {
			conns.Add(1)
		}
	}
	// Go 1.27 may still be opening a spare connection when the run ends, and
	// closing the server then logs a handshake error.
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.TLS = &tls.Config{MinVersion: tls.VersionTLS13}
	s.StartTLS()

	pool := s.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	return s, &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
}

// roundTrip is the median time to open a TCP connection, which takes one round
// trip. It uses its own listener, so these connections aren't counted.
func roundTrip() (time.Duration, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	var ds []time.Duration
	for range 5 {
		t := time.Now()
		c, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			return 0, err
		}
		ds = append(ds, time.Since(t))
		c.Close()
	}
	slices.Sort(ds)
	return ds[len(ds)/2], nil
}
