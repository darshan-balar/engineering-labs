# Lesson: unread bodies and connection reuse

Source: The Go Blog, "Better HTTP/1 connection reuse" (2026), plus the other sources in [REFERENCES.md](../REFERENCES.md). Marked **[source]** when it comes from a source, **[ours]** when it is our own reasoning or a result from this lab.

## 1. The problem

- **[source]** Over HTTP/1, responses follow each other on one connection. Go can only find the start of the next one after reading the current one to the end.
- **[source]** Up to Go 1.26, closing an unread body drops the connection, and the next request pays for a new one: one round trip for TCP, then one (TLS 1.3) or two (TLS 1.2) for TLS.
- **[source]** HTTP/2 splits responses into labeled frames, so an unread one doesn't block the others.

Picture: a conveyor belt with one parcel behind another. You can't reach the next parcel until this one is off the belt. HTTP/2 puts a label on every piece, so they can be mixed.

## 2. The fix in Go 1.27

- **[source]** After `Close`, Go reads the leftovers in the background for up to 50 ms or 256 KB. If it reaches the end, the connection is kept.
- **[source]** From the code: if the response says it's longer than 256 KB, Go doesn't try.
- **[ours]** `Close` returns before the reading finishes, so the next request can start opening a second connection. That is probably why we saw 2 to 7 connections instead of 1.

## 3. Where it stops working

- **[source]** A new TCP connection sends about 10 packets, then waits for the other side to confirm.
- **[ours]** So 50 ms is really a number of round trips. At 100 ms it's none, and only the first batch counts: the cutoff was between 10 and 12 KB. At 20 ms it's two, and the cutoff was between 80 and 100 KB.
- **[ours]** A dropped connection never speeds up. Every request starts again from 10 packets, so the problem doesn't fix itself.

## 4. The cost of reading it yourself

- **[ours]** 100 KB at 100 ms: the first request took 617 ms instead of 309, later ones about 102 instead of 308. The extra 308 ms is earned back after two more requests.
- **[source]** Draining without a limit is risky: a large or slow body can cost more than a new connection. The article's own version stops at 256 KB or 50 ms.

## Prediction (user)

100 KB body, 100 ms round trip, close only, Go 1.27: 100 connections for 100 requests. ✔
