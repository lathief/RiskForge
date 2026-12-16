# Architecture

RiskForge is a **modular monolith**: one Go process (Goravel v1.18 with the official Fiber HTTP driver) and one PostgreSQL 18 database. Business capabilities live in separate modules with explicit boundaries, so they can be reasoned about and tested independently without the operational cost of microservices. The full target design is in `SYSTEM_DESIGN.md` sections 5 to 12; this page describes what runs today.

## High-level view

```mermaid
flowchart TD
    LoanApp[Loan Application client] -->|"REST + Bearer JWT / X-API-Key"| API
    Staff[Risk analyst / approver / admin / auditor / metrics scraper] -->|"REST + Bearer JWT"| API
    Dev[Developer] -->|"/swagger (local only)"| API

    subgraph Process["RiskForge process (Goravel + Fiber driver)"]
        API[HTTP layer: routes, middleware, controllers]
        API --> AUTH[Authentication and RBAC]
        AUTH --> IDENTITY[identity module]
        API --> CATALOG[catalog module]
        API --> DICTIONARY[dictionary module]
        API --> POLICY[policy module - M2, diff RF-021]
        API --> ENGINE[decision + ruleengine + simulation - M3, RF-017, backtest FEAT-02]
        API --> APPROVAL[approval module - workflows RF-018, requests RF-019, atomic publish RF-020]
        API --> AUDIT[audit module - event log RF-020, search RF-022, SEC-17]
        IDENTITY --> CATALOG
        IDENTITY --> AUDIT
        POLICY --> CATALOG
        POLICY --> DICTIONARY
        ENGINE --> POLICY
        ENGINE --> DICTIONARY
        APPROVAL --> POLICY
        APPROVAL --> CATALOG
        APPROVAL --> IDENTITY
        APPROVAL --> AUDIT
        PLATFORM[platform: transactions, structured logging, metrics, rate limit, drain]
    end

    IDENTITY --> PLATFORM
    CATALOG --> PLATFORM
    DICTIONARY --> PLATFORM
    POLICY --> PLATFORM
    ENGINE --> PLATFORM
    APPROVAL --> PLATFORM
    AUDIT --> PLATFORM
    PLATFORM --> DB[(PostgreSQL 18)]
    PLATFORM --> LOGS[[storage/logs: activity, error, lifetime, query]]
```

All modules in the diagram exist; an arrow between modules means a Go import (`ruleengine` is used by `policy` and `decision`, and `simulation` uses `decision` and `policy`). `GET /metrics` and the rate limits (RF-023) belong to the HTTP layer and the platform box.

## Modules

| Module | Owns | Status | Code |
|---|---|---|---|
| `identity` | Users, roles (`METRICS_SCRAPER` added in Phase 2), approval scopes (`user_approval_scopes`), permission matrix, JWT login/logout/refresh rotation/lockout (`revoked_tokens`, `refresh_tokens`, `token_version`), ADMIN user/role/scope API with SoD, and scoped `X-API-Key` API clients (`api_clients`, `api_client_products`) | Implemented (RF-003, RF-019, ADR 0031, ADR 0032) | `app/modules/identity` |
| `catalog` | Credit products (`KTA_DEMO`, ...) | Implemented (RF-004) | `app/modules/catalog` |
| `dictionary` | Input variables and derived features: typed definitions, append-only versions, one schema version | Implemented (RF-005), with the feature builder `BuildFeatures` for derived values (RF-011) | `app/modules/dictionary` |
| `policy` | Policy packages and versioned drafts with frozen, checksummed snapshots | Implemented (RF-006), with RAC rules (RF-007), scorecard (RF-008), decision matrix (RF-009), and test cases with full validation (RF-010); the test cases are executed through the decision pipeline, with the evaluator `CompilePolicy` (RF-013) | `app/modules/policy` |
| `ruleengine` | Pure RAC expression checking (`Analyze`: syntax, allowed subset of the `expr` language, known variables, boolean result) and RAC compilation/evaluation (`CompileRules`, `Evaluate`). Scorecard and decision matrix evaluation live in `app/modules/policy/domain`. | Checking (RF-007) and RAC evaluation (RF-012) implemented | `app/modules/ruleengine` |
| `decision` | Decision API: resolves the active policy, evaluates an application, enforces per-product API client isolation, returns the decision with its trace, and lists caller-scoped runs | `POST /decisions/evaluate` (RF-014, decoupled hot path & writable CTE in ADR 0031), `GET /decisions` (caller-scoped, ADR 0032), `GET /decisions/{id}` (RF-015), compiled policy cache (RF-016), and `decision.runs_archive` | `app/modules/decision` |
| `simulation` | Policy simulator and historical portfolio backtesting: evaluates one applicant or up to 2,000 historical `decision.runs` against any version with the Decision API's evaluation core (`decision/infrastructure.NewEvaluablePolicy`) and stores nothing. No owned tables. | `POST /policy-versions/{version_id}/simulate` (RF-017) and `POST /policy-versions/{version_id}/backtest` (bounded worker pool + frozen-version LRU cache, ADR 0032) | `app/modules/simulation` |
| `approval` | Approval workflow configuration (one workflow per product and policy scope, append-only versions of sequential steps with role, scope, quorum) and approval requests: submit opens a request pinned to the policy checksum and workflow version; the state machine records approver actions on the active step. Calls the policy module through a port. | Workflow configuration (RF-018) and state machine (RF-019) implemented, schema `approval`: `workflow_definitions`, `workflow_versions`, `workflow_steps`, `requests`, `actions`; the last approval publishes the version in the same transaction (RF-020); the review endpoint returns the policy diff (RF-021) | `app/modules/approval` |
| `audit` | Append-only domain event log (`audit.events`, `audit.events_archive`, `audit.ensure_monthly_partition`): who, when, action, entity, identifiers only | Event log covers authentication (`AUTH_*`), `ACCESS_DENIED`, user & API client admin (`USER_*`, `API_CLIENT_*`), catalog/dictionary/policy-draft mutations, approval workflows, approval history, and publication (`SEC-17`, ADR 0032); `GET /audit/events` and `GET /audit/decisions` support keyset `?cursor=` pagination (ADR 0031) | `app/modules/audit` |
| `platform` | Transaction manager, query logging, structured logs, metrics registry (`GET /metrics` with non-STW `runtime/metrics` and `sql.DBStats`), 64-shard token bucket rate limiter, shutdown drain (`lifecycle`, `DBShutdownRunner`, `main healthcheck`) | Implemented (RF-023, OPS-03, ADR 0031) | `app/platform` |

Each PostgreSQL schema belongs to one module (`identity`, `catalog`, `dictionary`, `policy`, `approval`, `decision`, `audit`), and only that module writes to it. Cross-module calls go through application interfaces, with one explicitly documented exception ([ADR 0033](adr/0033-cross-schema-read-join-boundary.md)): read-only queries may join another module's table for display or filtering (`catalog.products` in the policy and approval repositories, the policy tables in the decision history, `identity.users` in the audit search, `decision.runs` in the simulation backtest sample source, and the approval triggers that read `policy.policy_versions`).

## Layers and dependency direction

```mermaid
flowchart LR
    ROUTES["routes/api.go (composition root)"] --> CTRL[app/http/controllers]
    ROUTES --> MW[app/http/middleware]
    CTRL --> APP["app/modules/*/application (use cases + ports)"]
    MW --> APP
    APP --> DOMAIN["app/modules/*/domain (pure rules)"]
    INFRA["app/modules/*/infrastructure (Postgres adapters)"] -->|implements ports| APP
    INFRA --> PLAT[app/platform/database]
    ROUTES -.wires.-> INFRA
```

Rules that keep the boundaries honest:

- `domain/` and `application/` import no Goravel, Fiber, HTTP, or SQL packages, so their unit tests run without booting the framework. Each review checks the imports.
- Controllers only translate HTTP into a use-case call and back. They pass `ctx.Context()`, never the Fiber-backed `http.Context`, because the driver returns that object to a pool when the handler ends.
- Repositories get their query handle from `database.Manager.Querier(ctx)`, which returns the transaction carried by `ctx` when there is one. A repository can therefore never write outside the current business transaction by accident.
- `routes/api.go` and `routes/modules.go` form the single composition root that constructs concrete adapters and wires them into services for the HTTP API; the seeders in `database/seeders/` and operational CLI commands in `app/console/commands/` build their own repositories.

## Request lifecycle

What happens on `GET /api/v1/products` with a valid token:

```mermaid
sequenceDiagram
    autonumber
    participant C as Client
    participant SEC as SecurityHeaders
    participant RID as RequestID
    participant DRV as Fiber driver globals
    participant ACT as ActivityLog
    participant GATE as InFlightLimit
    participant MOD as Module catalog
    participant AUTHN as Authenticate
    participant PERM as RequirePermission product read
    participant CTL as ProductController
    participant SVC as ProductService
    participant REPO as ProductRepository
    participant DB as PostgreSQL

    C->>SEC: GET /api/v1/products
    SEC->>RID: security headers set on the response
    RID->>DRV: accept or generate X-Request-ID
    DRV->>ACT: 3 s timeout, CORS, maintenance
    ACT->>GATE: capture request (redacted)
    GATE->>MOD: place taken (HTTP_MAX_IN_FLIGHT)
    MOD->>AUTHN: label module = catalog
    AUTHN->>DB: load user, roles, scopes, token_version & revocation (one query; or verify X-API-Key)
    AUTHN->>PERM: principal attached
    PERM->>CTL: permission granted
    CTL->>SVC: List(ctx.Context(), filter)
    SVC->>REPO: List(ctx, filter)
    REPO->>DB: COUNT + SELECT ... LIMIT/OFFSET ($1..$3)
    DB-->>REPO: rows
    REPO-->>CTL: domain products
    CTL-->>ACT: 200 JSON
    ACT-->>C: response + activity.log entry
```

Failures short-circuit with the standard error envelope and the same `request_id`:

| Where | Result |
|---|---|
| No, revoked, or invalid token / `X-API-Key` | `401 UNAUTHENTICATED` from `Authenticate` (JWT `token_version`, `identity.revoked_tokens`, active status, and roles are checked in PostgreSQL on every request, so disabled or logged-out callers are rejected immediately). |
| Missing permission | `403 FORBIDDEN` from `RequirePermission`. Without `Authenticate` in front it fails closed with `401`. |
| Invalid input | `422 INPUT_VALIDATION_ERROR` with per-field `details`. |
| Unknown route (any method) | `404 ROUTE_NOT_FOUND` from the fallback handler. |
| Panic | `500 INTERNAL_ERROR`; `middleware.Recover` writes the stack trace to `error.log` without headers or body. |
| Login while bcrypt slots are full | `503 SERVICE_BUSY` with `Retry-After` (ADR 0003). |
| More than `HTTP_MAX_IN_FLIGHT` requests in flight (default 64) | `503 SERVICE_BUSY` with `Retry-After: 1` from `InFlightLimit`, at once, logged and counted in `riskforge_requests_shed_total`; `/health/*` is never refused (ADR 0028). |
| A rate limit used up (login/refresh, evaluate + per-client/product, analysis routes incl. backtest) | `429 RATE_LIMITED` with `Retry-After` from `RateLimit` (ADR 0024, ADR 0032). |
| Body over 64 KiB / request over 3 s | `413` / `408` plain text from the Fiber driver. |

## Transactions and concurrency

- `tx.Manager.WithinTransaction(ctx, fn)` (port in `app/platform/tx`, Goravel adapter in `app/platform/database`) commits when `fn` returns nil and rolls back on an error or panic. Nested calls join the outer transaction.
- Read-modify-write uses row locks: product updates run `SELECT ... FOR UPDATE` inside the transaction, so concurrent updates to different fields do not overwrite each other.
- Policy writes lock in one order, the package row, then the version row, then the active binding, so two writers on the same policy cannot deadlock.
- Uniqueness is enforced by the database (`UNIQUE` plus `ON CONFLICT DO NOTHING`), so concurrent creates of the same product code produce exactly one row and a `409` for the rest.
- Both behaviours are covered by concurrency tests under `-race` ([TESTING.md](TESTING.md)).

## Cross-cutting concerns

| Concern | Implementation | Reference |
|---|---|---|
| Authentication | HS256 JWT (`jti` + `ver`, single/all-session revocation, opaque refresh token rotation with reuse detection, per-account lockout) and scoped `X-API-Key` API clients with dual-key zero-downtime rotation | ADR 0002, ADR 0032 |
| Authorization | Permission matrix per role with Segregation of Duties (user/role/approval-scope API), per-product API client isolation, and `ACCESS_DENIED` audit recording | ADR 0002, ADR 0032, `permission.go` |
| Password hashing | bcrypt cost 12 behind a semaphore | ADR 0003 |
| Correlation | `X-Request-ID` echoed or generated and W3C `traceparent` (`trace_id`/`span_id`) propagated into every log type | `middleware/request_id.go` |
| Structured logs | `activity.log`, `error.log`, `lifetime.log`, `query.log` per module, redacted | ADR 0004, `SYSTEM_DESIGN.md` 15.4 |
| Configuration | Environment variables; startup refuses weak or unsafe values | `app/support/config_validator.go` |
| API contract | OpenAPI 3.1, Swagger UI (local only), generated Postman collection, parity test | ADR 0005 |

## Runtime topology

```mermaid
flowchart LR
    subgraph Compose["docker compose -p <project>"]
        api["api: golang:1.26, source bind-mounted, 127.0.0.1:3000"]
        db[("db: postgres:18, no host port, named volume")]
        api -->|backend network| db
    end
    host["Host: curl, browser, Postman"] -->|127.0.0.1 only| api
```

Every developer, agent, or test run uses its own Compose project name (`rf-dev`, `rf-test-<ticket>`), so networks and database volumes never collide; `compose.yaml` runs as the host `UID:GID` with `cap_drop: [ALL]` and no `CAP_DAC_OVERRIDE`. The release image (`Dockerfile`) is a static binary on `gcr.io/distroless/static-debian12` (`USER 65532:65532`, matching distroless `nonroot`) with no shell or OS package manager, streaming both structured and framework logs as JSON to `stdout` (`LOG_FILES=false`), without `.env`, docs assets, or the API spec. At shutdown, `DrainRunner` (`-100`) flips `/health/ready` to `503`, the HTTP server (`0`) finishes in-flight requests, and `DBShutdownRunner` (`+50`) closes the `*sql.DB` pool cleanly ([ADR 0031](adr/0031-phase-2-hardening-and-performance.md)).
## From a change to a verified release
Every check is a script (plus `golangci-lint` with `.golangci.yml`). Locally, `./scripts/ci.sh` runs the core script gates (`docs`, `contract`, `migrations`, `tests`, `e2e`, `image`, `vuln`, plus optional `vulnimage`), while `lint`, `coverage` (`./scripts/coverage.sh --min-coverage 85`), and `security` (`./scripts/security-check.sh`) can be run individually alongside them ([CI.md](CI.md)). Each gate that needs a database creates its own Compose project and removes only that project. Tagged releases (`v*.*.*`) publish the distroless image to GHCR with an SPDX SBOM and keyless Cosign signature (`.github/workflows/release.yml`).
```mermaid
flowchart LR
    Change[Commit on a ticket branch] --> Docs[docs-check + actionlint]
    Change --> Lint["golangci-lint + gosec"]
    Change --> Contract["contract-check: OpenAPI lint, Postman parity"]
    Change --> Mig["migration-check: up, down, up"]
    Change --> Tests["test.sh: gofmt, vet, race, concurrency"]
    Change --> Cov["coverage.sh: >= 85% gate"]
    Change --> Sec["security-check: black-box probe"]
    Change --> E2E["e2e.sh: 130 checks + Postman run"]
    Change --> Image["image-check: distroless release image"]
    Change --> Vuln["vuln-check: govulncheck vs baseline"]
    Change --> VulnImg["vuln-check --image: Trivy on release image"]
    Docs & Lint & Contract & Mig & Tests & Cov & Sec & E2E & Image & Vuln & VulnImg --> Gate{CI passed}
    Gate --> Review[Review and merge]
    Review -->|Tag v*.*.*| Release["GHCR + SPDX SBOM + Cosign"]
    Demo["demo.sh: the story on a fresh stack"] -.-> Review
```
