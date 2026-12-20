# resilience-lab

A checkout service calls a payment service. The payment service goes down for 20 seconds. When it comes back, **which retry strategy lets it recover by itself?**

This repo runs four strategies side by side against a real HTTP server and measures what happens.

## The setup

- **Payment service:** 10 workers, 100 ms per payment, so it handles 100 payments/sec. Up to 300 requests can wait in its queue; after that it rejects new ones.
- **Traffic:** 80 new payments/sec, steady, for 90 s: 10 s healthy, a 20 s outage (requests are accepted but not processed), then 60 s to recover.
- **Client:** 1 s timeout per attempt, up to 4 attempts, same transaction ID on every attempt, so a retry never charges twice.
- **Recovered** means 5 seconds in a row with at least 99% of payments succeeding.

| Strategy | Retries |
|---|---|
| no retries | 1 attempt only |
| immediate retries | up to 4 attempts, no wait |
| backoff + jitter | up to 4 attempts, full jitter, 200 ms base, 5 s cap |
| backoff + jitter + budget | as above, plus a token bucket: 50 tokens, each success earns 0.1, each retry costs 1 |

## Results

`go run ./experiments/recovery` (per-second data in [`results/recovery.csv`](results/recovery.csv)):

| Strategy | Recovered after outage | Payments OK | Calls per payment | Charged but reported failed |
|---|---|---|---|---|
| no retries | 12 s | 65.6% | 1.00 | 1184 |
| immediate retries | **never** | 10.8% | 3.68 | 2229 |
| backoff + jitter | **never** | 10.8% | 3.68 | 3965 |
| backoff + jitter + budget | 11 s | 65.6% | 1.01 | 1132 |

"Charged but reported failed" counts payments that went through even though every attempt timed out for the caller: the money moved, but the user was told it failed. No payment was charged twice under any strategy.

**What happened.** When the service comes back, its queue is full: 300 requests at 100/sec is a 3 s wait, but callers give up after 1 s. Every attempt times out, every caller retries, and 80 payments/sec turn into about 290 requests/sec against 100/sec of capacity. The queue never drains. Backoff and jitter spread the retries out over time, but every payment still makes 4 attempts, so the load is the same. Only the budget cuts the number of retries: when nothing succeeds, no tokens are earned, retries stop, and the load drops back to 80/sec.

**When it doesn't matter.** Shrink the queue so the wait is shorter than the timeout, and every strategy recovers:

| Run | no retries | immediate | backoff + jitter | budget |
|---|---|---|---|---|
| `-queue 50` (0.5 s wait) | 1 s | 1 s | 0 s | 1 s |
| `-duplicate 10ms` (cheap repeat requests) | 12 s | 8 s | 16 s | 9 s |

The rule of thumb: **max queue ≤ throughput × client timeout**. Past that, the server spends its time on requests whose callers have already left.

Timings vary by a second or so between runs.

## Run it

Requires Go 1.26 or later.

```sh
go run ./experiments/recovery                  # default run, about 90 s
go run ./experiments/recovery -queue 50        # shorter queue
go run ./experiments/recovery -duplicate 10ms  # cheap duplicate requests
go run ./experiments/recovery -csv out.csv     # save per-second results
go test ./...
```

## Also here

[`experiments/contention.py`](experiments/contention.py) is a different problem: 100 clients race to update one row, and only one wins each round. It is a compact rewrite of the model in [aws-arch-backoff-simulator](https://github.com/aws-samples/aws-arch-backoff-simulator). Average of 100 runs, `python3 experiments/contention.py`:

| Backoff | Write attempts | Time until all done |
|---|---|---|
| none | 2427 | 2020 ms |
| exponential, no jitter | 1866 | 63971 ms |
| equal jitter | 811 | 6543 ms |
| full jitter | 795 | 4872 ms |
| decorrelated jitter | 1000 | 4543 ms |

Backoff without jitter cuts the attempts a little but takes 30× longer, because everyone keeps retrying at the same moment.

## Notes and sources

- [`notes/lesson.md`](notes/lesson.md): the lesson behind this, in my own words.
- [`REFERENCES.md`](REFERENCES.md): the main article, [Timeouts, retries, and backoff with jitter](https://builder.aws.com/content/3EumjoZascWd1oZiEgL8ORlv3qE/timeouts-retries-and-backoff-with-jitter) by Marc Brooker (AWS Builders' Library), and everything else used.
