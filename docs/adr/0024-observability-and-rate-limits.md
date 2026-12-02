# ADR 0024: Metrics, rate limits, and response hardening

- Status: Accepted
- Date: 2026-11-24
- Ticket: RF-023 (`SYSTEM_DESIGN.md` section 15.1, 15.2, 15.3, 15.5)

## Context

Section 15 asks for rate limits and payload limits for the decision endpoint, explicit timeouts, metrics (`decision_requests_total{outcome}`, `decision_duration_seconds`, `approval_actions_total`, `policy_publish_total`), and logs without sensitive data. Up to RF-022 there was only a 64 KiB body limit, a 3 second request timeout, the hashing semaphore (ADR 0003), and four log files (ADR 0004). The backlog lists SEC-02 (no rate limit), SEC-05 and TST-05 (duplicates wait without a bound), M4-SEC-04 (no throttle for simulate, diff, review), REL-02 (cache statistics are not visible), and M4-REL-02 (state drift errors become 500).

## Decision

1. **Own metrics, no dependency.** The package `app/platform/metrics` contains counters, histograms, and gauges with labels. It uses atomic operations on the request path and writes the Prometheus text format 0.0.4 only when scraped. There is no background goroutine. Labels come only from a small fixed set (module, status code, outcome). One metric stops at 200 label combinations and the rest go into `overflow`, so a label mistake does not grow memory. No id, username, or applicant data appears in labels.
2. **One counting point per signal.** HTTP requests are counted in `ActivityLog.finish`, which every request passes, including 401, 403, 404, 408, 422, 429, 500, and panics. Decisions are counted in `DecisionController.Evaluate` with the outcome label: `APPROVE`/`REFER`/`REJECT`, `replayed`, and one value per failure. A technical failure is never counted as `REJECT`. Approval actions and publishes are counted in the controller after the transaction commits, not inside it, so a cancelled transaction is not counted. Policy cache statistics (RF-016) are read at scrape time.
3. **`GET /metrics` needs a bearer token and the new permission `metrics:read`, only for `ADMIN`.** Metrics describe the process, not the business, so the auditor does not get this permission. The endpoint is not under `/api/v1`, like `/health/*`, and it is in OpenAPI and Postman (46 operations). Consequence: a Prometheus scraper needs a token. The Postman smoke run uses the auditor, so `/metrics` answers 403 there. A feature test proves 200 for the admin.
4. **In-memory token bucket rate limit, per process.** `app/platform/ratelimit`: a fixed rate `perMinute` and a `burst`. Three limiters: `login` per client address, `decision` (`POST /decisions/evaluate`) per user, and `analysis` (simulate, validate, diff, review) per user, which share one budget because all of them compile policies. A limiter runs after `Authenticate` and before the permission check. A request without a token is rejected with 401 and does not use anyone's budget. The table is limited to 100,000 clients. When it is full and all entries are active, a new client is let through without being tracked and is counted in `riskforge_rate_limiter_table_full_total` (bounded memory matters more than rejecting a new client). **Changed in the M5 validation (ADR 0028):** new clients are now counted in one shared bucket, because a single IPv6 network can create 100,000 keys and let all password guesses through. A rejection is `429 RATE_LIMITED` with `Retry-After` in seconds, counted in `riskforge_rate_limited_total{limiter}`. The `RATE_LIMIT_*` configuration is validated at start (`app/support`), and `RATE_LIMIT_ENABLED=false` turns them all off.
5. **Defaults.** Login 30/minute burst 10 per address. Decision 1200/minute burst 100 per user. Analysis 60/minute burst 20 per user. These are starting points without a baseline. RF-024 measures and may change them.
6. **Idempotency duplicates wait at most 2 seconds.** `DecisionRepository.Claim` runs `SET LOCAL lock_timeout = 2000` before `INSERT ... ON CONFLICT`. Waiting for the transaction that holds the same key is a lock wait, so PostgreSQL cancels it with SQLSTATE 55P03 after 2 seconds, below the 3 second request timeout. The result is `ErrBusy` and `503 SERVICE_BUSY` with `Retry-After: 1`. The duplicate transaction is cancelled, nothing is stored, and the client retries with the same key and body, which then returns the stored decision. The connection is not held until the driver deadline.
7. **Security headers on every application response** (`SecurityHeaders`): `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, and CSP `default-src 'none'; frame-ancestors 'none'`. A controller may override them (Swagger UI sets its own CSP and cache). 408 and 413 are written by the driver and do not carry them.
8. **State drift errors become 409.** `ErrVersionNotPending`, `ErrVersionNotApproved`, and `ErrRequestExists` answer `409 APPROVAL_STATE_CONFLICT` and are recorded as an integrity alert in `error.log`, not as `500` (M4-REL-02).

## Rejected alternatives

| Alternative | Reason rejected |
|---|---|
| The `prometheus/client_golang` library or OpenTelemetry | It adds a large dependency for four kinds of metrics. Section 15.3 calls OpenTelemetry optional if it is simple. The text format can be read by any Prometheus. |
| A public `/metrics` without authentication | Request counts per module and status help an attacker probe limits. A token for the scraper is a small cost. |
| Rate limit in a PostgreSQL table or Redis | Redis is forbidden without an ADR (Section 0). A table adds a write to every request. In-process memory is enough for one MVP instance. |
| A global limiter per IP for all routes | Behind a proxy all clients share one address. A key per user is fairer after authentication. |
| Reject new clients when the limiter table is full | A flood of fake keys would lock out legitimate clients. |
| `statement_timeout` for the claim | It measures statement duration, not lock wait. `lock_timeout` is the right one. |
| Require `step` in approval actions (M4-REL-04) | It changes a contract that clients already use. It needs a contract version decision, so it is deferred. |

## Consequences

- With several instances, each process has its own budget and metrics. The effective limit is the budget times the number of instances, and Prometheus sums across instances. Behind a reverse proxy, `login` limits the proxy address unless the HTTP driver trusts the proxy. This must be configured at deploy time and is not tested here. **M5 validation (ADR 0028):** `HTTP_PROXY_HEADER` and `HTTP_TRUSTED_PROXIES` can now be set. Start is refused when the header is set without trusted proxies, and IPv6 addresses are counted per /64 prefix.
- The duration histogram uses fixed buckets from 5 ms to 5 s. The RF-024 baseline may change them.
- `riskforge_decision_duration_seconds` measures the use case, without body binding and serialization. End-to-end duration is in `riskforge_http_request_duration_seconds{module="decision"}`.
- Two tests use the global limiter. The other suites turn the limiter off (`tests/test_case.go`), and the limit tests turn it on themselves with a small budget, then restore the configuration.
- Not done yet: log file rotation for the release image (the files rotate in dev and test since OPS-02; the release image stays `LOG_FILES=false`), a TTL for cached policy errors (REL-01), alerts, and tracing. See `docs/M5_NOTES.md`.
