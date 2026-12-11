# Changelog

All notable changes to **RiskForge** are documented in this file.

## [Unreleased] — Phase 1: Quick Wins & Portfolio Polish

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
