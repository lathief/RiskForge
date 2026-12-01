# ADR 0003: Limiting concurrent password hashing with a semaphore

- Status: Accepted
- Date: 2026-11-17
- Ticket: M1 hardening (M1 review, finding #5)

## Context

`POST /api/v1/auth/login` is public, and every attempt runs one bcrypt comparison at cost 12, including for users that do not exist (response time equalization, ADR 0002). bcrypt uses a full CPU and cannot be cancelled. When a request passes the 3-second timeout, the client receives 408 but the hashing goroutine keeps running. A few dozen parallel logins are enough to use up all cores, which slows down other endpoints too. A per-client/IP rate limit is only planned in RF-023.

## Decision

The `infrastructure.PasswordHasher` adapter uses a counting semaphore (buffered channel) for `Check`:

- Capacity `HASH_MAX_CONCURRENT` (default 0 = number of CPUs, maximum 64).
- A request that does not get a slot waits at most `HASH_QUEUE_TIMEOUT_MS` (default 1000 ms, maximum 2500 so it stays below the request timeout) or until the request deadline expires.
- If no slot is available, `Check` returns `application.ErrBusy`. The controller answers `503 SERVICE_BUSY` with `Retry-After: 1`.
- Overload is **never** reported as `401 INVALID_CREDENTIALS`, so clients do not think the password is wrong and so an attack does not look like ordinary failed logins.
- One hasher instance is created in the composition root (`routes/api.go`), so the limit applies to the whole process.

## Alternatives

- **Per-IP rate limit now:** needs state storage and a decision about proxy headers. It is still planned in RF-023 and complements this semaphore, it does not replace it.
- **Lowering the bcrypt cost:** reduces the cost of an offline attack if hashes leak.
- **Queue without a time limit:** requests pile up until they time out and keep burning CPU afterwards.

## Consequences

- Maximum login throughput is roughly `number of slots / duration of one bcrypt`. At peak load, some logins get 503 and must retry.
- The semaphore is per process. If there are several replicas later, the effective limit is multiplied by the number of replicas.
- Tested in `app/modules/identity/infrastructure/password_hasher_test.go` (concurrency limit, fail-fast, context cancellation) and `tests/feature/hardening_test.go` (503 mapping).
