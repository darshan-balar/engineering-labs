package main

import (
	"context"
	"errors"
	"net/http"

	"github.com/darshan-balar/engineering-labs/hot-key-lab/coalesce"
)

// Service is one instance of the data service between the API and the
// database. GET /messages?channel=X reads that channel's latest messages.
// With a coalescing group, requests for the same channel that arrive while a
// read is in flight wait for that read instead of starting their own.
type Service struct {
	db    *DB
	group *coalesce.Group[struct{}] // nil: every request queries the database
}

func (s *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ch := r.URL.Query().Get("channel")
	var err error
	if s.group == nil {
		err = s.db.Query(r.Context(), ch)
	} else {
		_, _, err = s.group.Do(r.Context(), ch, func(ctx context.Context) (struct{}, error) {
			return struct{}{}, s.db.Query(ctx, ch)
		})
	}
	switch {
	case err == nil:
		w.Write([]byte("ok"))
	case errors.Is(err, ErrOverloaded):
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
	default: // the read was cancelled or timed out
		http.Error(w, err.Error(), http.StatusGatewayTimeout)
	}
}
