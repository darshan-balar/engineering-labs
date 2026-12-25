package main

import (
	"fmt"
	"time"

	"github.com/darshan-balar/engineering-labs/hot-key-lab/coalesce"
)

func dbConfig() DBConfig {
	// 6 nodes x 4 workers x 10 ms: each node handles 400 queries/s.
	return DBConfig{Nodes: 6, Workers: 4, Queue: 100, Cost: 10 * time.Millisecond}
}

const (
	instances      = 8
	normalChannels = 120
	normalRate     = 0.5 // requests/s per normal channel, 60/s in total
	hotChannel     = "hot"
	callerTimeout  = time.Second
	sharedTimeout  = time.Second // Detached: limit for the shared read
)

func channelName(i int) string { return fmt.Sprint("ch-", i) }

// Setup is one way to run the data service.
type Setup struct {
	Name     string
	Coalesce bool
	Mode     coalesce.Mode
	Route    bool // send each channel to the same instance
}

var setups = []Setup{
	{Name: "none"},
	{Name: "coalescing", Coalesce: true, Mode: coalesce.Leader},
	{Name: "coalescing + routing", Coalesce: true, Mode: coalesce.Leader, Route: true},
	{Name: "+ detached read", Coalesce: true, Mode: coalesce.Detached, Route: true},
}

// Scenario is one incident. The hot channel jumps from normal traffic to
// HotRate requests/s between SpikeFrom and SpikeTo.
type Scenario struct {
	Name, Desc         string
	Total              time.Duration
	SpikeFrom, SpikeTo time.Duration
	HotRate            float64
	HotNodeSlowdown    float64       // the hot channel's node is this many times slower for the whole run
	RouteBrokenFrom    time.Duration // routing falls back to random instances between these times
	RouteBrokenTo      time.Duration
	ImpatientShare     float64       // share of hot-channel callers who give up early
	ImpatientTimeout   time.Duration // and how early
}

func scenarios() []Scenario {
	base := Scenario{Total: 40 * time.Second, SpikeFrom: 10 * time.Second, SpikeTo: 30 * time.Second, HotRate: 2000}
	viral := base
	viral.Name, viral.Desc = "viral", "an @everyone: 2,000 reads/s on one channel for 20 s"

	slow := base
	slow.Name, slow.Desc = "slow-db", "the same spike while the hot channel's node is 5x slower (compaction)"
	slow.HotNodeSlowdown = 5

	broken := base
	broken.Name, broken.Desc = "routing-breaks", "the same spike; routing falls back to random instances from 15 s to 25 s"
	broken.RouteBrokenFrom, broken.RouteBrokenTo = 15*time.Second, 25*time.Second

	impatient := base
	impatient.Name, impatient.Desc = "impatient", "the same spike while the hot node is stalling (15x slower); 20% of callers give up after 100 ms"
	impatient.HotNodeSlowdown = 15
	impatient.ImpatientShare, impatient.ImpatientTimeout = 0.2, 100*time.Millisecond

	return []Scenario{viral, slow, broken, impatient}
}
