# ADR 0028: Load shedding, trusted proxy, and the limiter when the table is full

- Status: Accepted
- Date: 2026-11-25
- Ticket: Milestone 5 validation (`SYSTEM_DESIGN.md` section 15.5, 17.5). It changes part of ADR 0024.

## Context

The M5 validation ran a semantic and security review of the whole M5 diff, plus a stress test and a security test. Three things were found:

1. **Unbounded queue.** In the stress test on the Compose stack, starting with 128 concurrent clients, **every** evaluate request was answered `408`. The process accepted all requests, and throughput stayed at about 25 new decisions per second, so the wait time in the queue passed the 3 second request timeout. The server still worked on requests whose clients had given up (817 decisions stored, 773 seen as successful by clients). Duplicates of an `Idempotency-Key` also timed out in the queue before they reached the 2 second `lock_timeout` (98 of 100 got `408`).
2. **The limiter fails open when the table is full (review F-02).** At 100,000 keys, a new client is let through without being tracked (ADR 0024 decision 4). The login key is the IP address, and one IPv6 /64 network holds 2^64 addresses, so one attacker can fill the table and then guess passwords without a limit.
3. **The proxy cannot be configured (review F-01).** The Fiber driver reads `proxy_header`, `trusted_proxies`, and `enable_trusted_proxy_check`, but `config/http.go` does not provide them. Behind a proxy all clients share one login budget. If the header is enabled without a list of proxies, `X-Forwarded-For` is controlled by the client.

## Decision

1. **Per-process load shedding.** The global middleware `InFlightLimit` (after `ActivityLog`, so rejected requests are still logged) limits the requests handled at the same time with `HTTP_MAX_IN_FLIGHT` (default 64, range 0 to 10000, 0 turns it off). Above the limit, a request is answered immediately with `503 SERVICE_BUSY` and `Retry-After: 1`, and counted in `riskforge_requests_shed_total`. `riskforge_http_in_flight` shows the current number. `/health/*` is never rejected (normalized to lower case and without a trailing slash), so an orchestrator judges the process by its report and does not restart it because it is busy. The slot is released when the handler really finishes, including after the driver answered `408`, so the limit counts real work.
2. **The same `SERVICE_BUSY` code.** The client only needs to know "try again shortly". The cause (login hashing, duplicate key, gate) is told apart by metrics and logs, not by the error code. The contract gets no new code.
3. **A shared bucket when the table is full.** A new key that finds the table full is counted in one shared bucket (the same burst and rate as the limiter). Memory stays bounded. A flood of new keys is held back together. A new legitimate client is not locked out forever because that bucket refills. `Limiter.Take` reports the key that is not tracked, so `riskforge_rate_limiter_table_full_total` is counted per request and does not overcount under concurrency (review F-03).
4. **IPv6 per /64.** The login key for an IPv6 address is the /64 prefix. An IPv4-mapped address is counted as IPv4. The zone is dropped.
5. **Trusted proxy through env.** `HTTP_PROXY_HEADER` (the header name) and `HTTP_TRUSTED_PROXIES` (addresses or CIDRs, comma separated) are passed to the driver. `enable_trusted_proxy_check` is on when a proxy is set. Start is refused when the header is set without proxies, when proxies are set without a header, when the header name is not a header name (spaces, CR LF), or when a proxy is not an address/CIDR. Both default to empty: the TCP peer is the client.

## Rejected alternatives

| Alternative | Reason rejected |
|---|---|
| A bounded queue with a wait time | Waiting on the server still uses up the client's 3 second budget. Rejecting fast is more honest, and the client can retry. |
| A limit per route or weighted | There is no load data per route yet. One number is enough for one process and is easy to explain. Noted in the BACKLOG (ARC-08). |
| A new error code (`OVERLOADED`) | It adds to the contract without changing what the client does. |
| Reject new clients when the limiter table is full | A flood of fake keys would lock out legitimate clients (unchanged from ADR 0024). |
| Trust `X-Forwarded-For` by default | Every client could choose its own address and escape the login limit. |

## Consequences

- Under overload some requests are rejected with `503`, but the ones that are accepted still finish within the time limit. Test on the host: 128 to 512 clients, p99 under 1.5 seconds and no `408` (`docs/STRESS.md`).
- The limit applies per process. With several instances the effective limit is the limit times the number of instances, the same as the rate limit.
- The number 64 is a starting point from a ramp on Compose, not a production calibration. Operators need to measure their own deployment.
- Behind a proxy, a wrong `HTTP_TRUSTED_PROXIES` (for example a CIDR that is too wide) still allows address spoofing. Start only refuses a clearly wrong configuration.
- One feature test (`in_flight_test.go`) and unit tests for the gate, the client address, and the configuration validation prove this behavior.
