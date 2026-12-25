## viral: an @everyone: 2,000 reads/s on one channel for 20 s

During the spike (10s to 30s). Neighbors: the 18 normal channels on the hot channel's node.

| setup | hot DB queries/s | hot OK | hot p99 | neighbors OK | neighbors p99 | other channels OK |
|---|---|---|---|---|---|---|
| none | 2013 | 19.9% | 262 ms | 16.4% | 261 ms | 100.0% |
| coalescing | 389 | 100.0% | 20 ms | 100.0% | 24 ms | 100.0% |
| coalescing + routing | 95 | 100.0% | 10 ms | 100.0% | 10 ms | 100.0% |
| + detached read | 95 | 100.0% | 10 ms | 100.0% | 10 ms | 100.0% |

## slow-db: the same spike while the hot channel's node is 5x slower (compaction)

During the spike (10s to 30s). Neighbors: the 18 normal channels on the hot channel's node.

| setup | hot DB queries/s | hot OK | hot p99 | neighbors OK | neighbors p99 | other channels OK |
|---|---|---|---|---|---|---|
| none | 2013 | 0.4% | 1000 ms | 0.6% | 99 ms | 100.0% |
| coalescing | 71 | 100.0% | 141 ms | 100.0% | 165 ms | 100.0% |
| coalescing + routing | 20 | 100.0% | 50 ms | 100.0% | 50 ms | 100.0% |
| + detached read | 20 | 100.0% | 50 ms | 100.0% | 50 ms | 100.0% |

## routing-breaks: the same spike; routing falls back to random instances from 15 s to 25 s

During the spike (10s to 30s). Neighbors: the 18 normal channels on the hot channel's node.

| setup | hot DB queries/s | hot OK | hot p99 | neighbors OK | neighbors p99 | other channels OK |
|---|---|---|---|---|---|---|
| none | 2013 | 19.9% | 262 ms | 18.1% | 262 ms | 100.0% |
| coalescing | 389 | 100.0% | 20 ms | 100.0% | 24 ms | 100.0% |
| coalescing + routing | 242 | 100.0% | 19 ms | 100.0% | 24 ms | 100.0% |
| + detached read | 242 | 100.0% | 19 ms | 100.0% | 24 ms | 100.0% |

Hot DB queries/s with routing working (10s-15s, 25s-30s) vs broken (15s-25s):

| setup | routing working | routing broken |
|---|---|---|
| none | 2016 | 2011 |
| coalescing | 390 | 388 |
| coalescing + routing | 95 | 389 |
| + detached read | 95 | 389 |

## impatient: the same spike while the hot node is stalling (15x slower); 20% of callers give up after 100 ms

During the spike (10s to 30s). Neighbors: the 18 normal channels on the hot channel's node.

| setup | hot DB queries/s | hot OK (patient callers) | hot p99 | neighbors OK | neighbors p99 | other channels OK |
|---|---|---|---|---|---|---|
| none | 2013 | 0.2% | 931 ms | 1.1% | 899 ms | 100.0% |
| coalescing | 23 | 93.9% | 586 ms | 100.0% | 767 ms | 100.0% |
| coalescing + routing | 7 | 87.5% | 152 ms | 100.0% | 238 ms | 100.0% |
| + detached read | 7 | 100.0% | 152 ms | 100.0% | 226 ms | 100.0% |

