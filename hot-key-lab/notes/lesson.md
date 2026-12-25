# Lesson: hot partitions and request coalescing

Source: Discord, "How Discord Stores Trillions of Messages" (2023), plus the other sources in [REFERENCES.md](../REFERENCES.md). Marked **[source]** when it comes from a source, **[ours]** when it is our own reasoning or example numbers.

## 1. The problem: a hot partition

- **[source]** Discord groups messages by channel and a time window (the 2017 post says about 10 days per window). One group is a partition, and each partition is stored on 3 nodes. In early 2022 the Cassandra cluster had 177 nodes.
- **[source]** Many people reading one channel at once make that partition "hot". The nodes holding it fall behind, and because reads and writes need a quorum, every other query that touches those nodes slows down too.
- **[ours]** Example: 20,000 people open the channel within 2 s after an `@everyone` = 10,000 reads/s on 3 machines while 174 sit mostly idle.
- Adding nodes doesn't help: the partition still lives on the same 3.

Library picture: 3 copies of a book on one shelf; a teacher sends 500 students to it at once; nobody else can reach that shelf.

## 2. Fix 1: request coalescing

- **[source]** "If multiple users are requesting the same row at the same time, we'll only query the database once." The first request starts a worker that queries the database; later requests for the same row subscribe to it; everyone gets the one answer.
- **[source]** Discord built this in Rust as "data services" between the API and the database, with no business logic. Go's `singleflight` package does the same thing.
- **[source]** Facebook's Memcache leases are the cache version of the same idea: one client per key refills the cache, the rest wait. Peak database queries on herd-prone keys fell from 17K/s to 1.3K/s.
- **[source]** Discord gives no number for how much coalescing saved, only "significantly". That is what our lab measures.

## 3. Fix 2: route each channel to one instance

- **[ours]** With 20 instances and random load balancing, each instance merges only its own share: up to 20 queries per round instead of 1.
- **[source]** Discord uses consistent hashing on the channel ID, so all requests for a channel go to the same instance.
- **[ours]** New problems: one instance carries the whole hot channel, and when instances are added or removed some channels move and briefly merge less.
- **[source]** "These improvements help a lot, but they don't solve all of our problems." They also moved to ScyllaDB: 177 Cassandra nodes became 72 ScyllaDB nodes, and p99 for fetching old messages went from 40-125 ms to 15 ms. That improvement is the database change, not coalescing.

## 4. What the article leaves out

- **[ours]** Coalescing is not a cache. It only merges requests that overlap in time. Requests sharing one query ≈ (requests per second) × (query time). At 1,000/s: 5 ms → 5 share each query (200 queries/s); 50 ms → 50 share (20 queries/s). So it removes more load exactly when the database slows down, the kind of feedback loop Marc Brooker says good caches have.
- **[ours]** Shared result means shared failure: one failed query is an error for everyone waiting, and if they all retry at once that is a retry storm (see resilience-lab).
- **[ours]** A slow first query makes everyone slow.
- **[ours]** If the shared query runs under the first caller's request, that caller leaving cancels it for everyone. Better: the query runs on its own with its own time limit; each caller waits with its own limit; the query is cancelled only when nobody is waiting.
- **[source]** Brooker: "Caches extract cacheability." **[ours]** The database ends up sized for the merged load. If merging stops (routing breaks, restarts, a bug), the full load arrives, and normal load tests never show it because merging works during them.
- Not in the article: error handling, timeouts, how much load was saved, what happens when instances change.

## Warm-up answers (user)

1. Database slows from 5 ms to 50 ms: coalescing saves more. ✔
2. Routing breaks after the database was shrunk: the database is overloaded; the load test only ran with routing working. ✔
3. The first caller cancels: all 5,000 waiting get an error. Fix proposed: start a new query if the leader leaves (works, but restarts from zero). Usual fix discussed: detach the query from any one caller.
