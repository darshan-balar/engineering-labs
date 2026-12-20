# References

All links checked on 2026-12-18.

## Main article

- [Scaling your API with rate limiters](https://stripe.com/blog/rate-limiters), Paul Tarjan, Stripe (30 March 2017)
- [Companion gist](https://gist.github.com/ptarjan/e38f45f2dfe601419ca3af937fff574d). Ruby and Redis Lua code for all four limiters, with the parameter values the article leaves out.

## Choosing a rate-limit algorithm

- [How we built rate limiting capable of scaling to millions of domains](https://blog.cloudflare.com/counting-things-a-lot-of-different-things/), Cloudflare (2017). Sliding window counter, with measured accuracy on 400 million requests.
- [Rate Limiting, Cells, and GCRA](https://brandur.org/rate-limiting), Brandur Leach (2015). Why time-bucketed limiters fail, and GCRA, a token bucket stored as one timestamp.
- [throttled](https://github.com/throttled/throttled). Go library that implements GCRA.
- [golang.org/x/time/rate](https://pkg.go.dev/golang.org/x/time/rate). Go's standard token bucket.

## Overload and load shedding

- [Handling Overload](https://sre.google/sre-book/handling-overload/), Google SRE Book, chapter 21. Capacity in CPU rather than QPS, per-customer quotas, criticality levels, client-side adaptive throttling.
- [Using load shedding to avoid overload](https://builder.aws.com/content/3Eun1EEyX6p2e3VYNyRLSJzLuMV/using-load-shedding-to-avoid-overload), David Yanacek, AWS Builders' Library (2019). Goodput, why rejections must be cheap, and how to test overload.
- [concurrency-limits](https://github.com/Netflix/concurrency-limits), Netflix. Concurrency limits that adjust from measured latency instead of a fixed number.

## Newer approaches (2025-2026)

- [Uber's Rate Limiting System](https://www.uber.com/us/en/blog/ubers-rate-limiting-system/), Uber (12 Feb 2026). Global limiter in the service mesh: local probabilistic drops directed by aggregated load, no Redis.
- [High Performance Ratelimiting at Databricks](https://www.databricks.com/blog/high-performance-ratelimiting-databricks), Databricks (11 Sep 2025). Removed Redis: in-memory sharded counters, clients report in batches every 100 ms and admit optimistically.
- [Beyond rate limits: scaling access to Codex and Sora](https://openai.com/index/beyond-rate-limits/), OpenAI (13 Feb 2026). Rate limits plus credit balances as one access decision.
- Netflix, "Enhancing Netflix Reliability with Service-Level Prioritized Load Shedding" (2024). Not read: the Netflix blog returned 403.

## HTTP

- [RFC 6585, section 4: 429 Too Many Requests](https://www.rfc-editor.org/rfc/rfc6585#section-4)
- [RFC 9110: 503 Service Unavailable](https://www.rfc-editor.org/rfc/rfc9110#name-503-service-unavailable) and [Retry-After](https://www.rfc-editor.org/rfc/rfc9110#name-retry-after). RFC 9110 replaced RFC 7231, which the article links.
- [RateLimit header fields for HTTP](https://datatracker.ietf.org/doc/draft-ietf-httpapi-ratelimit-headers/), IETF draft (version 12, still a draft)
