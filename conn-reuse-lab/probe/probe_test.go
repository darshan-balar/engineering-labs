package probe

import (
	"encoding/json"
	"go/build"
	"io"
	"net/http"
	"slices"
	"testing"
	"time"
)

const n = 30

// Go 1.27 reads the rest of an unread body after Close.
var drains = slices.Contains(build.Default.ReleaseTags, "go1.27")

func conns(t *testing.T, body, client string) int {
	t.Helper()
	b, err := FindBody(body)
	if err != nil {
		t.Fatal(err)
	}
	c, err := FindClient(client)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Run(b, c, n)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Latencies) != n {
		t.Fatalf("%d latencies, want %d", len(r.Latencies), n)
	}
	return r.NewConns
}

func TestBodiesAreExactlyTheStatedSize(t *testing.T) {
	want := map[string]int{"100 B": 100, "10 KB": 10 << 10, "100 KB": 100 << 10, "1 MB": 1 << 20, "late newline": 100}
	if len(Bodies()) != len(want) {
		t.Fatalf("%d bodies, want %d", len(Bodies()), len(want))
	}
	for _, b := range Bodies() {
		s, client := newServer(b, nil)
		resp, err := client.Get(s.URL)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		s.Close()
		if err != nil {
			t.Fatal(err)
		}
		if len(data) != want[b.Name] {
			t.Errorf("%s: %d bytes, want %d", b.Name, len(data), want[b.Name])
		}
		if data[len(data)-1] != '\n' || !json.Valid(data) {
			t.Errorf("%s: want one JSON value and a newline", b.Name)
		}
		if late := b.Late > 0; late != (resp.ContentLength == -1) {
			t.Errorf("%s: Content-Length %d, late = %v", b.Name, resp.ContentLength, late)
		}
		if resp.ProtoMajor != 1 || resp.TLS == nil || resp.TLS.Version != 0x0304 {
			t.Errorf("%s: %s, TLS %+v, want HTTP/1.1 over TLS 1.3", b.Name, resp.Proto, resp.TLS)
		}
	}
}

func TestFindBody(t *testing.T) {
	if b, err := FindBody("48 KB"); err != nil || b.Size != 48<<10 {
		t.Errorf("48 KB: %+v, %v", b, err)
	}
	for _, name := range []string{"", "48", "-1 KB", "x KB"} {
		if b, err := FindBody(name); err == nil {
			t.Errorf("%q: got %+v, want an error", name, b)
		}
	}
}

func TestReadEverythingKeepsOneConnection(t *testing.T) {
	for _, b := range Bodies() {
		if got := conns(t, b.Name, "read everything"); got != 1 {
			t.Errorf("%s: %d connections, want 1", b.Name, got)
		}
	}
}

func TestCloseOnlySmallBody(t *testing.T) {
	got := conns(t, "100 B", "close only")
	if drains && got > n/2 {
		t.Errorf("%d connections for %d requests, want few (this Go drains)", got, n)
	}
	if !drains && got != n {
		t.Errorf("%d connections, want %d (this Go doesn't drain)", got, n)
	}
}

// 1 MB is over Go 1.27's 256 KB limit, so it drops the connection too.
func TestCloseOnlyOverTheLimit(t *testing.T) {
	if got := conns(t, "1 MB", "close only"); got != n {
		t.Errorf("%d connections, want %d", got, n)
	}
}

func TestDecodeJSON(t *testing.T) {
	if got := conns(t, "100 B", "decode JSON"); got != 1 {
		t.Errorf("with Content-Length: %d connections, want 1", got)
	}
	if got := conns(t, "late newline", "decode JSON"); !drains && got != n {
		t.Errorf("late newline: %d connections, want %d (this Go doesn't drain)", got, n)
	}
}

func TestFailedRequestIsAnError(t *testing.T) {
	b := Body{Name: "broken", Size: 100, fail: http.StatusInternalServerError}
	if _, err := Run(b, Clients()[0], 2); err == nil {
		t.Error("want an error for a 500 response")
	}
}

func TestRoundTripIsMeasured(t *testing.T) {
	r, err := Run(Bodies()[0], Clients()[2], 1)
	if err != nil {
		t.Fatal(err)
	}
	if r.RTT <= 0 || r.RTT > 20*time.Millisecond {
		t.Errorf("round trip %v, want a small loopback time", r.RTT)
	}
	if r.NewConns != 1 {
		t.Errorf("%d connections, want 1: measuring the round trip must not be counted", r.NewConns)
	}
}
