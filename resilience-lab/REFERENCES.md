# References

## Main article

- [Timeouts, retries, and backoff with jitter](https://builder.aws.com/content/3EumjoZascWd1oZiEgL8ORlv3qE/timeouts-retries-and-backoff-with-jitter), Marc Brooker, AWS Builders' Library (2019)

## Same author, going deeper

- [Exponential Backoff and Jitter](https://aws.amazon.com/blogs/architecture/exponential-backoff-and-jitter/), AWS Architecture Blog (2015). Compares jitter strategies.
- [aws-arch-backoff-simulator](https://github.com/aws-samples/aws-arch-backoff-simulator). The simulator behind that post; `experiments/contention.py` is based on its model.
- [Fixing retries with token buckets and circuit breakers](https://brooker.co.za/blog/2022/02/28/retries.html) (2022)
- [What is Backoff For?](https://brooker.co.za/blog/2022/08/11/backoff.html) (2022). Explains what backoff and jitter do not fix.

## Other sources

- [Addressing Cascading Failures](https://sre.google/sre-book/addressing-cascading-failures/), Google SRE Book. Retry amplification and deadline propagation.
- [Handling Overload](https://sre.google/sre-book/handling-overload/), Google SRE Book. Retry budgets.
- [Retry behavior](https://docs.aws.amazon.com/sdkref/latest/guide/feature-retry-behavior.html), AWS SDKs and Tools Reference Guide. Production values for backoff and retry quota.
- [Designing robust and predictable APIs with idempotency](https://stripe.com/blog/idempotency), Stripe
- [Making retries safe with idempotent APIs](https://aws.amazon.com/builders-library/making-retries-safe-with-idempotent-APIs/), AWS Builders' Library
