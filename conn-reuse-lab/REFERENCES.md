# References

## Main article

- [Better HTTP/1 connection reuse](https://go.dev/blog/http-connection-reuse), Nicholas Husin and Damien Neil, The Go Blog (October 2026). Why an unread body costs a connection, the workarounds people wrote, and the fix in Go 1.27.

## Go's source

- [`net/http/transport.go` at go1.27.5](https://github.com/golang/go/blob/go1.27.5/src/net/http/transport.go). `maybeDrainBody`, `maxPostCloseReadTime` (50 ms) and `maxPostCloseReadBytes` (256 KB).
- [Go 1.27 release notes](https://go.dev/doc/go1.27). The change is described under `net/http`.

## Background

- [RFC 6928, Increasing TCP's Initial Window](https://www.rfc-editor.org/rfc/rfc6928). Why a new connection sends about 10 packets before it waits.
