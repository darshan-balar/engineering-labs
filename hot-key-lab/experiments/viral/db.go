package main

import (
	"context"
	"errors"
	"hash/fnv"
	"math"
	"sync"
	"sync/atomic"
	"time"
)

// ErrOverloaded is returned at once when a node's queue is full.
var ErrOverloaded = errors.New("node overloaded")

type DBConfig struct {
	Nodes   int
	Workers int           // per node: queries a node can run at once
	Queue   int           // per node: queries that can wait for a worker
	Cost    time.Duration // time per query on a healthy node
}

// DB is the messages database: a few nodes, and each channel's messages live
// on one of them. (Discord keeps 3 replicas and reads a quorum; one node
// stands in for that group of 3 here.) A node runs Workers queries at a time
// and queues the rest. Like Cassandra, which drops reads that have waited past
// their timeout, a worker skips a queued query whose caller has gone. A query
// that has started runs to the end.
type DB struct {
	cfg   DBConfig
	nodes []*node
	start time.Time

	mu        sync.Mutex
	perSecond map[string][]int // queries that reached the database, by channel and second
}

type node struct {
	queue chan *query
	slow  atomic.Uint64 // float64 bits: queries take this many times longer
}

type query struct {
	ctx  context.Context
	done chan error
}

func NewDB(cfg DBConfig, start time.Time, quit <-chan struct{}) *DB {
	d := &DB{cfg: cfg, start: start, perSecond: map[string][]int{}}
	for range cfg.Nodes {
		n := &node{queue: make(chan *query, cfg.Queue)}
		n.SetSlowdown(1)
		for range cfg.Workers {
			go n.work(cfg.Cost, quit)
		}
		d.nodes = append(d.nodes, n)
	}
	return d
}

func (n *node) SetSlowdown(f float64) { n.slow.Store(math.Float64bits(f)) }

func (n *node) work(cost time.Duration, quit <-chan struct{}) {
	for {
		select {
		case <-quit:
			return
		case q := <-n.queue:
			if err := q.ctx.Err(); err != nil {
				q.done <- err
				continue
			}
			time.Sleep(time.Duration(float64(cost) * math.Float64frombits(n.slow.Load())))
			q.done <- nil
		}
	}
}

// NodeFor gives the node that holds a channel's messages.
func (d *DB) NodeFor(channel string) int {
	h := fnv.New32a()
	h.Write([]byte(channel))
	return int(h.Sum32() % uint32(d.cfg.Nodes))
}

func (d *DB) SetSlowdown(nodeIdx int, f float64) { d.nodes[nodeIdx].SetSlowdown(f) }

// Query reads a channel's latest messages.
func (d *DB) Query(ctx context.Context, channel string) error {
	d.count(channel)
	q := &query{ctx: ctx, done: make(chan error, 1)}
	select {
	case d.nodes[d.NodeFor(channel)].queue <- q:
	default:
		return ErrOverloaded
	}
	select {
	case err := <-q.done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (d *DB) count(channel string) {
	s := int(time.Since(d.start) / time.Second)
	d.mu.Lock()
	c := d.perSecond[channel]
	for len(c) <= s {
		c = append(c, 0)
	}
	c[s]++
	d.perSecond[channel] = c
	d.mu.Unlock()
}

// QueriesPerSecond gives how many queries for channel reached the database in
// each second of the run.
func (d *DB) QueriesPerSecond(channel string) []int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]int(nil), d.perSecond[channel]...)
}
