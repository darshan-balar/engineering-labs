package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"time"
)

var ErrOverloaded = errors.New("payment service is overloaded")

type ServerConfig struct {
	Workers   int           // payments processed at the same time
	Queue     int           // requests that can wait for a worker; more are rejected
	Service   time.Duration // worker time for one payment
	Duplicate time.Duration // worker time for a transaction ID that is already charged
}

// Server is a payment service with limited capacity. Like many real servers, it
// does not notice when a caller has given up: queued work is done anyway.
type Server struct {
	cfg     ServerConfig
	queue   chan job
	quit    chan struct{}
	workers sync.WaitGroup
	pending atomic.Int64 // requests accepted but not finished

	mu      sync.Mutex
	up      chan struct{} // closed while the server is up
	charges map[string]int
}

type job struct {
	id   string
	done chan struct{}
}

func NewServer(cfg ServerConfig) *Server {
	s := &Server{
		cfg:     cfg,
		queue:   make(chan job, cfg.Queue),
		quit:    make(chan struct{}),
		up:      make(chan struct{}),
		charges: map[string]int{},
	}
	close(s.up)
	for range cfg.Workers {
		s.workers.Go(s.work)
	}
	return s
}

func (s *Server) Close() {
	close(s.quit)
	s.workers.Wait()
}

// SetDown starts or ends an outage. While down, the server accepts requests but processes none.
func (s *Server) SetDown(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if down {
		s.up = make(chan struct{})
	} else {
		close(s.up)
	}
}

// Pay queues a payment and waits for the result or for ctx to end.
func (s *Server) Pay(ctx context.Context, id string) error {
	j := job{id: id, done: make(chan struct{})}
	s.pending.Add(1)
	select {
	case s.queue <- j:
	default:
		s.pending.Add(-1)
		return ErrOverloaded
	}
	select {
	case <-j.done:
		return nil
	case <-ctx.Done():
		return ctx.Err() // j stays in the queue
	}
}

// Charges returns how many times a transaction ID was charged.
func (s *Server) Charges(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.charges[id]
}

// Idle reports whether all accepted work is finished.
func (s *Server) Idle() bool { return s.pending.Load() == 0 }

func (s *Server) work() {
	for {
		select {
		case <-s.quit:
			return
		case j := <-s.queue:
			s.mu.Lock()
			up := s.up
			s.mu.Unlock()
			select {
			case <-up:
			case <-s.quit:
				return
			}
			s.process(j.id)
			s.pending.Add(-1)
			close(j.done)
		}
	}
}

func (s *Server) process(id string) {
	if s.Charges(id) > 0 {
		time.Sleep(s.cfg.Duplicate)
		return
	}
	time.Sleep(s.cfg.Service)

	// Another attempt with the same ID may have finished while this one was
	// running, so check and record in one step. In a real service this is a
	// unique constraint on the transaction ID.
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.charges[id] == 0 {
		s.charges[id]++
	}
}

const idHeader = "Idempotency-Key"

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id := r.Header.Get(idHeader)
	if id == "" {
		http.Error(w, "missing "+idHeader, http.StatusBadRequest)
		return
	}
	if err := s.Pay(r.Context(), id); err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
	}
}

// HTTPSender sends payments to a Server over HTTP.
func HTTPSender(c *http.Client, url string) Sender {
	return func(ctx context.Context, id string) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, nil)
		if err != nil {
			return err
		}
		req.Header.Set(idHeader, id)
		resp, err := c.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body) // lets the connection be reused
		switch resp.StatusCode {
		case http.StatusOK:
			return nil
		case http.StatusServiceUnavailable:
			return ErrOverloaded
		default:
			return errors.New(resp.Status)
		}
	}
}
