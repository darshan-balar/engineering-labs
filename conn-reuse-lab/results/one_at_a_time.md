# Key cases again, without the crowd

The 1 and 20 ms cases ran strictly one at a time. The 100 ms cases ran six at a time.

## 1 ms round trip (measured: 2.0 ms, from 1.9 ms to 2.3 ms)

| body | client | connections, go1.26.12 | connections, go1.27.5 | time per request, go1.26.12 | time per request, go1.27.5 |
|---|---|---|---|---|---|
| 100 KB | close only | 100 | 3 | 8.6 ms | 2.7 ms |
| 100 KB | decode JSON | 1 | 1 | 3.7 ms | 3.4 ms |
| 100 KB | read everything | 1 | 1 | 2.5 ms | 2.7 ms |

## 20 ms round trip (measured: 22 ms, from 21 ms to 22 ms)

| body | client | connections, go1.26.12 | connections, go1.27.5 | time per request, go1.26.12 | time per request, go1.27.5 |
|---|---|---|---|---|---|
| 100 KB | close only | 100 | 100 | 67 ms | 66 ms |
| 100 KB | decode JSON | 1 | 1 | 23 ms | 23 ms |
| 100 KB | read everything | 1 | 1 | 23 ms | 23 ms |

## 100 ms round trip (measured: 102 ms, from 102 ms to 102 ms)

| body | client | connections, go1.26.12 | connections, go1.27.5 | time per request, go1.26.12 | time per request, go1.27.5 |
|---|---|---|---|---|---|
| 100 KB | close only | 100 | 100 | 318 ms | 318 ms |
| 100 KB | decode JSON | 1 | 1 | 111 ms | 111 ms |
| 100 KB | read everything | 1 | 1 | 111 ms | 111 ms |
