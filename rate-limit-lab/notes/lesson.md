# Rate limiters and load shedders

Our own notes. Sources are in [REFERENCES.md](../REFERENCES.md). Labels: **[source: X]** comes from a cited source, **[measured]** comes from something we ran, **[general]** is general engineering knowledge or our own arithmetic.

## The problem

An API has a fixed amount of capacity. Without a limit, any caller can use all of it, and then every caller suffers.

Example **[general]**: 100 workers, each request takes 100 ms on average.

- Capacity = 100 workers / 0.1 s = 1,000 requests per second (Little's law).
- Normal traffic is 600 req/s. One customer's script goes into a loop and adds 800 req/s. Total: 1,400 req/s.
- The extra 400 req/s queue up. After 5 s there are 2,000 requests queued, so a new request waits 2 s before it starts.
- With a 2 s client timeout, every caller now times out, not only the script. (Same mechanism as resilience-lab: a full queue turns slowness into failure.)

Stripe lists four situations a limiter must handle **[source: Stripe]**:
1. One user's spike should not take the API down for everyone else.
2. A buggy or abusive script floods the API.
3. Low-priority traffic (for example analytics) crowds out critical traffic (for example charges).
4. Something breaks inside, and the API must drop low-priority work to keep the important work going.

**Rate limiter vs load shedder** **[source: Stripe]**: a rate limiter decides from one user's own behavior. A load shedder decides from the state of the whole system. Both are only fair to use when the client can slow down and try later without harm. Truly real-time traffic needs more capacity instead.

## 1. Request rate limiter: N requests per second per user

Stripe's most important limiter, and the one to build first. Same limits in test and live mode. **[source: Stripe]**

It is a **token bucket** **[source: Stripe, gist]**:
- Each user has a bucket holding up to `capacity` tokens. It refills at `rate` tokens per second.
- Each request takes one token. Empty bucket: reject with **429**.
- Gist values: rate 100/s, capacity 500 (5 x rate). The article itself gives no numbers.
- Stored in Redis as two keys (tokens, last refill time) and updated by one Lua script, so the read-modify-write is atomic.

Our example with those values **[general]**: the looping script starts with 500 tokens, spends 800/s and gets 100/s back, so the bucket is empty after about 0.7 s. In that first second it gets about 600 requests through, then 100/s. Total load falls to 600 + 100 = 700 req/s, under the 1,000 capacity.

**New problem:** a rate counts requests, not their cost. A user well within 100 req/s can still use up the workers.

## 2. Concurrent requests limiter: N requests in flight per user

Example limit: 20 requests in progress at once. Meant for expensive endpoints, and for clients that retry hard when things slow down. Stripe says it "totally solved" resource contention on those endpoints. **[source: Stripe]**

Why it works **[general]**: in-flight = rate x duration (Little's law). If one endpoint takes 3 s, a user sending 100 req/s of it holds 300 workers, which is more than we have, while staying within the rate limit. With a concurrency limit of 20, that user can hold at most 20 workers, so they get about 20 / 3 s = 6.7 req/s. **The limit adapts to cost automatically:** the slower the requests, the fewer per second get through.

Implementation **[source: gist]**: a Redis sorted set per user. Add a random ID when a request starts and remove it when it ends; reject if the set already holds `capacity` entries. Entries older than 60 s are cleared, in case a request crashed before removing itself.

**New problem:** every limit so far is per user. Many well-behaved users together can still exceed capacity. Quotas are usually sold to add up to more than the fleet has (Google's example: quotas totalling over 10,000 CPUs on a 10,000-CPU backend). **[source: SRE book]**

## 3. Fleet usage load shedder: keep some capacity for critical work

Traffic is split into **critical** (creating charges) and **non-critical** (listing charges). If 20% is reserved, non-critical requests beyond 80% of the fleet get **503**. **[source: Stripe]**

The gist implements it as the concurrent requests limiter with one global key instead of a per-user key; critical requests skip the check. **[source: gist]** With 100 workers, non-critical traffic can hold at most 80, so critical requests always find at least 20 free.

**New problem:** this counts requests, so it cannot tell when the system itself is sick. If a database slows down, every request takes longer and all workers fill up even though the counts look normal.

## 4. Worker utilization load shedder: last line of defense

Watches how many workers are busy. When too many are, it sheds traffic by category in this order: test mode, then GETs, then POSTs, keeping critical methods. Triggered very rarely, only in major incidents (100 requests in the month the article reports). **[source: Stripe]**

It must act **slowly**, or it flaps: shedding drops utilization, so it stops, so utilization jumps, so it sheds again. **[source: Stripe]** Gist values **[source: gist]**:
- Below 70% busy: reduce shedding. 70% to 80%: dead zone, change nothing. Above 80%: increase shedding.
- Wait 28 s of bad utilization before shedding anything. Going from no shedding to shedding everything takes 120 s.
- Requests are dropped at random with the current shedding probability.

**New problem:** the limiters themselves can fail or misfire. That leads to the practical rules below.

## Running limiters in production [source: Stripe, gist]

- **Fail open.** If Redis is down or the limiter throws, let the request through. The gist reports an observed Redis failure rate of 0.01%. A limiter must never become a new way for the API to go down.
- **Clear errors.** 429 means "you sent too much". 503 means "we are overloaded, not your fault". Say what to do in the message.
- **Kill switches and alerts** for every limiter.
- **Dark launch.** Run each limiter in log-only mode first and see who it would have blocked before turning it on.

## Choosing the counting algorithm

| Algorithm | State per client | Weakness |
|---|---|---|
| Fixed window (reset each minute) | 1 counter | Limit 100/min allows 100 at 0:59.9 and 100 more at 1:00.0: 200 in 0.1 s **[general]** |
| Sliding log (one timestamp per request) | Up to N timestamps | Exact, but costly: 5,000/hour means up to 5,000 timestamps per client **[source: Cloudflare]** |
| Sliding window counter | 2 counters | Approximate **[source: Cloudflare]** |
| Token bucket | Tokens + last time | Two settings (rate and burst) to tune **[source: Stripe, Cloudflare]** |
| GCRA | 1 timestamp | Same behavior as a token bucket, harder to read **[source: Brandur]** |

Sliding window counter **[source: Cloudflare]**: `estimate = previous_window x (overlap fraction) + current_window`. Limit 50/min, 15 s into the minute, 42 requests last minute, 18 so far: `42 x 45/60 + 18 = 49.5`, allowed. On 400 million requests, 0.003% were wrongly allowed or blocked.

In Go, `golang.org/x/time/rate` is a token bucket (`Allow` rejects, `Wait` blocks). **[source: Go docs]**

## The client side, and other sources

- **Rejecting is not free.** For a cheap request, rejecting costs nearly as much as serving it. **[source: SRE book]** So a limiter protects you only if clients back off after a 429 or 503. This is the other half of resilience-lab's retry budget.
- **Client-side adaptive throttling** **[source: SRE book]**: each client counts `requests` and `accepts` over the last 2 minutes and drops requests itself with probability `max(0, (requests - K x accepts) / (requests + 1))`, with K = 2 preferred. Example **[general]**: 1,000 requests and 100 accepted gives (1,000 - 200) / 1,001, so about 80% are dropped before they leave the client. (The page shows this formula as an image.)
- **Measure capacity in CPU, not QPS.** Request cost changes over time and after deploys. **[source: SRE book]**
- **Four criticality levels** (`CRITICAL_PLUS`, `CRITICAL`, `SHEDDABLE_PLUS`, `SHEDDABLE`), set near the user and passed down with each call. **[source: SRE book]** This is Stripe's critical/non-critical split, more general.
- **Goodput**, not throughput, is what matters: responses that arrive before the client gives up. Drop requests whose client has already timed out. **[source: AWS]**
- **Keep rejected requests out of latency metrics.** If 60% of traffic is shed quickly, the median looks great while real requests are slow. **[source: AWS]**
- **Shedding can disable autoscaling.** If both use CPU with similar targets, shedding keeps CPU down and scaling never triggers. **[source: AWS]**

## What big tech does now (2025-2026)

Stripe's design checks a shared Redis counter on **every** request. The two most recent large-scale write-ups both removed that call from the request path.

**Uber, Feb 2026** **[source: Uber]**
- Before: each team had its own limiter, often Redis counters. Configs were inconsistent, changing a limit needed a redeploy, and Redis added latency. A central Redis counter at Uber's scale was estimated to need "hundreds of Redis clusters".
- Now: a Global Rate Limiter inside the service mesh, so services need no code changes. Proxies report per-host load to zone aggregators, which report to regional controllers. Controllers compare global load with the limit every second and push back a drop ratio.
- On each request the proxy only checks for an active drop directive and drops at random with that probability: `drop_ratio = (actual_rps - limit_rps) / actual_rps`. At 1.5x the limit that drops 33%. There is no per-request counting and no per-request call.
- They tried per-proxy token buckets first and dropped them. Capacity was split unfairly when callers outnumbered the limit, and bursty hosts dropped requests while global load was under the limit.
- Cost: enforcement lags real traffic by up to 2-3 s. Fails open if the control plane is down.
- Results: about 80M req/s across 1,100+ services. P99.5 latency went from hundreds of ms to tens of ms ("up to 90%"). One service survived a surge from 22K to 367K req/s. They call that 15x; it is 16.7x **[general]**.
- Limits are now computed automatically from weeks of traffic history plus headroom, and tried in shadow mode first. This is Stripe's dark launch, automated.

**Databricks, Sep 2025** **[source: Databricks]**
- Before: Envoy called a rate-limit service backed by one Redis. Two network hops (P99 10-20 ms on one cloud), limited throughput, and Redis as a single point of failure.
- Now: counters live in memory, sharded across servers. Clients make no remote call per request. They admit optimistically, count locally, and report every 100 ms. The server replies with which keys to reject and at what rate, using `(estimatedQps - limit) / estimatedQps`, the same formula as Uber's.
- They accept going a few percent over a limit (5% is their example) in exchange for "up to 10x" better tail latency.
- They later went **back to token buckets**, kept in memory on the server. A bucket allows controlled bursts and "remembers" overuse by going negative. Uber moved away from token buckets. Different conclusions, worth discussing.

**OpenAI, Feb 2026** **[source: OpenAI]**
- For paid products, hitting a limit need not mean stopping. Codex and Sora check the rate limit first, then fall through to a credit balance in the same request: "a waterfall, not a gate".
- Credits are money, so correctness wins over speed. Every event has an idempotency key, balances are debited asynchronously and serialized per account, and if the delay lets a user overshoot, the overshoot is refunded automatically.

**The common thread** **[general]**: at large scale a rate limit becomes **approximate and eventually consistent**. Decisions are made locally from a global picture a few seconds old, with fail-open and shadow mode. Strict per-request accuracy is kept only where money is involved, as at OpenAI. Stripe's per-request Redis check is still fine at the scale of one API, and it is simpler.

## Where the article is incomplete or out of date

- **No numbers.** N, burst size and thresholds are only in the gist. The "this month" counts are from 2017.
- **Bug in the gist's worker shedder.** `RESTING_SHED_AMOUNT = -28 / 120` is integer division in Ruby. It gives **-1**, not -0.233. **[measured: ran Ruby]** So a server that has been healthy for a while takes 120 s of full overload before it sheds anything, not 28 s. At 90% utilization it takes 240 s instead of 56 s. **[general: our arithmetic]**
- **The token bucket uses each app server's clock in whole seconds** (`Time.new.to_i`). Refills arrive in steps of 100 tokens. If one server's clock runs ahead, the other servers see no time passing and refill nothing until they catch up. Using the Redis server's `TIME` would avoid this. **[general]** Brandur raises the same clock issue for GCRA. **[source: Brandur]**
- **Fixed limits.** The 20-request concurrency limit and 20% reservation are hand-picked. Newer libraries adjust the concurrency limit from measured latency (Netflix concurrency-limits). **[general]**
- **No client-side guidance.** Nothing on `Retry-After` or the RateLimit header fields (still an IETF draft). RFC 7231, which the article links for 503, has been replaced by RFC 9110. **[source: RFCs]**

## Warm-up questions

1. A user's token bucket has rate 100/s and capacity 500. They have been idle for a minute, then send 1,000 requests within one second. About how many get through in that second, and what happens to the rest?
2. Every user is under the 100 req/s rate limit, but a new report endpoint takes 3 s per call and the API has 100 workers. One user calls it 50 times a second. What happens without the concurrent requests limiter, and what does a limit of 20 change?
3. The fleet usage shedder reserves 20% for critical traffic. During a sale, 100% of traffic is critical and it is more than the fleet can handle. What does each of the four limiters do, and what actually saves the API?
