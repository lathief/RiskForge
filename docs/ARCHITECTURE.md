# Architecture

RiskForge is a **modular monolith**: one Go process (Goravel v1.18 with the official Fiber HTTP driver) and one PostgreSQL 18 database. Business capabilities live in separate modules with explicit boundaries, so they can be reasoned about and tested independently without the operational cost of microservices. The full target design is in `SYSTEM_DESIGN.md` sections 5 to 12; this page describes what runs today.

## High-level view

```mermaid
flowchart TD
    LoanApp[Loan Application client] -->|"REST + Bearer JWT"| API
    Staff[Risk analyst / approver / admin / auditor] -->|"REST + Bearer JWT"| API
    Dev[Developer] -->|"/swagger (local only)"| API

    subgraph Process["RiskForge process (Goravel + Fiber driver)"]
        API[HTTP layer: routes, middleware, controllers]
        API --> AUTH[Authentication and RBAC]
        AUTH --> IDENTITY[identity module]
        API --> CATALOG[catalog module]
        API --> DICTIONARY[dictionary module]
        API --> POLICY[policy module - M2, diff RF-021]
        API --> ENGINE[decision + ruleengine + simulation - M3, RF-017]
        API --> APPROVAL[approval module - workflows RF-018, requests RF-019, atomic publish RF-020]
        POLICY --> CATALOG
        POLICY --> DICTIONARY
        ENGINE --> POLICY
        ENGINE --> DICTIONARY
        APPROVAL --> POLICY
        APPROVAL --> CATALOG
        APPROVAL --> IDENTITY
        APPROVAL --> AUDIT[audit module - event log RF-020, search RF-022]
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
| `identity` | Users, roles, approval scopes (`user_approval_scopes`), permission matrix, login | Implemented (RF-003, approval scopes in RF-019) | `app/modules/identity` |
| `catalog` | Credit products (`KTA_DEMO`, ...) | Implemented (RF-004) | `app/modules/catalog` |
| `dictionary` | Input variables and derived features: typed definitions, append-only versions, one schema version | Implemented (RF-005), with the feature builder `BuildFeatures` for derived values (RF-011) | `app/modules/dictionary` |
| `policy` | Policy packages and versioned drafts with frozen, checksummed snapshots | Implemented (RF-006), with RAC rules (RF-007), scorecard (RF-008), decision matrix (RF-009), and test cases with full validation (RF-010); the test cases are executed through the decision pipeline, with the evaluator `CompilePolicy` (RF-013) | `app/modules/policy` |
| `ruleengine` | Pure RAC expression checking (`Analyze`: syntax, allowed subset of the `expr` language, known variables, boolean result) and RAC compilation/evaluation (`CompileRules`, `Evaluate`). Scorecard and decision matrix evaluation live in `app/modules/policy/domain`. | Checking (RF-007) and RAC evaluation (RF-012) implemented | `app/modules/ruleengine` |
| `decision` | Decision API: resolves the active policy, evaluates an application, returns the decision with its trace | `POST /decisions/evaluate` (RF-014) with durable runs, traces, and idempotency, and `GET /decisions/{id}` (RF-015) implemented, with the compiled policy cache (RF-016) | `app/modules/decision` |
| `simulation` | Policy simulator: evaluates one applicant against any version with the Decision API's evaluation core (`decision/infrastructure.NewEvaluablePolicy`) and stores nothing. No tables. | `POST /policy-versions/{version_id}/simulate` implemented (RF-017) | `app/modules/simulation` |
| `approval` | Approval workflow configuration (one workflow per product and policy scope, append-only versions of sequential steps with role, scope, quorum) and approval requests: submit opens a request pinned to the policy checksum and workflow version; the state machine records approver actions on the active step. Calls the policy module through a port. | Workflow configuration (RF-018) and state machine (RF-019) implemented, schema `approval`: `workflow_definitions`, `workflow_versions`, `workflow_steps`, `requests`, `actions`; the last approval publishes the version in the same transaction (RF-020); the review endpoint returns the policy diff (RF-021) | `app/modules/approval` |
| `audit` | Append-only domain event log (`audit.events`): who, when, action, entity, identifiers only | Event log written in the same transaction as the change: publication (RF-020, `POLICY_VERSION_PUBLISHED`) and workflow configuration (`APPROVAL_WORKFLOW_CREATED`, `APPROVAL_WORKFLOW_VERSION_CREATED`, M4 review), and the approval history (`APPROVAL_REQUEST_OPENED`, `APPROVAL_ACTION_RECORDED`, `APPROVAL_REQUEST_CLOSED`, RF-022); `GET /audit/events` searches it, and `GET /audit/decisions` lists stored decisions through the decision module (RF-022) | `app/modules/audit` |
| `platform` | Transaction manager, query logging, structured logs, metrics registry (`GET /metrics`), token bucket rate limiter, shutdown drain (`lifecycle`, with `main healthcheck`) | Implemented (metrics and rate limit in RF-023, drain in OPS-03) | `app/platform` |

Each PostgreSQL schema belongs to one module (`identity`, `catalog`, `dictionary`, `policy`, `approval`, `decision`, `audit`), and only that module writes to it. Cross-module calls go through application interfaces, with one exception: some read-only queries join another module's table for display or filtering (`catalog.products` in the policy and approval repositories, the policy tables in the decision history, `identity.users` in the audit search, and the approval triggers that read `policy.policy_versions`).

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
- `routes/api.go` is the only place that constructs concrete adapters and wires them into services for the HTTP API; the seeders in `database/seeders/` build their own repositories.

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
    AUTHN->>DB: load user, roles and approval scopes (one query)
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
| No or invalid token | `401 UNAUTHENTICATED` from `Authenticate` (roles are re-read from the database on every request, so a disabled user is rejected immediately). |
| Missing permission | `403 FORBIDDEN` from `RequirePermission`. Without `Authenticate` in front it fails closed with `401`. |
| Invalid input | `422 INPUT_VALIDATION_ERROR` with per-field `details`. |
| Unknown route (any method) | `404 ROUTE_NOT_FOUND` from the fallback handler. |
| Panic | `500 INTERNAL_ERROR`; `middleware.Recover` writes the stack trace to `error.log` without headers or body. |
| Login while bcrypt slots are full | `503 SERVICE_BUSY` with `Retry-After` (ADR 0003). |
| More than `HTTP_MAX_IN_FLIGHT` requests in flight (default 64) | `503 SERVICE_BUSY` with `Retry-After: 1` from `InFlightLimit`, at once, logged and counted in `riskforge_requests_shed_total`; `/health/*` is never refused (ADR 0028). |
| A rate limit used up (login, evaluate, analysis routes) | `429 RATE_LIMITED` with `Retry-After` from `RateLimit` (ADR 0024). |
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
| Correlation | `X-Request-ID` echoed or generated, carried into every log type | `middleware/request_id.go` |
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

Every developer, agent, or test run uses its own Compose project name (`rf-dev`, `rf-test-<ticket>`), so networks and database volumes never collide; `compose.yaml` runs as the host `UID:GID` with `cap_drop: [ALL]` and no `CAP_DAC_OVERRIDE`. The release image (`Dockerfile`) is a static binary on `gcr.io/distroless/static-debian12:nonroot` (`USER 65532:65532`) with no shell or OS package manager, streaming both structured and framework logs as JSON to `stdout` (`LOG_FILES=false`), without `.env`, docs assets, or the API spec. At shutdown, `DrainRunner` (`-100`) flips `/health/ready` to `503`, the HTTP server (`0`) finishes in-flight requests, and `DBShutdownRunner` (`+50`) closes the `*sql.DB` pool cleanly ([ADR 0031](adr/0031-phase-2-hardening-and-performance.md)).
## From a change to a verified release
Every check is a script (plus `golangci-lint` with `.golangci.yml`), and the CI workflow and your machine run the same gates (`./scripts/ci.sh`, [CI.md](CI.md)). Each gate that needs a database creates its own Compose project and removes only that project. Tagged releases (`v*.*.*`) publish the distroless image to GHCR with an SPDX SBOM and keyless Cosign signature (`.github/workflows/release.yml`).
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
