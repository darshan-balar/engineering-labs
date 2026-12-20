
### noisy: one tenant's script loops: 400 reads/s

Other tenants' requests sent during the incident (10s to 30s):

| setup | writes OK | reads OK | reports OK | write p99 | offender served/s | others rejected with a worker free |
|---|---|---|---|---|---|---|
| none | 2.4% | 3.1% | 45.8% | 957 ms | 13 of 401 | 0 |
| global cap | 33.9% | 30.8% | 37.5% | 632 ms | 125 of 401 | 1088 |
| tenant rate | 100.0% | 100.0% | 100.0% | 188 ms | 22 of 401 | 0 |
| + concurrency | 99.7% | 99.5% | 100.0% | 150 ms | 20 of 401 | 7 |
| + reserve | 99.7% | 88.6% | 91.7% | 72 ms | 19 of 401 | 96 |
| + stripe shedder | 99.7% | 89.0% | 91.7% | 72 ms | 19 of 401 | 93 |
| + deadline shedder | 99.7% | 88.8% | 91.7% | 72 ms | 19 of 401 | 95 |

### expensive: one tenant asks for 8 reports/s, under its rate limit

Other tenants' requests sent during the incident (10s to 30s):

| setup | writes OK | reads OK | reports OK | write p99 | offender served/s | others rejected with a worker free |
|---|---|---|---|---|---|---|
| none | 9.3% | 10.6% | 83.3% | 955 ms | 7 of 9 | 0 |
| global cap | 9.3% | 10.6% | 79.2% | 955 ms | 6 of 9 | 0 |
| tenant rate | 9.3% | 10.6% | 79.2% | 955 ms | 7 of 9 | 0 |
| + concurrency | 98.7% | 97.2% | 95.8% | 305 ms | 3 of 9 | 5 |
| + reserve | 99.8% | 76.0% | 70.8% | 89 ms | 3 of 9 | 162 |
| + stripe shedder | 99.8% | 76.1% | 70.8% | 89 ms | 3 of 9 | 163 |
| + deadline shedder | 99.8% | 75.1% | 75.0% | 89 ms | 3 of 9 | 169 |

### month-end: every tenant runs reports at once: 10 reports/s in total, each tenant within its limits

Other tenants' requests sent during the incident (10s to 30s):

| setup | writes OK | reads OK | reports OK | write p99 | others rejected with a worker free |
|---|---|---|---|---|---|
| none | 6.9% | 8.2% | 70.1% | 873 ms | 0 |
| global cap | 6.9% | 8.2% | 70.1% | 873 ms | 0 |
| tenant rate | 6.9% | 8.2% | 69.2% | 873 ms | 0 |
| + concurrency | 61.7% | 58.3% | 64.7% | 898 ms | 5 |
| + reserve | 99.3% | 47.3% | 45.2% | 111 ms | 340 |
| + stripe shedder | 99.1% | 49.4% | 44.3% | 111 ms | 338 |
| + deadline shedder | 99.4% | 45.6% | 45.7% | 111 ms | 352 |

### slow-db: a dependency slows down: every request takes 3x as long, for 180 s

Other tenants' requests sent during the incident (10s to 3m10s):

| setup | writes OK | reads OK | reports OK | write p99 | writes OK, first 30 s | writes OK, last 30 s | writes got 429 | reports OK after the incident | others rejected with a worker free |
|---|---|---|---|---|---|---|---|---|---|
| none | 0.7% | 0.8% | 6.0% | 973 ms | 4.3% | 0.0% | 0.0% | 97.8% | 0 |
| global cap | 0.7% | 0.8% | 5.4% | 974 ms | 4.3% | 0.0% | 0.0% | 100.0% | 0 |
| tenant rate | 0.7% | 0.8% | 5.4% | 973 ms | 4.3% | 0.0% | 0.0% | 100.0% | 0 |
| + concurrency | 54.4% | 53.7% | 53.9% | 976 ms | 51.3% | 57.5% | 42.3% | 97.8% | 10 |
| + reserve | 90.6% | 32.8% | 32.3% | 609 ms | 89.7% | 89.8% | 9.4% | 91.1% | 81 |
| + stripe shedder | 93.7% | 30.7% | 14.4% | 598 ms | 89.5% | 98.4% | 6.3% | 0.0% | 2269 |
| + deadline shedder | 94.5% | 39.9% | 1.2% | 427 ms | 95.3% | 93.3% | 5.5% | 88.9% | 85 |
