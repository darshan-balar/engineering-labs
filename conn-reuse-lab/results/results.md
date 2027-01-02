100 requests per case, one after another. 3 run(s) of each case.

## 1 ms round trip (measured: 2.1 ms, from 1.9 ms to 4.4 ms)

| body | client | connections, go1.26.12 | connections, go1.27.5 | time per request, go1.26.12 | time per request, go1.27.5 |
|---|---|---|---|---|---|
| 100 B | close only | 100 | 2 | 11 ms | 2.7 ms |
| 100 B | decode JSON | 1 | 1 | 2.8 ms | 2.9 ms |
| 100 B | read everything | 1 | 1 | 2.8 ms | 2.5 ms |
| 10 KB | close only | 100 | 2–3 | 12 ms | 3.0 ms |
| 10 KB | decode JSON | 1 | 1 | 3.4 ms | 3.0 ms |
| 10 KB | read everything | 1 | 1 | 3.0 ms | 2.7 ms |
| 100 KB | close only | 100 | 2–6 | 13 ms | 3.5 ms |
| 100 KB | decode JSON | 1 | 1 | 5.6 ms | 5.0 ms |
| 100 KB | read everything | 1 | 1 | 3.0 ms | 3.0 ms |
| 1 MB | close only | 100 | 100 | 12 ms | 13 ms |
| 1 MB | decode JSON | 1 | 1 | 23 ms | 13 ms |
| 1 MB | read everything | 1 | 1 | 7.2 ms | 7.4 ms |
| late newline | close only | 100 | 5–6 | 12 ms | 3.1 ms |
| late newline | decode JSON | 100 | 3–7 | 10 ms | 3.5 ms |
| late newline | read everything | 1 | 1 | 6.5 ms | 5.9 ms |

## 20 ms round trip (measured: 22 ms, from 21 ms to 23 ms)

| body | client | connections, go1.26.12 | connections, go1.27.5 | time per request, go1.26.12 | time per request, go1.27.5 |
|---|---|---|---|---|---|
| 100 B | close only | 100 | 2 | 68 ms | 23 ms |
| 100 B | decode JSON | 1 | 1 | 23 ms | 23 ms |
| 100 B | read everything | 1 | 1 | 23 ms | 23 ms |
| 10 KB | close only | 100 | 2–3 | 69 ms | 23 ms |
| 10 KB | decode JSON | 1 | 1 | 23 ms | 23 ms |
| 10 KB | read everything | 1 | 1 | 23 ms | 23 ms |
| 100 KB | close only | 100 | 100 | 69 ms | 69 ms |
| 100 KB | decode JSON | 1 | 1 | 25 ms | 24 ms |
| 100 KB | read everything | 1 | 1 | 24 ms | 24 ms |
| 1 MB | close only | 100 | 100 | 71 ms | 71 ms |
| 1 MB | decode JSON | 1 | 1 | 47 ms | 40 ms |
| 1 MB | read everything | 1 | 1 | 43 ms | 50 ms |
| late newline | close only | 100 | 2–4 | 70 ms | 24 ms |
| late newline | decode JSON | 100 | 3–4 | 70 ms | 23 ms |
| late newline | read everything | 1 | 1 | 27 ms | 27 ms |

## 100 ms round trip (measured: 102 ms, from 102 ms to 103 ms)

| body | client | connections, go1.26.12 | connections, go1.27.5 | time per request, go1.26.12 | time per request, go1.27.5 |
|---|---|---|---|---|---|
| 100 B | close only | 100 | 2 | 308 ms | 105 ms |
| 100 B | decode JSON | 1 | 1 | 104 ms | 104 ms |
| 100 B | read everything | 1 | 1 | 104 ms | 105 ms |
| 10 KB | close only | 100 | 2–3 | 309 ms | 104 ms |
| 10 KB | decode JSON | 1 | 1 | 104 ms | 105 ms |
| 10 KB | read everything | 1 | 1 | 105 ms | 104 ms |
| 100 KB | close only | 100 | 100 | 309 ms | 309 ms |
| 100 KB | decode JSON | 1 | 1 | 109 ms | 109 ms |
| 100 KB | read everything | 1 | 1 | 109 ms | 109 ms |
| 1 MB | close only | 100 | 100 | 309 ms | 309 ms |
| 1 MB | decode JSON | 1 | 1 | 141 ms | 136 ms |
| 1 MB | read everything | 1 | 1 | 113 ms | 136 ms |
| late newline | close only | 100 | 3 | 309 ms | 105 ms |
| late newline | decode JSON | 100 | 3 | 309 ms | 104 ms |
| late newline | read everything | 1 | 1 | 108 ms | 108 ms |

## Where go1.27.5 stops keeping the connection (close only, connections opened)

| body | 1 ms round trip | 20 ms round trip | 100 ms round trip |
|---|---|---|---|
| 10 KB | 2–3 | 2–3 | 2–3 |
| 12 KB | 2–3 | 2 | 100 |
| 16 KB | 2 | 2 | 100 |
| 24 KB | 2–4 | 2–3 | 100 |
| 32 KB | 2 | 2–3 | 100 |
| 48 KB | 2 | 2 | 100 |
| 64 KB | 2–4 | 2–3 | 100 |
| 80 KB | 2–4 | 2–3 | 100 |
| 100 KB | 2–6 | 100 | 100 |
| 200 KB | 2–6 | 100 | 100 |
