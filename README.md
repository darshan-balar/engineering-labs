# engineering-labs

One engineering article at a time, turned into a small experiment I can run and measure. Each folder rebuilds the idea from one article, puts it under load, and reports what happened, including where the result differs from the article.

| Lab | Question | Based on | Finding |
|---|---|---|---|
| [resilience-lab](resilience-lab) | A service comes back from an outage. Which retry strategy lets it recover? | Marc Brooker, [Timeouts, retries, and backoff with jitter](https://builder.aws.com/content/3EumjoZascWd1oZiEgL8ORlv3qE/timeouts-retries-and-backoff-with-jitter) | Backoff and jitter alone never recovered: every payment still made about 4 attempts. A retry budget recovered in 11 s. |
| [rate-limit-lab](rate-limit-lab) | Many tenants share one API. Which limiter layer keeps everyone else working? | Stripe, [Scaling your API with rate limiters](https://stripe.com/blog/rate-limiters) | Each incident was fixed by a different layer. Stripe's sample code has an integer-division bug that delays shedding from 28 s to 120 s. |

Each lab is its own Go module with its own README, results and sources. To run one, `cd` into its folder and follow its README.
