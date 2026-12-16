# Changelog

All notable changes to **RiskForge** are documented in this file.

## [Unreleased] — 2026-12-16 — Phase 4: Audit Remediation, Hardening & Operational CLIs

### Phase 4A — Security & Concurrency Hardening (`H1`–`H3`, `M1`–`M3`, `P9`–`P10`)
- **Atomic login lockout (`H1`, `app/modules/identity/`)**: replaced read-modify-write lockout increments with a single atomic `UPDATE ... RETURNING` statement and wired `WithErrorLogger` so lockout persistence errors are logged instead of discarded.
- **Backtest data-oracle & audit hardening (`H2`, `app/modules/simulation/`)**: rejected mismatched `product_code != target.ProductCode`, enforced a k-anonymity floor (`MinBacktestSampleSize = 20`) on both `sample_limit` and `evaluated_count`, and recorded append-only `POLICY_BACKTEST_EXECUTED` audit events.
- **Fail-closed optional JSON binding (`H3`, `app/http/controllers/`)**: added stream-reading `bindOptionalObject` returning `422 INPUT_VALIDATION_ERROR` on malformed JSON, non-objects, or unknown keys across `RotateKey`, `Logout`, `Backtest`, and `Clone`.
- **API client lifecycle sync & last-admin serialization (`M1`, `M2`)**: joined `identity.users` in `AuthenticateKey` (`u.active = TRUE`), blocked `UserService` mutations on API client service users (`409 USER_MANAGED_BY_API_CLIENT`), rejected `X-API-Key` callers on `POST /auth/logout`, and acquired `pg_advisory_xact_lock(hashtext('identity.admins'))` before `CountActiveAdmins`.
- **Production config guardrails & `tokens_valid_after` (`M3`)**: registered `jwt.refresh_ttl` and `auth.lockout.*` bounds, refused `RATE_LIMIT_ENABLED=false`, `APP_DEBUG=true`, and `AUTH_LOCKOUT_THRESHOLD=0` outside `local`/`testing`, and enforced `tokens_valid_after` during JWT verification.
- **Rate-limiter leak fix & maker-checker lifecycle (`P9`, `P10`)**: keyed `customLimits` strictly by `clientID` with in-place `Configure()`, skipped duplicate decision middleware charging for scoped API clients, added `created_by` maker-checker enforcement (`database/migrations/20261216000001_harden_approval_lifecycle.go`), and automatically marked superseded pending requests as `SUPERSEDED` on publish.

### Phase 4B & 4C — Contract Truth, Fuzzing, E2E/Demo & Benchmarks (`H5`, `M8`, `M11`, `P1`–`P3`, `P5`–`P6`)
- Bumped `api/openapi/openapi.yaml` to `1.0.0`, aligned `docs/API_EXAMPLES.md` payloads/status codes/shell variables, regenerated `api/postman/RiskForge.postman_collection.json` (62 requests) + environment variables, and exposed Phase 3 env vars in `compose.yaml`.
- Added native Go fuzz targets `FuzzAnalyze`, `FuzzCompileRules`, and `FuzzParseSnapshot` (`app/modules/ruleengine/fuzz_test.go`), extended `scripts/e2e.sh` (section `P3`) and `scripts/demo.sh` (steps 13–15), and refreshed `docs/BENCHMARK.md`, `docs/COVERAGE.md`, `docs/VERIFICATION.md`, and `docs/TESTING.md`.

### Phase 4D — DevOps, CI Supply Chain & Architecture Cleanup (`M4`–`M7`, `M12`, `P7`–`P8`)
- Pinned all GitHub Actions across `ci.yml`, `release.yml`, and `pages.yml` by commit SHA, gated `release.yml` on a green `ci.yml` run for `github.sha`, and added a Trivy scan of the pushed image digest prior to Cosign signing (`M5`).
- Added a bounded 4-slot backtest concurrency semaphore (`503 SERVICE_BUSY`) and dedicated `RATE_LIMIT_BACKTEST_*` limiter (`M4`).
- Pruned unused Goravel scaffold facades/configs and the unused gRPC route hook, added W3C `traceparent` (`trace_id`/`span_id`) log propagation (`M6`), removed redundant Fiber proxy header parsing (`M12`), dropped dead `public/` copy from `Dockerfile` (`P7`), modularized `routes/modules.go` (`P8`), and documented cross-schema read joins in `docs/adr/0033-cross-schema-read-join-boundary.md` (`M7`).

### Phase 4E — Least-Privilege DB Roles & Operational CLIs (`H4`, `M9`, `M10`, `P4`)
- Separated `riskforge_migrator` (table owner) and least-privilege `riskforge_app` (`SELECT`/`INSERT` only on `audit.*` and `decision.*`, no DDL) via `database/init/01_roles.sh`, migration `20261216000002_grant_least_privilege_app_role`, and a `migrator` Compose profile (`H4`).
- Added idempotent `./artisan riskforge:bootstrap-admin` (`app/console/commands/bootstrap_admin.go`, `M10`) and `./artisan riskforge:archive --before=YYYY-MM-DD [--dry-run]` (`app/console/commands/archive.go`, `M9`, amended ADR 0016).

## [v1.0.0] — 2026-12-12 (PR #27) — Phase 3: High-Impact Differentiator Features & Release

### Release & CI Stabilization
- **Vulnerability scanner (`scripts/vuln-check.sh`, `docs/CI.md`)**: pinned `govulncheck` to `v1.11.0` for Go 1.26 compiler export data compatibility.
- **Release provenance workflow (`.github/workflows/release.yml`)**: pinned `sigstore/cosign-installer` to `v4.1.4` (commit SHA) and normalized repository name to lowercase for OCI/SBOM/Cosign references.
- **Postman smoke suite (`scripts/smoke-postman.sh`, `scripts/postman/smoke-check.js`)**: deferred `POST /api/v1/auth/logout` to the end of the smoke run and added expectations for `/auth/refresh` (`401`), `/auth/logout` (`204`), and `user:manage`-gated `GET` endpoints (`403`) across all 62 operations.

### User, Role & Approval-Scope Management, Session Revocation & Audit Expansion (Item 9 — `FEAT-01`, `SEC-18`, `SEC-17`)
- **Identity lifecycle & session schema (`database/migrations/20261212000001_add_identity_lifecycle_and_sessions.go`)**: added `token_version`, `tokens_valid_after`, `failed_login_attempts`, and `locked_until` on `identity.users`, plus `identity.revoked_tokens` and `identity.refresh_tokens`.
- **Session revocation & refresh rotation (`app/http/auth/token.go`, `app/modules/identity/application/auth_service.go`, `app/http/controllers/auth_controller.go`)**: added unique `jti` + `ver` JWT claims checked in a single SQL query (`FindForToken`), `POST /api/v1/auth/logout` (single-session or `all_sessions: true`), and `POST /api/v1/auth/refresh` with opaque SHA-256 refresh token rotation and replay reuse detection.
- **Anti-enumeration per-account lockout (`config/auth.go`, `app/modules/identity/application/auth_service.go`)**: added configurable exponential backoff lockout (`AUTH_LOCKOUT_THRESHOLD`, `AUTH_LOCKOUT_BASE_SECONDS`, `AUTH_LOCKOUT_MAX_SECONDS`) returning constant-time `401 INVALID_CREDENTIALS` while auditing `AUTH_ACCOUNT_LOCKED`.
- **ADMIN User API with SoD (`app/modules/identity/domain/sod.go`, `app/modules/identity/application/user_service.go`, `app/http/controllers/user_controller.go`)**: added `GET/POST /api/v1/users`, `GET/PATCH /api/v1/users/{user_id}`, `PUT /api/v1/users/{user_id}/roles`, and `PUT /api/v1/users/{user_id}/approval-scopes` enforcing Maker-Checker/Governance SoD, self-modification, and last-active-ADMIN guards.
- **Expanded audit events (`audit.events`)**: wired append-only audit recording for authentication events, `403 ACCESS_DENIED` denials (`app/http/middleware/require_permission.go`), user administration, catalog product mutations, dictionary updates, and policy draft edits.

### Scoped API Clients & Per-Product Isolation (Item 10 — `SEC-03`)
- **API client schema & service (`database/migrations/20261212000002_create_api_clients_tables.go`, `app/modules/identity/domain/api_client.go`, `app/modules/identity/application/api_client_service.go`, `app/http/controllers/api_client_controller.go`)**: added `identity.api_clients` and `identity.api_client_products` with O(1) prefix lookup, SHA-256 constant-time verification, dual active key zero-downtime rotation (`POST /api/v1/api-clients/{client_id}/rotate-key`), revocation, and product whitelist management.
- **Per-product isolation & client decision history (`app/http/middleware/authenticate.go`, `app/http/controllers/decision_controller.go`, `app/modules/decision/infrastructure/decision_repository.go`)**: added `X-API-Key` authentication, per-product authorization and rate limiting on `POST /api/v1/decisions/evaluate`, and caller-scoped `GET /api/v1/decisions` listing.

### Adverse Action Reason Codes & Historical Backtesting Simulator (Item 11 — `FEAT-02`)
- **Deterministic adverse action reason codes (`app/modules/policy/domain/evaluate.go`, `testcase.go`)**: extended scorecard/matrix `REJECT` and `REFER` evaluations to rank contributing characteristics with positive point shortfall (`max_bin_points - awarded_points`, tie-broken by lowest awarded points then evaluation order, capped at top 4) as `SCORE_FACTOR_<CHARACTERISTIC_CODE>` reason codes.
- **Historical portfolio backtesting (`app/modules/simulation/application/backtest.go`, `app/modules/simulation/infrastructure/sample_source.go`, `policy_source.go`, `app/http/controllers/simulation_controller.go`)**: added `POST /api/v1/policy-versions/{version_id}/backtest` replaying up to 2,000 historical `decision.runs` read-only through a bounded worker pool and frozen-version LRU cache, returning approval-rate delta and a 3×3 transition confusion matrix (`APPROVE`, `REFER`, `REJECT`).
- Documented all Phase 3 decisions in `docs/adr/0032-phase-3-differentiator-features.md` and synchronized `api/openapi/openapi.yaml` (62 operations), Postman collection, `docs/COVERAGE.md`, `docs/ARCHITECTURE.md`, `README.md`, `README.id.md`, and `.env.example`.

## [Phase 2] — 2026-12-12 (PR #26) — Production Hardening & Performance Tuning

### Performance & Database Tuning (Item 5)
- **Decoupled `Evaluate` hot path (`app/modules/decision/application/evaluation_service.go`, `app/modules/decision/infrastructure/decision_repository.go`)**: added lock-free fast-path `FindByKey` replay lookup (skipping transactions and policy resolution on replays), moved `ResolveActive` (and cold-cache compilation) outside `WithinTransaction`, and combined `decision.runs` + `decision.rule_traces` inserts into a single writable CTE.
- **Single-query active reference (`app/modules/policy/application/active_policy.go`, `app/modules/policy/infrastructure/policy_repository.go`)**: collapsed product lookup and active policy binding resolution into one `LEFT JOIN` query.
- **N+1 & JSONB over-fetch elimination**: rewrote `PolicyRepository.ListPackages` with `LEFT JOIN LATERAL` (omitting `v.snapshot::text` in both `ListPackages` and `ListVersions`), and batched `WorkflowRepository.ListDefinitions`, `WorkflowRepository.FindStepsByVersionIDs`, and `RequestRepository.assemble` using `= ANY($1::uuid[])`.
- **Composite indexes, keyset pagination & partitioning readiness (`database/migrations/20261211000001_add_performance_indexes_and_partition_helpers.go`)**: added composite indexes on `decision.runs` and `audit.events`, backward-compatible O(1) `?cursor=` keyset pagination on `GET /api/v1/audit/events` and `GET /api/v1/audit/decisions`, plus `audit.ensure_monthly_partition(regclass, date)` and append-only monthly range-partitioned archive tables (`audit.events_archive`, `decision.runs_archive`).

### CPU, Concurrency & Runtime Metrics (Item 6)
- **Single AST parse (`app/modules/ruleengine/check.go`, `evaluate.go`)**: `CompileRules` reuses the `*parser.Tree` returned by `analyze`, removing the duplicate `parser.Parse` pass.
- **Lock-free `InFlight` gate (`app/http/middleware/in_flight.go`)**: replaced `sync.Mutex` with lock-free `atomic.Int64` CAS loops.
- **Non-STW runtime metrics & DB pool stats (`app/platform/metrics/metrics.go`, `routes/metrics.go`)**: replaced `runtime.ReadMemStats` with `runtime/metrics.Read` and exported `sql.DBStats` gauges/counters (`riskforge_db_pool_*`).
- **Sharded rate limiter (`app/platform/ratelimit/limiter.go`)**: replaced the single global mutex and full-map sweep with 64 FNV-1a shards, atomic `MaxKeys` cap, and O(1) sampled eviction (`128` entries per sweep).

### Security, Shutdown & Container Hardening (Item 7)
- **Explicit DB pool shutdown (`app/platform/lifecycle/runner.go`, `bootstrap/app.go`)**: added `DBShutdownRunner` (priority `+50`, strictly after HTTP server `0`) to call `sqlDB.Close()` during graceful shutdown.
- **Anti-XFF spoofing & CORS lockdown (`config/http.go`, `app/http/middleware/rate_limit.go`, `activity_log.go`, `config/cors.go`, `app/support/config_validator.go`)**: added right-to-left `X-Forwarded-For` parsing stripping `HTTP_TRUSTED_PROXIES` hops (and single-value enforcement for `X-Real-IP`); removed wildcard `*` CORS defaults and enforced explicit allowlist validation outside `local`/`testing`.
- **Least-privilege `/metrics` role & JSON framework logs (`app/modules/identity/domain/role.go`, `permission.go`, `database/migrations/20261211000002_add_metrics_scraper_role.go`, `config/logging.go`)**: added `METRICS_SCRAPER` role (`metrics:read` only) with DB `CHECK` constraint, and routed Goravel framework logs to `stdout` JSON when `LOG_FILES=false`.
- **Distroless runtime & non-root compose (`Dockerfile`, `scripts/image-check.sh`, `compose.yaml`, `scripts/init-dev-env.sh`)**: migrated runtime stage to `gcr.io/distroless/static-debian12:nonroot` (`USER 65532:65532`, no shell/apk, 0 OS CVEs) and removed `CAP_DAC_OVERRIDE` from `compose.yaml` by running as host `UID:GID`.

### CI/CD & Release Provenance (Item 8)
- **Hardened CI (`.github/workflows/ci.yml`, `.golangci.yml`, `scripts/coverage.sh`)**: pinned all CI container images by `@sha256:` digest, enabled BuildKit and Go caches, added `golangci-lint` (with `gosec`), `scripts/coverage.sh --min-coverage 85`, and `scripts/security-check.sh`.
- **GHCR release pipeline (`.github/workflows/release.yml`)**: automated tagged releases to GHCR with BuildKit provenance, SPDX SBOM (`anchore/sbom-action`), and keyless Cosign signing + SBOM attestation (`sigstore/cosign-installer`).
- Documented all Phase 2 architectural decisions in `docs/adr/0031-phase-2-hardening-and-performance.md` and synchronized `api/openapi/openapi.yaml`, Postman collection, `README.md`, `README.id.md`, `docs/ARCHITECTURE.md`, `docs/BENCHMARK.md`, `docs/CI.md`, `docs/SCRIPTS.md`, and `.env.example`.

## [Phase 1] — 2026-12-11 (PR #24, PR #25) — Quick Wins & Portfolio Polish

### Fixed
- **`ApprovalRequestController.Submit` (`app/http/controllers/approval_request_controller.go`)**: now maps `ErrRequestExists` to HTTP `409 APPROVAL_STATE_CONFLICT` (instead of `500 INTERNAL_ERROR`) and constructs the submitted version response directly from `SubmittedPolicy` returned by `RequestService.Submit`, eliminating the post-commit `GetVersion` database read.
- **`ApprovalRequestController.Review` (`app/http/controllers/approval_request_controller.go`)**: now maps `PolicyService.Compare` errors (`ErrVersionNotFound`, `ErrPolicyNotFound`, `*domain.ValidationError`) through `policyServiceError` instead of falling through to `500 INTERNAL_ERROR`.
- Added pure controller unit tests in `app/http/controllers/approval_request_controller_test.go`.

### Changed & Hardened
- **Unused Goravel providers removed (`bootstrap/providers.go`)**: unregistered 9 unused scaffold providers (`session`, `view`, `ai`, `openai`, `queue`, `grpc`, `mail`, `schedule`, `telemetry`), deleted `config/ai.go`, and dropped `github.com/goravel/openai` + `github.com/openai/openai-go/v3` via `go mod tidy`.
- **Dependencies upgraded (`go.mod`)**: bumped `golang.org/x/net` to `v0.65.0` (with `x/crypto`, `x/sys`, `x/text`, `x/term`, `x/mod`, `x/tools`), closing advisories `GO-2026-7051` and `GO-2026-7052` in `x/net`.
- **OpenTelemetry CVE baseline note (`scripts/vuln-baseline.txt`)**: documented that `&telemetry.ServiceProvider{}` is unregistered (preventing runtime exporter initialization), while `GO-2026-6508`, `GO-2026-6615`, and `GO-2026-6974` remain statically reachable via `goravel/framework/database/db -> telemetry` until a Goravel release after `v1.18.1`.
- **Compose quick-start healthcheck (`compose.yaml`)**: added an `api` healthcheck using `/tmp/riskforge healthcheck`, enabling `docker compose ... up -d --wait`.

### Documentation & Repository Hygiene
- Upgraded `README.md` and `README.id.md` (full parity) with a headline metrics strip, Mermaid architecture and lifecycle diagrams, a 15-line live demo excerpt, and an interactive Redoc link.
- Added `.github/workflows/pages.yml` to publish `api/openapi/openapi.yaml` as a self-contained static Redoc site on GitHub Pages (`redocly/cli:2.79.0`).
- Synchronized `api/openapi/openapi.yaml`, `api/postman/RiskForge.postman_collection.json`, `docs/TESTING.md`, `docs/GETTING_STARTED.md`, `docs/BACKLOG.md`, and `docs/CI.md`.
- Executed ADR 0030 Decision 5: created annotated milestone tags (`m1`, `m2`, `m3`, `m4`, `m5`, `ops`) and pruned 45 merged remote branches on `origin`.

## [ops] — 2026-11-29 (PR #17)
- Operational hardening `OPS-01` to `OPS-06`: PostgreSQL TLS (`DB_SSLMODE`), pool and session timeouts, size-based structured log rotation, SIGTERM readiness `503 draining` and `main healthcheck`, single-query principal loading, weekly `--strict-baseline` vulnerability scan, build version/commit stamping, and Alpine OpenSSL patch.

## [m5] — 2026-11-25 (PR #10)
- Audit event and decision search (`RF-022`), Prometheus `/metrics` and per-client rate limits (`RF-023`), golden/E2E/benchmark suites (`RF-024`), CI pipeline gates (`RF-025`), interactive demo script (`RF-026`), load shedding (`HTTP_MAX_IN_FLIGHT`), and Go 1.26 migration (`ADR 0029`).

## [m4] — 2026-11-24 (PR #8–#9)
- Policy simulator (`RF-017`), versioned multi-tier approval workflows (`RF-018`), maker-checker approval state machine (`RF-019`), atomic publishing (`RF-020`), and policy diff/review with golden test impact (`RF-021`).

## [m3] — 2026-11-22 (PR #7)
- Exact `big.Rat` feature builder (`RF-011`), compiled RAC evaluator (`RF-012`), scorecard/matrix evaluator and golden test execution (`RF-013`), Decision API (`RF-014`), transactional idempotency (`RF-015`), and single-flight LRU compiled policy cache (`RF-016`).

## [m2] — 2026-11-20 (PR #6)
- Append-only data dictionary (`RF-005`), immutable checksummed policy versions (`RF-006`), default-deny RAC expressions (`RF-007`), scorecard (`RF-008`), decision matrix (`RF-009`), and full policy validation with golden test cases (`RF-010`).

## [m1] — 2026-11-17 (PR #1–#5)
- Goravel v1.18 + Fiber bootstrap (`RF-001`), PostgreSQL logical schemas and transaction manager (`RF-002`), JWT auth + RBAC (`RF-003`), product catalog (`RF-004`), structured JSON logging (`LOG-001`), Swagger UI + generated Postman (`DX-001`), and M1 hardening.
