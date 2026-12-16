# RiskForge documentation

`SYSTEM_DESIGN.md` (root) is the **design specification**: scope, invariants, and the full target design. The guides in this folder are **practical and follow the code that exists today**. When a guide describes something that is not built yet, it is marked **Planned** with the ticket that will deliver it. If a guide and the code disagree, the code and its tests win; fix the guide.

## Guides

| Guide | Read it when you want to... | Status |
|---|---|---|
| [GETTING_STARTED.md](GETTING_STARTED.md) | Go from `git clone` to your first authenticated API call. | Current |
| [ARCHITECTURE.md](ARCHITECTURE.md) | See how a request travels through Goravel/Fiber, middleware, modules, and PostgreSQL. | Current |
| [DOMAIN_GUIDE.md](DOMAIN_GUIDE.md) | Understand the credit vocabulary: product, RAC, scorecard, decision matrix, policy, approval. | Concepts, each marked with its status (product, dictionary, policy configuration, decision engine, and governance implemented) |
| [API_EXAMPLES.md](API_EXAMPLES.md) | Copy working `curl` calls with real responses and errors. | Current (62 operations) |
| [DEMO.md](DEMO.md) | Run one story end to end on a fresh stack and see its real output: decisions, a policy change through two approvers, the audit trail, and the metrics. | Current (RF-026) |
| [TESTING.md](TESTING.md) | Run and write unit, integration, HTTP, concurrency, and contract tests. | Current |
| [COVERAGE.md](COVERAGE.md) | See how much of each package the unit tests, and unit plus integration tests, cover. | Current (Phase 3: 87.4% combined; >= 85% CI gate) |
| [DECISION_ENGINE.md](DECISION_ENGINE.md) | Understand how RAC, scorecard, and matrix will be evaluated, including precedence and edge cases. | **Implemented** (M3, RF-011..RF-016): features, RAC, scorecard, matrix, Decision API, persistence, idempotency, and the policy cache |
| [BENCHMARK.md](BENCHMARK.md) | See the performance baseline: engine-only and end-to-end latency, throughput, resource use, the environment, and how to read it. | Current (RF-024, one machine) |
| [STRESS.md](STRESS.md) | See how the API behaves past its load: the ramp to 512 clients, a paused database, recovery, soak, login storm, and why load shedding was added. | Current (M5 validation) |
| [SECURITY_TESTING.md](SECURITY_TESTING.md) | Know which security properties are tested where, run the black-box probe, and see what the M5 validation found. | Current (M5 validation) |
| [CI.md](CI.md) | Know what the CI pipeline checks, run the same gates locally, read a failure, and add a gate. | Current (RF-025) |
| [SCRIPTS.md](SCRIPTS.md) | Run any script in `scripts/` (secrets, Postman, e2e, demo, tests, benchmark, stress, security checks, CI gates, vulnerability scan, coverage, Swagger UI update) and Artisan database commands. | Current |
| [VERIFICATION.md](VERIFICATION.md) | See what was run to accept each ticket and what was observed. | Current |
| [M3_NOTES.md](M3_NOTES.md) | Know the limits, deviations from the design, and open decisions of milestone 3 (RF-011 to RF-016), plus its milestone audit and review fixes. | Current (M3 complete) |
| [M4_NOTES.md](M4_NOTES.md) | Know the limits, deviations from the design, and open decisions of milestone 4 (RF-017 onward). | Current (RF-017 to RF-021, M4 complete) |
| [M5_NOTES.md](M5_NOTES.md) | Know the limits, deviations from the design, and open decisions of milestone 5 (RF-022 onward). | Current (M5 complete, merged to `main` in PR #10) |
| [BACKLOG.md](BACKLOG.md) | Track the security, reliability, design, and tooling findings of the milestone 3 and milestone 4 reviews, the M5 tickets, the M5 validation, and the post-M5 review (including product feature proposals) that are not fixed yet and are planned after milestone 5. One file; ids with `M4-` come from milestone 4. | Current, open items |
| [M1_NOTES.md](M1_NOTES.md) | See what milestone 1 built, as read from the code: architecture, endpoints, access control, logs, tooling, and its known limits. | Current (M1) |
| [M2_NOTES.md](M2_NOTES.md) | Know the limits, deviations from the design, and open decisions of milestone 2 (RF-005 to RF-010). | Current (M2) |
| [adr/](adr/) | Know *why* a technical decision was made and what it costs. | Current |

Planned guides, written when the code they describe exists: `SECURITY.md` (threat model and controls), `DATABASE.md` (schemas, locking, migrations), `OBSERVABILITY.md` (logs, request ID, metrics), `TRADEOFFS.md` (technology choices and limits), and `../CONTRIBUTING.md` (pull request standards).

Other references: [`DEVELOPMENT.md`](DEVELOPMENT.md) (development guide: exact commands and conventions for developers and AI coding assistants, formerly `AGENT_RUNBOOK.md` at the root), [`../api/openapi/openapi.yaml`](../api/openapi/openapi.yaml) (API contract), Swagger UI at `/swagger` when `rf-dev` runs.

## Repository layout

What each folder contains. Folders marked *scaffold* come from the Goravel v1.18.1 application template and are kept as the framework expects them (`SYSTEM_DESIGN.md` 3.1).

| Path | Contents |
|---|---|
| `main.go` | Process entry point: boots Goravel, validates configuration, writes lifecycle events to `lifetime.log`, runs the HTTP server until SIGTERM, then drains. `main healthcheck` probes `/health/live` of the running instance without booting a second one (the image `HEALTHCHECK`). |
| `artisan` | Wrapper for `go run . artisan <command>` (migrate, seed, ...). Run it inside the `api` container, not on the host. |
| `bootstrap/` | Composition of the application: service providers (`providers.go`), global middleware and panic handler (`app.go`), CLI commands (`commands.go`), migration list (`migrations.go`), seeder list (`seeders.go`). |
| `config/` | *Scaffold* plus RiskForge settings. Each file registers one config group read from environment variables (`http.go` driver = Fiber, `database.go`, `logging.go`, `hashing.go`, `jwt.go`, `docs.go`, `demo.go`, `auth.go`, `ratelimit.go`, `cors.go`, ...). |
| `routes/` | `api.go` and `modules.go` register every HTTP route and wire per-module controllers to use cases (the composition root). `limiters.go` configures rate limiters, and `metrics.go` registers policy cache and `sql.DBStats` pool metrics. |
| `app/console/` | Operational Artisan CLI commands (`commands/bootstrap_admin.go` for idempotent initial ADMIN creation, `commands/archive.go` for retention rollover into partitioned archive tables). |
| `app/http/` | Transport layer only. `controllers/` (thin HTTP adapters), `middleware/` (request ID, security headers, activity log, in-flight limit, authentication, permissions, rate limit, module label, panic recovery), `auth/` (HS256 JWT issuer/verifier and principal helpers), `responses/` (standard error envelope), `ctxkeys/` (request-scoped keys). |
| `app/modules/` | Business modules, split into `domain/` (pure Go rules, no framework imports; omitted in `audit`, `decision`, and `simulation`), `application/` (use cases and the ports they need), and `infrastructure/` (PostgreSQL and Goravel adapters). Implemented: `identity` (JWT auth, sessions, lockout, users/roles/scopes, scoped `X-API-Key` API clients), `catalog`, `dictionary`, `policy`, `decision`, `simulation` (RF-017 simulator and FEAT-02 backtesting), `approval` (workflow configuration RF-018, approval state machine RF-019, atomic publish RF-020), `audit` (append-only event log across all modules, search, and decision history). `ruleengine/` is a pure package that checks RAC expressions (RF-007) and evaluates RAC rules (RF-012); scorecard, decision matrix, and adverse-action reason evaluation live in `policy/domain/` (RF-013, FEAT-02). |
| `app/platform/` | Cross-cutting infrastructure with no business logic: `tx/` (transaction port), `database/` (transaction manager and query logging), `logging/` (structured JSON logs), `metrics/` (counters, histograms, non-STW `runtime/metrics` heap gauge, and `sql.DBStats` pool gauges in Prometheus text format), `ratelimit/` (64-shard token bucket limiter), `lifecycle/` (shutdown drain state read by `/health/ready` and `DBShutdownRunner` closing `*sql.DB` after HTTP drain). |
| `app/support/` | Small framework-agnostic helpers: startup configuration validation (`config_validator.go`), the `APP_KEY` check (`app_key.go`), the database DSN (`dsn.go`), and the build version and commit (`build_info.go`). |
| `app/preflight/` | Imported by `main.go` for its `init`: refuses to start the server without an `APP_KEY` (exit 1 instead of Goravel's exit 0); `artisan` and `healthcheck` are exempt. |
| `app/facades/` | *Scaffold.* Typed accessors for Goravel services. Used in transport and infrastructure code only, never in `domain/` or `application/`. |
| `database/init/` | PostgreSQL container initialization scripts (`01_roles.sh` provisions the least-privilege `riskforge_app` runtime role). |
| `database/migrations/` | Versioned schema changes run by `./artisan migrate`, registered in `bootstrap/migrations.go`. |
| `database/seeders/` | Synthetic demo data (demo users, `KTA_DEMO`). Refuses to run unless `APP_ENV` is `local` or `testing`. |
| `api/openapi/` | `openapi.yaml`, the single source of truth for the HTTP contract (OpenAPI 3.1). |
| `api/postman/` | Postman collection **generated** from the contract, plus a non-secret environment template. Never edited by hand. |
| `public/swagger/` | Swagger UI page and its pinned, vendored assets (`vendor/`). Served only in local/testing. |
| `scripts/` | Developer tooling run through throwaway containers: `init-dev-env.sh` (local secrets), `generate-postman.sh` (collection generator), `smoke-postman.sh` (runs the collection), `update-swagger-ui.sh` (vendor Swagger UI), `e2e.sh` (end-to-end check of the whole API), `demo.sh` and `demo/` (walkthrough), `test.sh` (all tests in one disposable project), `benchmark.sh`, `stress.sh`, and `bench/` (performance baseline and stress test), `security-check.sh` and `security/` (black-box security checks), `ci.sh` and its gates (`docs-check.sh` with `check-docs.js`, `contract-check.sh`, `migration-check.sh`, `image-check.sh`, `vuln-check.sh`), `coverage.sh`. `postman/` holds the pinned tool versions (`package.json`, `package-lock.json`) and the generator's helper scripts. See [SCRIPTS.md](SCRIPTS.md). |
| `tests/` | Framework-level tests. `test_case.go` boots the app once, `routes.go` registers test-only probe routes, `feature/` holds HTTP and PostgreSQL integration suites. Unit tests live next to the code they test (`*_test.go`). |
| `docs/` | These guides and `adr/` (Architecture Decision Records). |
| `storage/` | Runtime output, git-ignored: `storage/logs/{activity,error,lifetime,query}.log`, their rotated copies (`*.N.log`, OPS-02), and framework logs. |
| `compose.yaml`, `Dockerfile` | Isolated dev/test runtime (`api` + `db`) and the release image. |
| `.env.example`, `.env.dev.example` | Documented, secret-free configuration templates. Real values live in git-ignored `.env` / `.env.dev`. |
