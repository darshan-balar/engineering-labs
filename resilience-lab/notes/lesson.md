# Timeouts, retries, backoff and jitter

Our own notes. Sources are in [REFERENCES.md](../REFERENCES.md). Labels: **[source]** comes from a cited source, **[measured]** comes from our own run, **[general]** is general engineering knowledge or our own arithmetic.

## The problem

A remote call can fail, or it can be slow. Slow is often worse, because the caller keeps a thread, connection and memory busy while it waits.

At 100 requests per second, the average number in flight is rate x time (Little's law) **[general]**:

| Each call takes | Calls in flight |
|---|---|
| 100 ms | 10 |
| 30 s (dependency hung, 30 s timeout) | 3,000 |

With a pool of 200 threads, the second row takes the caller down too.

## 1. Timeout: stop waiting

- Set one on every remote call, for both connecting and the request itself. **[source: Builders' Library]**
- Choosing a value: decide how many false timeouts are acceptable, then use that latency percentile. Accepting 0.1% means using p99.9. **[source]**
- Add padding when p99.9 is close to p50, otherwise a small slowdown times out almost everything. Allow for network latency when clients are on the internet. **[source]**
- Check what the timer covers. DNS, TLS and connection setup may be inside or outside it. **[source]**
- A timeout does not mean the work did not happen. The server may have finished and only the reply was lost.

**New problem:** some of those failures would have succeeded on a second try.

## 2. Retry: try again

- Works well for rare, transient failures.
- Retries are "selfish": the client spends more of the server's time to improve its own odds. **[source]**
- Only retry when the operation is idempotent, meaning that repeating it has no extra effect. For payments and creates, send a unique idempotency key.
- Retry timeouts, 5xx and throttling. Do not retry bad requests or permission errors.
- Retry at one layer. Attempts multiply across layers:
  - 3 attempts at each of 5 layers: 3^5 = 243 calls to the database. **[source]**
  - The article calls these "three retries", but 243 is the result for 3 total attempts. With 3 retries after the first try it would be 4^5 = 1,024. **[general]** Google's SRE book counts this way: 3 retries (4 attempts) over 3 layers = 64. **[source]**

**New problem:** if the failure was caused by overload, retrying immediately adds load.

## 3. Backoff: wait longer each time

    delay = min(cap, base * 2^attempt)

The cap stops delays growing without limit. Also limit the number of attempts.

**New problem:** clients that failed together wait the same time and return together.

## 4. Jitter: spread the retries out

    full jitter:          random(0, min(cap, base * 2^attempt))
    equal jitter:         half fixed, half random
    decorrelated jitter:  min(cap, random(base, previous_delay * 3))

100 clients racing to update one row, average of 100 runs of `experiments/contention.py` **[measured]**:

| Strategy | Writes attempted | Time to finish |
|---|---|---|
| No backoff | 2,427 | 2.0 s |
| Exponential backoff | 1,866 | 64.0 s |
| Backoff + equal jitter | 811 | 6.5 s |
| Backoff + full jitter | 795 | 4.9 s |
| Backoff + decorrelated jitter | 1,000 | 4.5 s |

- Adding full jitter to backoff cut attempts by 57% and time by 92%.
- No backoff finishes first but makes about three times as many calls as full jitter. The model gives the server unlimited capacity, so that extra load costs nothing here. In a real system it would.
- This models contention for one row, not an overloaded server.

Jitter also helps scheduled jobs. There, use a fixed offset per host (for example, a hash of the hostname) so that problems repeat in a recognisable pattern. **[source]**

**New problem:** jitter changes when retries arrive, not how many there are.

## 5. Retry budget: limit the total

This is the part that is easy to miss. Brooker wrote later that he felt "a little guilty" about promoting jitter without explaining its limits. **[source: What is Backoff For?]**

- Short spike: backoff and jitter help a lot.
- Long overload with many independent clients: they barely reduce load. New users keep arriving and do not know that others backed off.
- Long overload with a few clients that work one request at a time: backoff does help, because waiting delays their next request too.

The fix is a token bucket. Example: each success adds 0.1 token and each retry costs 1. During a full outage, 3 retries means 4x traffic. With the bucket, retries are limited to roughly 10% of successful traffic once the saved tokens run out.

In production:

- **Google SRE:** up to 3 attempts per request, and retries kept below 10% of a client's requests. Worst-case growth falls from about 3x to 1.1x. **[source]**
- **AWS SDKs (2026 behaviour, currently opt-in):** 3 attempts, full jitter, base 50 ms for transient errors or 1,000 ms for throttling, cap 20 s. The bucket holds 500 tokens and a transient retry costs 14. **[source]** So during a total outage, about 35 retries empty a full bucket. **[general]**

Why not a circuit breaker? It stops calls completely above an error threshold. The article warns that this on/off behaviour is hard to test and can slow recovery. A token bucket only limits retries, so first attempts still go through. **[source]**

## 6. When retries run out: unknown is not failed

A follow-up problem: if the budget is empty and a new payment times out, we will not retry. We might report a failure although the payment went through. **[general]**

This happens with any retry limit, not only a budget. A timeout means the result is unknown.

1. Save the payment as `PENDING`, with its transaction ID, before calling the payment service.
2. On a timeout with no retries left, keep it `PENDING`. Tell the user it is being confirmed, and do not start a second payment with a new ID.
3. A background worker finds the result later, at a slow limited rate: look it up by transaction ID, or resend with the same ID. A webhook can also deliver it.
4. Mark it `PAID` or `FAILED` only on a definite answer. "Not found" is not definite at first, because the original request may still be in progress.
5. Reconcile against the provider's records regularly. If the money was taken but the order was cancelled, refund it.

## Summary

| Tool | Protects against | Does not fix |
|---|---|---|
| Timeout | Waiting forever and running out of resources | The failure itself |
| Retry | Brief, random failures | Overload (makes it worse) |
| Backoff | Immediate hammering | Clients returning in sync |
| Jitter | Clients returning in sync | Total number of retries |
| Retry budget | Retry amplification | Too many first attempts (needs load shedding or capacity) |
| Idempotency | Duplicate side effects | Load |
