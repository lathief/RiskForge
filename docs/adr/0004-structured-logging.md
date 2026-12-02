# ADR 0004: Structured logging per type and per module

- Status: Accepted
- Date: 2026-11-17
- Ticket: LOG-001

## Context

The team needs logs that machines can read and correlate. They follow the log format of the existing gateway (`app_name`, `clientapp`, `path_alias`, `requestID`, `requestFrom`, `requestUser`, `deviceID`, `requestTags`, `requestBody`, `responseBody`, `responseTime`, `httpCode`, `memoryUsage`, `requestAt`), split into four files: HTTP activity, errors, process lifecycle, and database queries. `SYSTEM_DESIGN.md` 15.1 and 15.3 require logs without credentials and PII.

## Decision

1. **Four JSON-lines files** in `storage/logs`: `activity.log`, `error.log`, `lifetime.log`, `query.log`. They are written by `app/platform/logging` (standard library only). The Goravel framework log (`goravel-*.log`) stays for framework messages.
2. **Correlation:** every entry contains `type`, `module`, and `requestID`. `module` is set by the `Module` middleware per route group (`identity`, `catalog`, `docs`; `platform` for health, 404, startup) and by `database.Manager.WithModule(...)` per repository.
3. **Redaction is mandatory, not optional.** Request/response bodies are logged after sensitive keys (`password`, `*token*` except `token_type`, `secret`, `api_key`, `authorization`, `cookie`, `credential`, `pin`, `otp`, etc.) are replaced with `[REDACTED]` at any depth. The headers `Authorization`, `Cookie`, `Set-Cookie`, `X-Api-Key` are also masked. A body that is not valid JSON or is larger than `LOG_MAX_BODY_BYTES` is logged by size only, because it cannot be masked reliably.
4. **Adjustments to the gateway template:**
   - `clientip` contains the client IP, not `${referer}`. The referer is logged in the `referer` field.
   - `httpCode` contains the actual status, not the constant `200`.
   - `responseTime` is in milliseconds (a number). `memoryUsage` is the live heap in bytes from `runtime/metrics` (no stop-the-world).
   - `requestUser` is a header from the client and is not trusted. `userID` is added from the verified token.
   - `requestHeaders` and `responseHeaders` are added as requested.
5. **query.log** records SQL (whitespace collapsed, at most 2000 characters), argument count, row count, duration, `slow` (≥ `LOG_SLOW_QUERY_MS`), and the transaction result (`COMMIT`/`ROLLBACK` with total duration). **Argument values are never logged**, because they may contain password hashes or personal data.
6. **lifetime.log:** `starting`, `signal_received`, `stopped`, `startup_failed`, `crashed`. So that `stopped` gets logged, `compose.yaml` runs the built binary with `exec`, because `go run` does not forward SIGTERM.
7. **error.log:** panics (with stack trace, without request headers/body) and errors/warnings handled by controllers or middleware.

## Alternatives

- **Goravel channels (`facades.Log()`) per file:** the line format is text with a prefix, not pure JSON, and gives no control over field names.
- **`log/slog`:** adds `time`/`level`/`msg` with fixed names. A struct with JSON tags gives the exact field order and names of the template.
- **Fiber logger middleware with a template string:** the template inserts raw bodies (`${body}`, `${resBody}`) without redaction and depends directly on Fiber, which is forbidden outside the driver.

## Consequences

- There is no file rotation yet. Because of that, the release image does not write the four structured files (`LOG_FILES=false`) and only prints structured entries to stdout (`LOG_PRINT=true`), so rotation is handled by the container runtime. The four files exist only in dev/test. The Goravel framework log (`goravel-YYYY-MM-DD.log`, daily) is still written to `storage/logs` in the release image. Log rotation/shipping to a central system is part of RF-023.
- Queries through the `Table()` query builder are not logged yet. The repositories of this project use raw SQL.
- `413` is rejected by fasthttp before middleware runs, so it is not logged in `activity.log`. `408` **is logged**: the driver timeout middleware sits outside `ActivityLog`, the handler keeps running until it finishes, and `ActivityLog` logs `408` (not the handler status) once the deadline passes. A panic after the deadline is no longer passed by the driver to `Recover`, so `ActivityLog` itself writes it to `error.log`. (Correction from the second review. The first version of this ADR wrongly stated that 408 is not logged.)
- The Fiber v3 timeout middleware runs the handler in its own goroutine, writes 408 to the request context exactly at the deadline, then abandons that context while the handler may still be running. Any access to the request/response after that collides with the driver. Because of this, `ActivityLog` copies all request data **before** the handler runs and does not touch the request/response again after the deadline. A handler that still writes a response after the deadline causes a data race inside the driver (found by `-race`). The rule: handlers must respect `ctx.Context()` (database queries already do) and must not write a response after the context is done.
- The release image uses `LOG_HTTP_BODIES=false`: key-name-based redaction does not recognize PII such as NIK or addresses, so bodies are logged only in dev/test with synthetic data.
- **Amendment (review M3):** bodies of routes under `/api/v1/decisions...` are never logged, also in dev/test with `LOG_HTTP_BODIES=true`. These routes carry the applicant's financial data, whose field names can be configured through the data dictionary, so key-name-based masking cannot recognize them. The body is replaced with `{"_omitted":"sensitive_route"}` through `logging.BodyWithheld` (deny list `withheldBodyPrefixes`). Request metadata is still logged. Any future route that accepts applicant data must be added to that list (`docs/BACKLOG.md` SEC-04).
- `pin`, `otp`, `auth`, `pass`, `pwd`, `nik`, `pan` are matched exactly (not as substrings) so that `shipping`, `author`, `passenger`, or `company` are not masked as well. Card data (`cvv`, `card_number`, ...) is matched as a substring. Logged URLs (`Referer`) have their query string, fragment, and `user:password@` removed. Redaction stays based on key names: sensitive fields with other names must be added to `redact.go`.
- **Amendment (OPS-02, DOC-004):** the four structured files now rotate by size (`LOG_MAX_FILE_MB`, `LOG_MAX_FILES`, rotated copies `*.N.log`), so "no file rotation yet" above applies only to the release image, which still keeps `LOG_FILES=false` and logs to stdout. **Amendment (REV-01):** `LOG_HTTP_BODIES` defaults to `false` in code and is refused outside local and testing; `compose.yaml` sets it to `true` for development.
