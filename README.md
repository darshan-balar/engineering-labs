# engineering-labs

One engineering article at a time, turned into a small experiment I can run and measure. Each folder rebuilds the idea from one article, puts it under load, and reports what happened, including where the result differs from the article.

| Lab | Question | Based on | Finding |
|---|---|---|---|
| [resilience-lab](resilience-lab) | A service comes back from an outage. Which retry strategy lets it recover? | Marc Brooker, [Timeouts, retries, and backoff with jitter](https://builder.aws.com/content/3EumjoZascWd1oZiEgL8ORlv3qE/timeouts-retries-and-backoff-with-jitter) | Backoff and jitter alone never recovered: every payment still made about 4 attempts. A retry budget recovered in 11 s. |
| [rate-limit-lab](rate-limit-lab) | Many tenants share one API. Which limiter layer keeps everyone else working? | Stripe, [Scaling your API with rate limiters](https://stripe.com/blog/rate-limiters) | Each incident was fixed by a different layer. Stripe's sample code has an integer-division bug that delays shedding from 28 s to 120 s. |
| [hot-key-lab](hot-key-lab) | Thousands of people open one channel at once. How much database load does merging identical reads remove? | Discord, [How Discord Stores Trillions of Messages](https://discord.com/blog/how-discord-stores-trillions-of-messages) | Queries fell from 2,013/s to 389/s with coalescing and 95/s with routing added. If the first caller owns the shared read, their leaving fails everyone waiting on it. |
| [conn-reuse-lab](conn-reuse-lab) | Go 1.27 says you can just close an HTTP response body. When should you still read it? | The Go Blog, [Better HTTP/1 connection reuse](https://go.dev/blog/http-connection-reuse) | On a 100 ms link, Go 1.27 still opened a new connection for every request once the unread body passed about 10 KB. Reading it cut the time per request from 309 to 109 ms. |

Each lab is its own Go module with its own README, results and sources. To run one, `cd` into its folder and follow its README.
