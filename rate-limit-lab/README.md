# rate-limit-lab

Many tenants share one API. Something goes wrong: a runaway script, an expensive endpoint, a month-end rush, a slow database. **Which limiter layer keeps everyone else working, and what does each layer cost?**

This repo builds the four limiters from Stripe's [Scaling your API with rate limiters](https://stripe.com/blog/rate-limiters) as Go middleware, adds them one at a time in front of a real HTTP server, and runs four incidents against each setup.

## The setup

- **The API:** 10 workers behind one queue (200 slots). `POST /orders` is critical and takes 50 ms. `GET /orders` takes 50 ms. `GET /report` is sheddable and takes 1 s. Capacity is 200 order requests per second.
- **Normal traffic:** 20 tenants with random (Poisson) arrivals. In total: 50 writes/s, 50 reads/s and 1 report/s. That uses 6 of the 10 workers.
- **Callers:** give up after 1 s (5 s for reports), and don't retry. Retries were the subject of [resilience-lab](../resilience-lab).
- **Transport:** HTTP/2 over localhost, so a caller that gives up cancels its request on the server too.

**Seven setups.** Each adds one layer to the one before. The last two add different shedders to "+ reserve".

| Setup | What it adds | Rejects with |
|---|---|---|
| none | nothing | |
| global cap | one token bucket for everyone: 150 req/s (the naive version) | 429 |
| tenant rate | per-tenant token bucket: 20 req/s, burst 40 (Stripe's request rate limiter) | 429 |
| + concurrency | at most 3 requests in flight per tenant (Stripe's concurrent requests limiter) | 429 |
| + reserve | non-critical requests may hold at most 7 of 10 workers (Stripe's fleet usage load shedder) | 503 |
| + stripe shedder | a port of the worker utilization shedder in [Stripe's gist](https://gist.github.com/ptarjan/e38f45f2dfe601419ca3af937fff574d), with the gist's numbers: 28 s before shedding, 120 s to shed everything | 503 |
| + deadline shedder | instead: shed a class when recent requests waited longer than it should (50 ms for reports, 150 ms for reads, 500 ms for writes), and skip queued work whose caller has gone ([AWS](https://builder.aws.com/content/3Eun1EEyX6p2e3VYNyRLSJzLuMV/using-load-shedding-to-avoid-overload)) | 503 |

All limiters keep their state in process memory, fail open if they panic, and support a shadow mode that logs without rejecting.

**Four incidents.** The short ones run 40 s with the incident from 10 s to 30 s. All setups run at the same time, each against its own server.

| Incident | What happens |
|---|---|
| noisy | one tenant's script loops: 400 reads/s |
| expensive | one tenant asks for 8 reports/s. That's under its rate limit but needs 8 workers |
| month-end | every tenant runs reports at once: 10/s in total, each tenant within its own limits |
| slow-db | a dependency slows down: every request takes 3x as long, for 180 s |

## Results

`go run ./experiments/incidents`, full output in [`results/results.md`](results/results.md), per-second write success in [`results/writes_by_second.csv`](results/writes_by_second.csv). Numbers are for the other tenants' requests sent during the incident, and vary by about a point between runs.

**noisy: one tenant sends 400 reads/s**

| setup | writes OK | reads OK | reports OK | write p99 | noisy tenant served/s | others rejected with a worker free |
|---|---|---|---|---|---|---|
| none | 2.4% | 3.1% | 45.8% | 957 ms | 13 of 401 | 0 |
| global cap | 33.9% | 30.8% | 37.5% | 632 ms | 125 of 401 | 1088 |
| **tenant rate** | **100.0%** | **100.0%** | **100.0%** | 188 ms | 22 of 401 | 0 |
| + concurrency | 99.7% | 99.5% | 100.0% | 150 ms | 20 of 401 | 7 |
| + reserve | 99.7% | 88.6% | 91.7% | 72 ms | 19 of 401 | 96 |
| + stripe shedder | 99.7% | 89.0% | 91.7% | 72 ms | 19 of 401 | 93 |
| + deadline shedder | 99.7% | 88.8% | 91.7% | 72 ms | 19 of 401 | 95 |

**expensive: one tenant asks for 8 reports/s**

| setup | writes OK | reads OK | reports OK | write p99 | that tenant served/s |
|---|---|---|---|---|---|
| none | 9.3% | 10.6% | 83.3% | 955 ms | 7 of 9 |
| global cap | 9.3% | 10.6% | 79.2% | 955 ms | 6 of 9 |
| tenant rate | 9.3% | 10.6% | 79.2% | 955 ms | 7 of 9 |
| **+ concurrency** | **98.7%** | **97.2%** | 95.8% | 305 ms | 3 of 9 |
| + reserve | 99.8% | 76.0% | 70.8% | 89 ms | 3 of 9 |
| + stripe shedder | 99.8% | 76.1% | 70.8% | 89 ms | 3 of 9 |
| + deadline shedder | 99.8% | 75.1% | 75.0% | 89 ms | 3 of 9 |

**month-end: every tenant runs reports at once**

| setup | writes OK | reads OK | reports OK | write p99 |
|---|---|---|---|---|
| none | 6.9% | 8.2% | 70.1% | 873 ms |
| global cap | 6.9% | 8.2% | 70.1% | 873 ms |
| tenant rate | 6.9% | 8.2% | 69.2% | 873 ms |
| + concurrency | 61.7% | 58.3% | 64.7% | 898 ms |
| **+ reserve** | **99.3%** | 47.3% | 45.2% | 111 ms |
| + stripe shedder | 99.1% | 49.4% | 44.3% | 111 ms |
| + deadline shedder | 99.4% | 45.6% | 45.7% | 111 ms |

**slow-db: every request takes 3x as long, for 180 s**

| setup | writes OK | writes OK, first 30 s | writes OK, last 30 s | writes got 429 | reports OK | reports OK in the 30 s after | others rejected with a worker free |
|---|---|---|---|---|---|---|---|
| none | 0.7% | 4.3% | 0.0% | 0.0% | 6.0% | 97.8% | 0 |
| global cap | 0.7% | 4.3% | 0.0% | 0.0% | 5.4% | 100.0% | 0 |
| tenant rate | 0.7% | 4.3% | 0.0% | 0.0% | 5.4% | 100.0% | 0 |
| + concurrency | 54.4% | 51.3% | 57.5% | 42.3% | 53.9% | 97.8% | 10 |
| + reserve | 90.6% | 89.7% | 89.8% | 9.4% | 32.3% | 91.1% | 81 |
| + stripe shedder | 93.7% | 89.5% | 98.4% | 6.3% | 14.4% | **0.0%** | 2269 |
| + deadline shedder | **94.5%** | **95.3%** | 93.3% | 5.5% | 1.2% | 88.9% | 85 |

## What it shows

1. **Each incident is fixed by a different layer.** Other tenants' writes go from 2.4% to 100% with the tenant rate limit (noisy), from 9.3% to 98.7% with the concurrency limit (expensive), and from 61.7% to 99.3% with the reservation (month-end). The layers that come before each fix do nothing for that incident. That's why Stripe runs all four.

2. **A global cap protects the server, not the tenants.** Set below capacity at 150/s, it still gave the noisy tenant 125 requests/s and everyone else 34% of their writes. A limit has to be per tenant to be fair.

3. **Every layer costs something.** With the reservation, 11% of reads failed during the noisy incident, against none with the tenant rate limit alone. Some of those rejections came while a worker was free: 96 over the run. During month-end, writes were saved by turning away half of the reads and reports.

4. **The concurrency limit turns on good tenants when the server slows down.** In-flight = rate × latency. When requests take 3x as long, normal tenants hit the limit of 3: 42% of writes got 429 with that layer alone. With every layer on, the deadline shedder's remaining write failures were all 429s from this limit (94.5% OK + 5.5% 429 = 100%). The property that caught the expensive tenant penalizes everyone during a slowdown.

5. **Stripe's shedder is slow in both directions, by design.** In the first 30 s of the slowdown it did no better than the reservation alone (89.5%). It got to 98.4% only in the last 30 s. When the slowdown ended, it kept shedding: **no reports succeeded in the following 30 s**, and it turned away 2,269 requests from tenants while a worker was free.

6. **A deadline-based shedder reacts at once and stops at once.** It reached 95.3% in the first 30 s. When the slowdown ended, 88.9% of reports succeeded in the next 30 s, close to the reservation alone (91.1%). The cost is that it sheds sheddable work hard: 1.2% of reports succeeded during the slowdown. No setup kept writes at 99% through a 3x slowdown.

7. **A bug in Stripe's sample code.** The gist sets `RESTING_SHED_AMOUNT = -NUMBER_OF_SECONDS_BEFORE_SHEDDING_STARTS / NUMBER_OF_SECONDS_TO_SHED_ALL_TRAFFIC`, which is `-28 / 120` in integer arithmetic. Ruby rounds that down to **-1**, not -0.233. A server that has been healthy for a while then takes 120 s of full overload before shedding anything, not 28 s, and 240 s at 90% load instead of 56 s. See `TestGistIntegerDivision` in [`limiter/limiter_test.go`](limiter/limiter_test.go).

## Limits of this lab

- One server in one process. At larger scale, Uber and Databricks (see [REFERENCES.md](REFERENCES.md)) take the shared counter off the request path and accept a limit that is a few seconds late or a few percent loose. This lab doesn't measure that.
- Work is simulated with `time.Sleep`, so the server's own CPU isn't the bottleneck. Rejections here are free; in a real server they cost something.
- Callers don't retry and don't read `Retry-After`.
- The settings (3 in flight, 7 of 10 workers, the shedder thresholds) were chosen once and not tuned. Other values move the trade-offs, not the pattern.

## Run it

Requires Go 1.26 or later. No other dependencies.

```sh
go run ./experiments/incidents                     # all four incidents, about 5.5 minutes
go run ./experiments/incidents -scenario noisy     # one incident: noisy, expensive, month-end or slow-db
go run ./experiments/incidents -csv out.csv        # also save per-second write success
go test ./...                                      # about 10 s; -short skips the 6 s run
```

## Layout

- `limiter/`: the middleware and the five checks (rate, concurrency, reserve, utilization shedder, deadline shedder), with tests.
- `experiments/incidents/`: the API server, the traffic and the incidents.
- `notes/lesson.md`: our notes on the article and the other sources.
- `REFERENCES.md`: every source used.

Based on [Scaling your API with rate limiters](https://stripe.com/blog/rate-limiters) by Paul Tarjan at Stripe (2017).
