# conn-reuse-lab

Over HTTP/1, a connection can carry the next response only after the current one has been read to the end. Close a response early in Go 1.26 and the connection is thrown away. Go 1.27 fixes this by reading the leftovers for you, and the Go team now recommends that you "simply close" the body. **When should you still read it yourself?**

This lab starts from the Go blog's [Better HTTP/1 connection reuse](https://go.dev/blog/http-connection-reuse) and looks for the point where the fix stops working. After you close a body, Go 1.27 reads for at most 50 ms or 256 KB. The article gives both limits but doesn't show what happens when they're reached.

## The setup

- **Two versions:** the same program built with Go 1.26.12 and Go 1.27.5.
- **The network:** client and server run in one Docker container, with delay added by Linux (`tc netem`). We asked for round trips of 1, 20 and 100 ms and measured 2, 22 and 102 ms. Packets are limited to 1,500 bytes, as on a normal network.
- **The connection:** HTTP/1.1 over TLS 1.3.
- **The load:** 100 requests, one after another. Each case ran 3 times.

| Client | What it does with the body |
|---|---|
| close only | closes it without reading |
| decode JSON | `json.NewDecoder(resp.Body).Decode(&v)`, then closes |
| read everything | `io.Copy(io.Discard, resp.Body)`, then closes |

Bodies are one JSON object and a newline, from 100 B to 1 MB. In the **late newline** case the newline arrives 2 ms after the object.

## Results

`go run ./experiments/limits`, all tables in [`results/results.md`](results/results.md), every run in [`results/runs.csv`](results/runs.csv).

**100 ms round trip: connections opened for 100 requests, and time per request**

| body | client | connections, 1.26 | connections, 1.27 | time, 1.26 | time, 1.27 |
|---|---|---|---|---|---|
| 100 B | close only | 100 | 2 | 308 ms | 105 ms |
| 10 KB | close only | 100 | 2–3 | 309 ms | 104 ms |
| **100 KB** | **close only** | 100 | **100** | 309 ms | **309 ms** |
| 100 KB | read everything | 1 | 1 | 109 ms | 109 ms |
| 1 MB | close only | 100 | 100 | 309 ms | 309 ms |
| 1 MB | read everything | 1 | 1 | 113 ms | 136 ms |
| late newline | decode JSON | 100 | 3 | 309 ms | 104 ms |

**Where Go 1.27 stops keeping the connection (close only, connections opened)**

| body | 1 ms round trip | 20 ms | 100 ms |
|---|---|---|---|
| 10 KB | 2–3 | 2–3 | 2–3 |
| 12 KB | 2–3 | 2 | **100** |
| 80 KB | 2–4 | 2–3 | **100** |
| 100 KB | 2–6 | **100** | **100** |
| 200 KB | 2–6 | **100** | **100** |
| 1 MB | **100** | **100** | **100** |

## What it shows

1. **The fix works for small bodies.** At 100 ms, a 100 B body went from 100 connections to 2, and from 308 to 105 ms per request.

2. **It stops working on slow links, where new connections cost most.** At 100 ms, anything from 12 KB up opened a new connection for every request, the same as Go 1.26. At 20 ms the cutoff was between 80 and 100 KB.

3. **The limit that matters is usually the 50 ms, not the 256 KB.** A new connection sends about 10 packets, then waits for a reply before sending more. At 100 ms that reply can't arrive in time, so only what fits in the first batch gets read. At 20 ms there is time for two more batches, each about twice the one before.

4. **Reading the body pays for itself quickly, but the first request is slower.** With 100 KB at 100 ms, the first request took 617 ms instead of 309. Later ones took about 102 ms instead of 308, so it paid off by the third request. The connection also speeds up as it's used, which a new one never gets to do.

5. **Decoding JSON was as good as reading everything when the server sent a `Content-Length`.** The article warns that the newline after a JSON object can cost you the connection. On Go 1.26 that happened on every request when the newline arrived late, and never when the response had a length. Go 1.27 fixes the late case.

**The predictions.** Logged before any run: 100 connections for 100 KB at 100 ms, which was right, and a cutoff of about 14 KB at 100 ms, which was too high. It was between 10 and 12 KB, probably because setting up the connection uses some of the first batch.

## So when should you read it?

- **Go 1.26 or earlier:** always, unless the body is very large.
- **Go 1.27 or later:** when the body is over about 10 KB, the server is far away, and you'll call it again soon. Within one data center, closing was enough up to at least 200 KB.
- **One-off requests and very large bodies:** just close. Reading would cost more than a new connection.

## Limits of this lab

- **This is HTTP/1 only.** HTTP/2 doesn't have the problem, and Go uses it by default over HTTPS when the server supports it. Plain HTTP between services is the more likely place to meet this.
- Most code reads the body anyway. This matters where it doesn't: status checks, error paths, and stopping early.
- There is no bandwidth limit, so reading 1 MB looks cheaper here than it would on a slow link.
- Requests follow each other at once. On Linux, a connection left idle slows down again by default, so reading the body would save less with long gaps.
- Use the connection counts more than the times. Run alone, the 100 KB cases gave the same counts ([`results/one_at_a_time.md`](results/one_at_a_time.md)), but at 1 ms "close only" on Go 1.26 took 8.6 ms instead of 13.
- The server is built with the same Go version as the client, and there is no packet loss.
- The cutoffs belong to Go 1.27.5. The article says the behavior may change.

## Run it

Requires Go 1.26 or later and Docker. The first run downloads both Go versions.

```sh
go run ./experiments/limits                               # everything, about 1 min
go run ./experiments/limits -rtt 100 -body "100 KB"       # one round trip, one body
go run ./experiments/limits -parallel 1 -runs 1 -rtt 20   # one case at a time
GOTOOLCHAIN=go1.27.5 go test ./...                        # a few seconds; also try go1.26.12
```

## Layout

- `probe/`: the server, the three clients and the connection count, with tests.
- `experiments/limits/`: builds both versions, runs every case in a container and prints the tables.
- `notes/lesson.md`: our notes on the article and Go's source.
- `REFERENCES.md`: every source used.

Based on [Better HTTP/1 connection reuse](https://go.dev/blog/http-connection-reuse) by Nicholas Husin and Damien Neil (2026).
