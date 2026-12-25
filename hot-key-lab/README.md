# hot-key-lab

Someone posts `@everyone` in a huge channel and thousands of people open it at once. All of those reads land on the few database nodes that store the channel. **How much load does merging identical reads remove, and what happens when the merging goes wrong?**

This lab rebuilds the "data services" layer from Discord's [How Discord Stores Trillions of Messages](https://discord.com/blog/how-discord-stores-trillions-of-messages) in Go: request coalescing, plus routing each channel to one instance. Discord says it helped "significantly" but gives no number, so this lab measures one.

## The setup

- **The database:** 6 nodes, each running 4 queries at a time with 100 queue slots. A query takes 10 ms, so a node handles 400 queries/s. Each channel lives on one node, which stands in for Discord's group of 3 replicas.
- **The data service:** 8 instances between the callers and the database, each its own HTTP server.
- **Normal traffic:** 120 channels at 0.5 reads/s each, with random (Poisson) arrivals. 18 of them share the hot channel's node: the **neighbors**.
- **The spike:** 2,000 reads/s on one channel, from 10 s to 30 s of a 40 s run. That is 5 times what its node can handle.
- **Callers:** give up after 1 s and don't retry. Retries were the subject of [resilience-lab](../resilience-lab).

**Four setups.** Each adds one thing to the one before.

| Setup | What it adds |
|---|---|
| none | every request queries the database, through a random instance |
| coalescing | requests for a channel that arrive at an instance while a read is running share that read |
| coalescing + routing | every request for a channel goes to the same instance (rendezvous hashing, a form of consistent hashing) |
| + detached read | the shared read has its own 1 s timeout and is cancelled only when nobody is waiting. In the two setups above, it runs under the first caller's request |

**Four scenarios.** All setups run at the same time, each against its own database.

| Scenario | What happens |
|---|---|
| viral | the spike on a healthy database |
| slow-db | the same spike while the hot channel's node is 5x slower |
| routing-breaks | the same spike, with requests going to random instances from 15 s to 25 s |
| impatient | the same spike with the hot node 15x slower, and 20% of the hot channel's callers giving up after 100 ms |

## Results

`go run ./experiments/viral`, full output in [`results/results.md`](results/results.md), hot-channel queries per second in [`results/hot_db_queries_by_second.csv`](results/hot_db_queries_by_second.csv). Numbers are for requests sent during the spike. Channels on the other five nodes stayed at 100% in every run. A second run with other random arrivals (`-seed 2`) gave the same findings: query rates with coalescing within 1/s, and the patient callers' success within a point. Success and p99 with no protection, and p99 in the slow scenarios, move more.

**viral: 2,000 reads/s on one channel**

| setup | hot DB queries/s | hot OK | hot p99 | neighbors OK | neighbors p99 |
|---|---|---|---|---|---|
| none | 2013 | 19.9% | 262 ms | 16.4% | 261 ms |
| coalescing | 389 | 100.0% | 20 ms | 100.0% | 24 ms |
| **coalescing + routing** | **95** | 100.0% | 10 ms | 100.0% | 10 ms |
| + detached read | 95 | 100.0% | 10 ms | 100.0% | 10 ms |

**slow-db: the hot node is 5x slower**

| setup | hot DB queries/s | hot OK | hot p99 | neighbors OK | neighbors p99 |
|---|---|---|---|---|---|
| none | 2013 | 0.4% | 1000 ms | 0.6% | 99 ms |
| coalescing | 71 | 100.0% | 141 ms | 100.0% | 165 ms |
| **coalescing + routing** | **20** | 100.0% | 50 ms | 100.0% | 50 ms |
| + detached read | 20 | 100.0% | 50 ms | 100.0% | 50 ms |

**routing-breaks: hot DB queries/s with routing working and broken**

| setup | routing working | routing broken |
|---|---|---|
| none | 2016 | 2011 |
| coalescing | 390 | 388 |
| **coalescing + routing** | 95 | **389** |
| + detached read | 95 | 389 |

**impatient: the hot node is 15x slower, 20% of callers give up after 100 ms**

| setup | hot DB queries/s | hot OK (patient callers) | hot p99 | neighbors OK |
|---|---|---|---|---|
| none | 2013 | 0.2% | 931 ms | 1.1% |
| coalescing | 23 | 93.9% | 586 ms | 100.0% |
| coalescing + routing | 7 | 87.5% | 152 ms | 100.0% |
| **+ detached read** | 7 | **100.0%** | 152 ms | 100.0% |

## What it shows

1. **One hot channel takes its neighbors down with it.** With no protection, 16.4% of the neighbors' reads succeeded, though they sent only about 9 reads/s between them. Channels on other nodes didn't notice.

2. **Coalescing alone cut the hot channel's queries about 5x, and routing made it about 21x.** From 2,013 queries/s to 389, then to 95. Without routing, each of the 8 instances runs its own read of the same channel.

3. **Coalescing without routing leaves almost no headroom.** 389 queries/s against a node that handles 400. It held here, but with more instances it would send more queries.

4. **The slower the database, the more coalescing saves.** One instance runs one read at a time per channel, so with routing the hot channel costs at most 1 ÷ (query time): about 100/s at 10 ms and 20/s at 50 ms. Load falls just when the database is struggling.

5. **When routing breaks, load jumps 4x at once.** From 95 to 389 queries/s, with the same traffic. The node here could just absorb it. One sized for the routed load could not, and a load test with routing working would never show it.

6. **If the first caller owns the shared read, their leaving fails everyone waiting.** With 20% impatient callers, 12.5% of the *patient* callers got an error. Routing made this worse than coalescing alone (87.5% OK against 93.9%), because more callers wait on each read. Giving the read its own context fixed it, at no extra database load. The article doesn't mention this case.

## Limits of this lab

- One process on one machine, and database work is simulated with `time.Sleep`. The query counts carry over better than the latencies.
- One node stands in for a replica group, so there are no quorum reads.
- The instance that owns the hot channel isn't a bottleneck here: 2,000 small responses/s is easy for it. With enough traffic it would be, and the channel would have to be spread over a few instances.
- Shared reads also share errors. The lab doesn't measure what happens if everyone waiting then retries at once.
- Reads only. Messages aren't being written during the spike.

## Run it

Requires Go 1.26 or later. No other dependencies.

```sh
go run ./experiments/viral                     # all four scenarios, about 2 min 40 s
go run ./experiments/viral -scenario viral     # one: viral, slow-db, routing-breaks or impatient
go run ./experiments/viral -csv out.csv        # also save hot-channel queries per second
go test ./...                                  # about 13 s; -short skips the two 6 s runs
```

## Layout

- `coalesce/`: merges calls that are in flight for the same key, with the leader-owned and detached modes, and tests.
- `route/`: picks the instance for a channel, with tests.
- `experiments/viral/`: the database, the data service, the traffic and the scenarios.
- `notes/lesson.md`: our notes on the article and the other sources.
- `REFERENCES.md`: every source used.

Based on [How Discord Stores Trillions of Messages](https://discord.com/blog/how-discord-stores-trillions-of-messages) by Bo Ingram at Discord (2023).
