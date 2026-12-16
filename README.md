# RiskForge

[![CI](https://github.com/lathief/RiskForge/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/lathief/RiskForge/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/lathief/RiskForge)](https://github.com/lathief/RiskForge/releases)
[![API Docs](https://github.com/lathief/RiskForge/actions/workflows/pages.yml/badge.svg?branch=main)](https://lathief.github.io/RiskForge/)
![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![Coverage](https://img.shields.io/badge/Coverage-87.4%25-brightgreen)
![License](https://img.shields.io/badge/License-MIT-blue)

Bahasa Indonesia: [README.id.md](README.id.md) · Interactive API Reference: [Redoc (GitHub Pages)](https://lathief.github.io/RiskForge/).

| Coverage | Automated Tests | Engine Latency | Overload Stress | HTTP Contract | Architecture |
|---|---|---|---|---|---|
| **87.4%** combined ([COVERAGE.md](docs/COVERAGE.md)) | **950+ `-race`** + 3 fuzz targets ([TESTING.md](docs/TESTING.md)) | **25–60 µs** pure / ~25 ms E2E ([BENCHMARK.md](docs/BENCHMARK.md)) | **0 × `500`** at 512 workers ([STRESS.md](docs/STRESS.md)) | **62 OpenAPI 3.1** ops ([openapi.yaml](api/openapi/openapi.yaml)) | **33 ADRs** ([docs/adr/](docs/adr/)) |

**A credit decision platform backend in Go**: risk teams version, test, and approve credit policies (Risk Acceptance Criteria, scorecards, decision matrices), and a Loan Application system asks the API for an auditable `APPROVE` / `REFER` / `REJECT`.

Built as a **modular monolith** on Goravel v1.18 with the official Fiber HTTP driver and PostgreSQL 18, developed ticket by ticket with tests, ADRs, and verification evidence for every change. All data is synthetic.

> **Status:** Milestones 1 to 5, operational hardening OPS-01 to OPS-06, Phase 1 quick wins & portfolio polish (PR #24), Phase 2 production hardening & performance tuning (PR #26, [ADR 0031](docs/adr/0031-phase-2-hardening-and-performance.md)), Phase 3 differentiator features (`v1.0.0`, PR #27, [ADR 0032](docs/adr/0032-phase-3-differentiator-features.md)), and Phase 4 audit remediation & hardening ([ADR 0033](docs/adr/0033-cross-schema-read-join-boundary.md); see [CHANGELOG.md](CHANGELOG.md)) are complete. Open findings, with severity and the work that closes each one, are in [BACKLOG.md](docs/BACKLOG.md). See [Roadmap](#roadmap).

## Architecture & lifecycle

```mermaid
flowchart LR
    subgraph Authoring["1. Authoring"]
        A[Catalog + Dictionary] --> B[Policy Draft<br/>RAC · Scorecard · Matrix · Tests]
        B --> C[Validate + Simulate]
    end
    subgraph Governance["2. Governance"]
        C -->|Freeze SHA-256| D[Multi-Tier Approval<br/>Maker-Checker + Diff]
        D -->|Atomic Publish| E[Active Policy Binding]
    end
    subgraph Execution["3. Decision & Audit"]
        E --> F[POST /decisions/evaluate<br/>Idempotent · Compiled Cache]
        F --> G[Immutable Run + Trace<br/>Audit Log · /metrics]
    end
```

```mermaid
flowchart TD
    Clients[Loan Application / Risk Staff] -->|"REST + Bearer JWT / X-API-Key"| HTTP[Goravel + Fiber HTTP Layer]
    subgraph Monolith["RiskForge Modular Monolith (1 Go process)"]
        HTTP --> ID[identity]
        HTTP --> CAT[catalog]
        HTTP --> DICT[dictionary]
        HTTP --> POL[policy]
        HTTP --> ENG[decision + ruleengine + simulation]
        HTTP --> APP[approval]
        HTTP --> AUD[audit]
        ID & CAT & DICT & POL & APP --> AUD
        PLAT[platform: tx · logging · metrics · ratelimit · drain]
    end
    ID & CAT & DICT & POL & ENG & APP & AUD --> PLAT
    PLAT --> PG[(PostgreSQL 18<br/>1 schema per module)]
```

Full module graph, middleware chain, and transaction boundaries: [ARCHITECTURE.md](docs/ARCHITECTURE.md).

## Engineering decisions worth reading

| Decision | Why it is interesting | Where |
|---|---|---|
| **Exact arithmetic, never `float64`** | Rule expressions are parsed with `expr-lang/expr`, but not run on its float VM: the checked syntax tree is converted into closures over `big.Rat`, and decimal literals are re-read from the source text, so `0.3` is exactly 3/10. Scores and bounds are decimal strings. | [ADR 0008](docs/adr/0008-rac-rules-and-expression-language.md), [ADR 0013](docs/adr/0013-rac-evaluator.md) |
| **A default-deny expression language** | Every allowed syntax node is listed; anything else, including every built-in function, is refused before the type check. A technical failure is an error, never a `REJECT`. | `app/modules/ruleengine/check.go`, [DECISION_ENGINE.md](docs/DECISION_ENGINE.md) |
| **Immutable policy versions** | Submitting freezes a canonical snapshot with a SHA-256 checksum; database triggers refuse edits to frozen content, and every decision records the checksum of the version it used. | [ADR 0007](docs/adr/0007-policy-version-immutability.md) |
| **Idempotent decisions** | One transaction claims the `Idempotency-Key` with `INSERT ... ON CONFLICT DO NOTHING`, evaluates, and stores the result; a duplicate waits a bounded time and gets the stored decision. | [ADR 0016](docs/adr/0016-decision-persistence-and-idempotency.md) |
| **Maker-checker with atomic publishing** | Multi-level approval with quorum under a row lock; the last approval archives the old version, activates the new one, and moves the binding in one transaction, with a fixed lock order. | [ADR 0020](docs/adr/0020-approval-state-machine.md), [ADR 0021](docs/adr/0021-atomic-publishing.md) |
| **Overload behaviour that was measured** | A stress test found that queued requests all timed out at 128 workers; load shedding (`503` with `Retry-After`) was added because of it. | [STRESS.md](docs/STRESS.md), [ADR 0028](docs/adr/0028-load-shedding-proxy-and-limiter-overflow.md) |

## What this project demonstrates

| Area | In this repository |
|---|---|
| **Architecture** | Modular monolith with enforced boundaries: `domain` and `application` packages import no framework code; one PostgreSQL schema per module (read-only cross-schema joins explicitly governed by [ADR 0033](docs/adr/0033-cross-schema-read-join-boundary.md)); a single modular composition root (`routes/api.go`, `routes/modules.go`). [ARCHITECTURE.md](docs/ARCHITECTURE.md) |
| **Security** | JWT auth (`jti` + `token_version` + `tokens_valid_after`) with single/all-session revocation (`POST /auth/logout`), opaque refresh token rotation + reuse detection (`POST /auth/refresh`), and atomic per-account exponential lockout; `X-API-Key` scoped machine clients with O(1) prefix lookup, per-product isolation, and dual-key zero-downtime rotation; ADMIN user/role/approval-scope API enforcing Segregation of Duties & advisory-locked last-admin protection; fail-closed optional JSON binding and production startup guardrails; permission matrix with tested SoD plus `METRICS_SCRAPER`; bcrypt behind a semaphore; single-pass right-to-left anti-XFF parsing and default-closed CORS; least-privilege `riskforge_app` vs `riskforge_migrator` DB role separation; full append-only `audit.events` coverage. [ADR 0002](docs/adr/0002-authentication-and-rbac.md), [ADR 0031](docs/adr/0031-phase-2-hardening-and-performance.md), [ADR 0032](docs/adr/0032-phase-3-differentiator-features.md) |
| **Risk analytics** | Exact `big.Rat` evaluation with deterministic ranked adverse action reason codes (`SCORE_FACTOR_*`) on matrix `REJECT`/`REFER` decisions, plus read-only historical portfolio backtesting (`POST /policy-versions/{id}/backtest`) with bounded concurrency semaphore, dedicated rate limiter, k-anonymity floor (`>= 20`), product-match enforcement, `POLICY_BACKTEST_EXECUTED` audit event, and a 3×3 transition confusion matrix. [ADR 0032](docs/adr/0032-phase-3-differentiator-features.md) |
| **Data integrity** | One transaction boundary per business operation (with active policy resolution and compilation outside DB locks), writable CTE run+trace persistence, N+1-free `LATERAL`/`ANY($1::uuid[])` reads, keyset cursor pagination + monthly range-partitioned archive rollover (`./artisan riskforge:archive --before=YYYY-MM-DD`), database constraints and triggers mirroring domain rules (including draft-creator maker-checker & automatic `SUPERSEDED` transitions), concurrency tests under `-race`, and 3 native Go fuzz targets. |
| **Operations** | Readiness turns `503` on SIGTERM, HTTP server drains, then `DBShutdownRunner` closes `*sql.DB` cleanly; built-in `HEALTHCHECK`; idempotent initial admin bootstrap (`./artisan riskforge:bootstrap-admin`); DB pool/statement timeouts checked at start; distroless runtime image (`gcr.io/distroless/static-debian12`, `USER 65532:65532`, zero shell, JSON stdout logs) and non-root `compose.yaml` without `CAP_DAC_OVERRIDE`; SHA-pinned GitHub Actions CI (`golangci-lint`/`gosec`, coverage gate, black-box security probe) and CI-gated GHCR release with Trivy digest scan, SPDX SBOM, and keyless Cosign signing. [VERIFICATION.md](docs/VERIFICATION.md), [ADR 0031](docs/adr/0031-phase-2-hardening-and-performance.md) |
| **Observability** | Structured JSON logs per type (`activity`, `error`, `lifetime`, `query`) and per module, correlated by `X-Request-ID` and W3C `traceparent` (`trace_id`/`span_id`), with SQL timings and redaction; non-STW `runtime/metrics` heap gauge and `sql.DBStats` pool gauges at `/metrics` for `ADMIN` or `METRICS_SCRAPER`. [ADR 0004](docs/adr/0004-structured-logging.md), [ADR 0024](docs/adr/0024-observability-and-rate-limits.md) |
| **API contract** | OpenAPI 3.1 as the single source; Swagger UI (local only); a Postman collection generated deterministically with a pinned, offline toolchain; tests prove routes, spec, and collection agree, and that the running code enforces the spec's auth and permissions. [ADR 0005](docs/adr/0005-swagger-ui-and-generated-postman.md) |
| **Engineering process** | Disposable Docker Compose environments per test run (no Go or PostgreSQL on the host), architecture decision records, and a [verification log](docs/VERIFICATION.md) of what was run to accept each ticket. |

## Known limits

Stated here so that nobody has to discover them. Each one is a row of [BACKLOG.md](docs/BACKLOG.md).

- **One instance.** Rate limits, load shedding, and the compiled policy cache are per process (ADR 0024, SEC-10).
- **Least-privilege DB role opt-in for dev Compose.** `database/init/01_roles.sh` and migration `20261216000002_grant_least_privilege_app_role` provision `riskforge_app` (`SELECT`/`INSERT` only on `audit.*` and `decision.*`, no DDL) alongside the `migrator` Compose profile for production/hardened deployments; the default local dev Compose stack still connects as the schema owner so feature tests can truncate tables (SEC-19).
- **Synthetic data only.** `./artisan riskforge:archive --before=YYYY-MM-DD` handles retention rollover into partitioned archive tables, while field-level PII masking/encryption at rest remains deferred (SEC-01).

## Quick start

Prerequisites: Docker Engine with Compose v2, and Bash (Git Bash on Windows).

```sh
./scripts/init-dev-env.sh                                            # random local secrets in .env.dev
docker compose -p rf-dev --env-file .env.dev up -d --wait            # API on 127.0.0.1:3000 + PostgreSQL (waits until healthy)
docker compose -p rf-dev --env-file .env.dev exec -T api ./artisan migrate
docker compose -p rf-dev --env-file .env.dev exec -T api ./artisan db:seed
curl http://127.0.0.1:3000/health/ready                              # {"status":"ok"}
```

Then open <http://127.0.0.1:3000/swagger>, or follow [GETTING_STARTED.md](docs/GETTING_STARTED.md) for your first authenticated request.

## See it work

One command starts a fresh stack, runs a story with synthetic applicants, and removes the stack: decisions (approve, refer, reject, invalid input), an idempotent replay, a policy change that two approvers publish, the next decision under the new policy, the audit trail, and the metrics.

```sh
./scripts/demo.sh --project rf-live-demo
```

Excerpt from a real run ([DEMO.md](docs/DEMO.md) has the full 12-step output):

```text
-> POST /decisions/evaluate (approve-example.json)
   final_decision: APPROVE | risk_grade: A | total_score: 685.00
-> POST /decisions/evaluate (invalid-null-income.json)
   HTTP 422 INPUT_VALIDATION_ERROR (never disguised as a business REJECT)
-> POST /decisions/evaluate (same Idempotency-Key)
   Idempotent-Replayed: true (same decision_id, zero re-evaluation)
-> POST /policies/{policy}/clone -> PUT rac-rules (min age 21 -> 30)
-> POST /policy-versions/{draft}/simulate
   final_decision: REJECT | stored: false (production still APPROVEs)
-> POST /policy-versions/{draft}/submit -> 2-tier approve (RISK_LEAD -> HEAD_OF_RISK)
   status: APPROVED -> atomic publish v2 ACTIVE, v1 ARCHIVED
-> POST /decisions/evaluate (same applicant, new key)
   final_decision: REJECT | reason_codes: ["AGE_BELOW_MINIMUM"]
-> GET /audit/events?aggregate_type=APPROVAL_REQUEST
   OPENED -> ACTION(RISK_LEAD) -> ACTION(HEAD_OF_RISK) -> PUBLISHED -> CLOSED
```

## Testing

| What | Command | Guide |
|---|---|---|
| Every test (gofmt, vet, `-race`, concurrency tests repeated) | `./scripts/test.sh` | [TESTING.md](docs/TESTING.md) |
| The whole API end to end (130 checks, happy and unhappy flows) | `./scripts/e2e.sh --project rf-live-e2e` | [SCRIPTS.md](docs/SCRIPTS.md) |
| Performance baseline | `./scripts/benchmark.sh` | [BENCHMARK.md](docs/BENCHMARK.md) |
| Stress (overload, paused database, recovery, soak, login storm) | `./scripts/stress.sh` | [STRESS.md](docs/STRESS.md) |
| Black-box security probe (124 checks) | `./scripts/security-check.sh --project rf-live-sec` | [SECURITY_TESTING.md](docs/SECURITY_TESTING.md) |
| Core CI script gates on your machine (see [CI.md](docs/CI.md) for `lint`, `coverage`, `security`) | `./scripts/ci.sh` | [CI.md](docs/CI.md) |

## Tech stack

Go 1.26 · Goravel v1.18 · Fiber (via `goravel/fiber`) · PostgreSQL 18 · JWT (HS256) · bcrypt · OpenAPI 3.1 · Swagger UI 5 · Postman / Newman · Docker Compose · testify

## API

62 operations. Browse the [interactive Redoc API Reference](https://lathief.github.io/RiskForge/) (published from `.github/workflows/pages.yml`), inspect the single-source contract in [api/openapi/openapi.yaml](api/openapi/openapi.yaml), copy real `curl` examples from [API_EXAMPLES.md](docs/API_EXAMPLES.md), or import the generated Postman collection in [api/postman/](api/postman/).

| Area | Paths | Who |
|---|---|---|
| Health and metrics | `/health/live`, `/health/ready`, `/metrics` | Public; `/metrics`: `ADMIN` or `METRICS_SCRAPER` |
| Auth | `/api/v1/auth/login`, `/api/v1/auth/refresh`, `/api/v1/auth/logout`, `/api/v1/auth/me` | `login` and `refresh` public; `logout` and `me` any authenticated caller |
| Users and API clients | `/api/v1/users` (with `roles`, `approval-scopes`), `/api/v1/api-clients` (with `products`, `rotate-key`, `revoke`) | `ADMIN` (`user:manage`) |
| Catalog and dictionary | `/api/v1/products`, `/api/v1/dictionary/variables` | Read: admin, analyst, approver, auditor; write: admin (products), admin and analyst (dictionary) |
| Policy configuration | `/api/v1/policies`, `/api/v1/policy-versions/{id}` with `rac-rules`, `scorecard`, `decision-matrix`, `test-cases`, `validate`, `simulate`, `backtest`, `diff`, `submit` | Analyst writes, simulates, backtests, and submits; approvers and auditors read |
| Approval | `/api/v1/approval-workflows`, `/api/v1/approval-requests` with `review` and `actions` | Admin configures workflows; approvers act on the active step |
| Decisions | `/api/v1/decisions/evaluate`, `/api/v1/decisions`, `/api/v1/decisions/{id}` | API consumer / scoped `X-API-Key` client evaluates and reads its own permitted products; auditor reads all |
| Audit | `/api/v1/audit/events`, `/api/v1/audit/decisions` | Auditor |

Every route except `/health/*` can answer `503 SERVICE_BUSY` with `Retry-After: 1` when the process already handles `HTTP_MAX_IN_FLIGHT` requests (default 64).

## Documentation

All documentation is in English. The design, the ADRs, and the development guide were written in Indonesian and translated in DOC-002; only `README.id.md` stays in Indonesian.

| Guide | Contents |
|---|---|
| [GETTING_STARTED.md](docs/GETTING_STARTED.md) | Clone to first API call, tests, reset, troubleshooting. |
| [ARCHITECTURE.md](docs/ARCHITECTURE.md) | Diagrams, module boundaries, request lifecycle, transactions. |
| [DOMAIN_GUIDE.md](docs/DOMAIN_GUIDE.md) | Credit concepts: product, RAC, scorecard, decision matrix, policy, approval. |
| [DECISION_ENGINE.md](docs/DECISION_ENGINE.md) | Engine behaviour: pipeline, precedence, edge cases. |
| [API_EXAMPLES.md](docs/API_EXAMPLES.md) | `curl` calls with captured responses and errors. |
| [DEMO.md](docs/DEMO.md) | One end-to-end story on a fresh stack with its real output. |
| [TESTING.md](docs/TESTING.md), [COVERAGE.md](docs/COVERAGE.md) | How tests are organized, what each suite proves, and statement coverage. |
| [CI.md](docs/CI.md), [SCRIPTS.md](docs/SCRIPTS.md) | The pipeline, the same gates on your machine, and every script. |
| [STRESS.md](docs/STRESS.md), [SECURITY_TESTING.md](docs/SECURITY_TESTING.md), [BENCHMARK.md](docs/BENCHMARK.md) | Overload and recovery, where each security property is tested, and the performance baseline. |
| [BACKLOG.md](docs/BACKLOG.md), [VERIFICATION.md](docs/VERIFICATION.md), [CHANGELOG.md](CHANGELOG.md) | Open findings, ticket verification evidence, and release/phase changelog. |
| [docs/README.md](docs/README.md) | Documentation index and what each folder contains. |
| [docs/adr/](docs/adr/), [SYSTEM_DESIGN.md](SYSTEM_DESIGN.md) | Architecture Decision Records and the full design specification. |
| [DEVELOPMENT.md](docs/DEVELOPMENT.md) | Exact commands and conventions for developers and AI coding assistants. |

## How this was built

The project was developed with the help of an AI coding assistant, under the rules of `SYSTEM_DESIGN.md` section 0: one ticket at a time, each with acceptance criteria, tests, an ADR when a decision is made, a review, and the commands that were run recorded in [VERIFICATION.md](docs/VERIFICATION.md). The command reference used for that work, by people and assistants alike, is [DEVELOPMENT.md](docs/DEVELOPMENT.md).

## Roadmap

| Milestone | Scope | Status |
|---|---|---|
| M1 Foundation | Bootstrap, PostgreSQL, identity and RBAC, product catalog | Done |
| Hardening, LOG-001, DX-001, DOC-001 | Three review rounds, structured logs, Swagger and Postman, guides | Done |
| M2 Policy configuration | Data dictionary, versioned policy drafts, RAC, scorecard, matrix validation | Done (RF-005 to RF-010) |
| M3 Decision engine | Features, RAC, scorecard and matrix evaluation, idempotent decision API, compiled policy cache | Done (RF-011 to RF-016) |
| M4 Governance | Simulator, multi-level approval, atomic publishing, policy diff and review | Done (RF-017 to RF-021, PR #8 and #9) |
| M5 Hardening | Audit search, metrics, rate limits, CI/CD, benchmarks, demo, stress and security tests | Done (RF-022 to RF-026 and the milestone validation, PR #10) |
| OPS Operations | Database settings and TLS, log rotation, shutdown drain and healthcheck, caller in one query, weekly scan and build identity, OpenSSL fix | Done (OPS-01 to OPS-06, PR #17) |
| Phase 1 Polish | Approval error-mapping fixes, unused provider pruning, README & Mermaid upgrade, GitHub Pages Redoc, Compose healthcheck, milestone tags | Done (PR #24, PR #25) |
| Phase 2 Hardening & Performance | Decoupled `Evaluate`, `LATERAL`/`ANY` batching, composite indexes + keyset cursor + archive partitions, single AST parse, lock-free `InFlight`, `runtime/metrics` + `sql.DBStats`, sharded rate limiter, `DBShutdownRunner`, anti-XFF/CORS lockdown, `METRICS_SCRAPER`, distroless image, CI hardening & GHCR/SBOM/Cosign release | Done (PR #26, [ADR 0031](docs/adr/0031-phase-2-hardening-and-performance.md)) |
| Phase 3 Differentiators (`v1.0.0`) | User/role/approval-scope API with SoD, JWT revocation/refresh rotation/lockout, full audit expansion, scoped `X-API-Key` API clients, ranked `SCORE_FACTOR_*` adverse action reasons, historical portfolio backtesting | Done (PR #27, [ADR 0032](docs/adr/0032-phase-3-differentiator-features.md)) |
| Phase 4 Remediation & Hardening | Atomic lockout, backtest k-anonymity/product-match/audit + concurrency semaphore, fail-closed optional JSON binding, advisory-locked last-admin guard, production config guardrails, `riskforge_app` vs `riskforge_migrator` DB roles, `riskforge:bootstrap-admin` & `riskforge:archive` CLIs, W3C `traceparent`, SHA-pinned CI + release Trivy gate, native Go fuzz targets, [ADR 0033](docs/adr/0033-cross-schema-read-join-boundary.md) | Done (`feat/phase-4-hardening-remediation`) |
| Next | Multi-instance shared state (Redis rate limit / policy invalidation), field-level PII masking, backup/restore drill | Planned; see [BACKLOG.md](docs/BACKLOG.md) |

Ticket-level detail is in `SYSTEM_DESIGN.md` section 18; the limits found at each milestone are in [M2_NOTES.md](docs/M2_NOTES.md) to [M5_NOTES.md](docs/M5_NOTES.md).

## License

[MIT](LICENSE). Portions derive from the Goravel application scaffold (MIT).
