# ADR 0025: Golden cases over HTTP, e2e, one test command, and benchmarks

- Status: Accepted
- Date: 2026-11-24
- Ticket: RF-024 (`SYSTEM_DESIGN.md` section 12, 15.3, 16.1, 16.3)

## Context

Section 16.1 asks for a test pyramid (unit, database integration, HTTP/E2E, concurrency, security) and a performance baseline with p50/p95/p99 reported separately for the engine only and end to end. Up to RF-023 there were 855 tests and `m4-e2e.sh`, but the ten golden cases of Section 12 were spread over many tests without a map. Only governance had an e2e script. There was no single command for all checks. `gofmt -l` could not be used on a Windows checkout because of CRLF (TST-02). The only benchmark (`BenchmarkResolveAndEvaluate`) was informal.

## Decision

1. **Golden cases over HTTP in one file named after the cases.** `tests/feature/golden_test.go` contains `TestGolden01` to `TestGolden10`. They use the seeded `KTA_DEMO` policy and the full path (request, dictionary, features, RAC, scorecard, matrix, precedence, storage). Case 5 (a score exactly on a matrix boundary) cannot be reached by the demo scorecard (possible scores are 420 to 685, without 500 or 650). The test therefore simulates a draft with a scorecard that maps one age to one exact score (499.99; 500.00; 649.99; 650.00). Finer cases stay in domain unit tests. This file only guards the design promises end to end.
2. **One e2e script for the whole API.** `m4-e2e.sh` is replaced by `e2e.sh`, with 130 checks in five parts (M1 to M5) following the flow of Section 16.1. It has no host dependencies except `curl`, `grep`, and `sed` (there is no `jq`). With `--project` the script creates and removes a throwaway stack (the name must be `rf-test-*` or `rf-live-*`, and `down -v` affects only that project) and runs the Postman collection, so RF-025 can call it as it is. Without `--project` it changes the data of the target stack, and this is written in the script help.
3. **`scripts/test.sh` as one command.** `gofmt` uses a copy without CR (TST-02 is resolved for the local path), then `go vet`, then `go test -race ./...` with `-timeout 25m`, then the concurrency tests are repeated (`-count`, default 3). The full output is saved in `storage/test/`.
4. **Benchmarks are split in two.** Engine-only uses `go test -bench` in the relevant packages (policy evaluation per result type, parallel, compilation, idempotency hash, metrics, limiter), without HTTP and database. End-to-end uses a small load generator without dependencies (`scripts/bench/load.js`, Node 22, `fetch`, closed loop, nearest-rank percentile) in a container on the project network, so the database is never exposed to the host. The script records the environment (machine, Docker, Go, PostgreSQL, commit), the stack configuration, and the peak CPU and memory of the containers. Rate limit is off during measurement and logs follow the release image by default, because what is measured is the application, not the limiter or dev logs. `--dev-logging` measures the cost of logs.
5. **Compose passes three variables** (`RATE_LIMIT_ENABLED`, `LOG_FILES`, `LOG_HTTP_BODIES`; the M5 validation adds `HTTP_MAX_IN_FLIGHT`, `HTTP_PROXY_HEADER`, `HTTP_TRUSTED_PROXIES`) with the same defaults as the application, so the script can set them without changing a normal `up`.
6. **Numbers are recorded, not used as a gate.** `docs/BENCHMARK.md` contains one run per configuration with a warning about variation and no SLO. No test fails because of latency.

## Rejected alternatives

| Alternative | Reason rejected |
|---|---|
| An external load tool (k6, wrk, vegeta) | It adds an image and versions to pin. All that is needed is a closed loop, a histogram, and percentiles. |
| Measure from the host through the published port | It adds Docker Desktop NAT and `curl` CPU. On the project network only the application path is measured. |
| `go test` with an in-process HTTP benchmark | It does not go through the real Fiber driver and the database connection, so it does not represent end to end. |
| A performance gate in CI | One machine, one run, no stable baseline. The result would be flaky. It will be decided after there is repeated data. |
| Use `jq` in `e2e.sh` | An extra host dependency. Text checks are enough for the status and fields being looked up. |
| Fix the per-request query cost in this ticket | This ticket measures. Optimization changes the request path and needs its own ADR (REL-08). |

## Consequences

- Text checks in `e2e.sh` can pass or fail because of meaningless changes in JSON format. The benefit is that the script runs on any machine with Bash and `curl`. The Go golden tests are the stricter check.
- `e2e.sh` keeps the rate limit on because the M5 part checks it. Running it repeatedly on the same stack within one minute can exhaust the login budget (burst 10).
- The benchmark runs on the developer machine with the load generator on the same machine. The numbers are valid only for comparing changes on that machine.
- Findings: `test.sh` found an RF-021 file that was not gofmt clean. Database round trips dominate latency (REL-08). Dev logs are expensive (REL-07).
