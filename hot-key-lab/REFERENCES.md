# References

## Main article

- [How Discord Stores Trillions of Messages](https://discord.com/blog/how-discord-stores-trillions-of-messages), Bo Ingram, Discord (March 2023). Hot partitions on Cassandra, the Rust "data services" layer with request coalescing and routing by channel ID, and the move to ScyllaDB.

## Background

- [How Discord Stores Billions of Messages](https://discord.com/blog/how-discord-stores-billions-of-messages), Stanislav Vishnevskiy, Discord (January 2017). The earlier post: the `(channel_id, bucket)` partition key, 10-day buckets, tombstones, and why there was no cache.

## The same idea elsewhere

- [Scaling Memcache at Facebook](https://www.usenix.org/system/files/conference/nsdi13/nsdi13-final170_update.pdf), Nishtala et al., NSDI 2013. Section 3.2.1, leases: one client per key refills the cache, the rest wait. Peak database queries on herd-prone keys fell from 17K/s to 1.3K/s.
- [singleflight](https://pkg.go.dev/golang.org/x/sync/singleflight), Go package. Request coalescing in a few lines: "only one execution is in-flight for a given key at a time."

## Where it can go wrong

- [Caches, Modes, and Unstable Systems](https://brooker.co.za/blog/2021/08/27/caches.html), Marc Brooker (August 2021). A layer that absorbs load can hide a bad mode that load tests never reach.
