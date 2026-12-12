# RiskForge — System Design

> **Project type:** Personal portfolio / Backend Engineering  
> **Document status:** Design specification v1.5. Milestones 1 to 5, operational hardening OPS-01 to OPS-06 (PR #17), Phase 1 polish (PR #24/#25), Phase 2 hardening & performance (PR #26, ADR 0031), and Phase 3 differentiator features (PR #27, ADR 0032, released as `v1.0.0`) are merged into `main`. The status of each milestone/phase is in `README.md` (Roadmap). Remaining open findings are in `docs/BACKLOG.md`.  
> **Updated:** 12 December 2026  
> **Primary language:** English (translated from the Indonesian original in DOC-002)  
> **Core stack:** Go 1.26.x · Goravel v1.18 (Fiber HTTP driver) · PostgreSQL 18.x · Modular Monolith · REST API · OpenAPI 3.1 · Swagger UI · Postman Collection · Docker Compose  
> **Implementation principle:** Finish one working, tested vertical slice before adding new features.
> **How to read this:** this document has been written in stages since M1. Sections that mention a specific branch or number of operations record the state at the time the section was written. The current state is defined by the code, `api/openapi/openapi.yaml`, and the evidence in `docs/VERIFICATION.md`. The project is developed with the help of an AI coding assistant under the rules in Section 0: every ticket has acceptance criteria, tests, review, and verification evidence before it is merged.

---

## 0. How to Use This Document

This document is the **single source of truth for the scope, design, and behavior of the RiskForge MVP**, including the decision to use the **Goravel + Fiber** framework. It is *not* a collection of source code and not an internal blueprint of IDX Partners. RiskForge is an independent project inspired by common credit decision engine patterns and by early discussions about a credit decision platform.

**Recommended workflow when working with an AI coding assistant:**

1. Give this document to the AI as project context. Ask it to read the **scope, invariants, and milestones** first.
2. Make sure the isolated environment is available as described in [Section 5.5 — Docker Compose for agents](#55-docker-compose-for-agent-isolation). The agent runs Go, migrations, and tests **inside a container**, not on the host.
3. If a ticket creates, changes, or deletes an HTTP endpoint, make an **API-first change**: update `api/openapi/openapi.yaml`, check Swagger UI, **regenerate the Postman Collection**, and commit the result **in the same PR**, following [Section 5.6](#56-swagger-ui-openapi-and-postman-collection).
4. Pick **one ticket** from the [Implementation Backlog](#18-implementation-backlog). Do not ask the AI to build the whole application at once.
5. Before the AI writes code, ask for a summary of file changes, a short design, dependencies, risks, and test cases.
6. Implement the smallest possible change until one acceptance criterion is done.
7. Run formatting, linting, unit/integration tests, and migration review before merge.
8. Update the backlog checklist and the Architecture Decision Records (ADR) when a design decision changes.

**Framework boundary:** if the AI writes a plain Fiber application example, uses an ORM model as a domain entity, or bypasses the controller/service/repository boundary, review must reject the change.

**Priority when rules conflict:** (1) security/data integrity, (2) domain invariants, (3) ticket acceptance criteria, (4) design simplicity, (5) library preference.

### 0.1 Documentation map (DOC-001)

| Document | Role | Follows |
|---|---|---|
| `SYSTEM_DESIGN.md` (this document) | **Design specification**: scope, invariants, target design, backlog. | Design decisions (changed through ADRs). |
| `docs/*.md` | **Practical guides**: getting started, architecture, domain, API examples, testing, decision engine. Parts that are not yet implemented are marked *Planned* with their ticket. | The actual implementation and its tests. |
| `docs/adr/` | The reasons and consequences of each technical decision. | Decisions already made. |
| `docs/BACKLOG.md` (formerly `POST_M5_BACKLOG.md` and `POST_M5_BACKLOG_M4.md`) | Review findings (security, reliability, design, tooling) that are not yet fixed and are worked on after M5. | Review results per milestone. |
| `docs/DEVELOPMENT.md` | The exact commands and conventions for developers and AI agents. | The actual tooling. |
| `api/openapi/openapi.yaml` | The HTTP contract (single source for Swagger UI and Postman). | The live endpoints. |

Rule to avoid two conflicting sources: `docs/` does not repeat the specification. It summarizes and refers to sections of this document. If `docs/` and the code differ, the code and its tests are correct and `docs/` is fixed in the same PR. Every ticket that changes behavior described in a guide must update that guide, `README.md`, and the related section of this document. The index of guides and the description of each repository folder are in `docs/README.md`.

### What the AI must not do unless asked

- Change the architecture to microservices or replace the Goravel/Fiber framework without an ADR and approval.
- Install Go/PostgreSQL on the host as a shortcut, test against the `rf-dev` database, use the same Compose project name for parallel agents, or run `docker compose down -v` without confirming the scope of the project.
- Mount the Docker socket, use `privileged`, use `host network`, or make Docker volumes/networks `external` for MVP development.
- Introduce Redis, Kafka, Kubernetes, Elasticsearch, MongoDB, or cloud services to solve a problem that PostgreSQL and Go can handle.
- Create a standalone `fiber.App`/Fiber bootstrap parallel to Goravel. Fiber must go through the official Goravel HTTP driver.
- Import Goravel/Fiber facades or the HTTP context into the `ruleengine` domain and business entities.
- Hardcode credit requirements in source code.
- Bypass approval to activate a policy.
- Delete audit history, edit a locked policy version, or show sensitive data in logs.
- Add features outside the ticket without explicit approval.
- Invent real SLIK/OJK API integrations, credit bureau integrations, or real debtor data.
- Add, change, or delete an HTTP endpoint without updating OpenAPI 3.1, testing Swagger UI access (when its tooling is available), regenerating the Postman Collection, and verifying operationId coverage in the same PR. Do not edit the generated Postman output by hand.

---

## 1. Executive Summary

**RiskForge** is a **Goravel (Go) based backend platform with the Fiber HTTP driver** for creating, managing, testing, approving, and executing credit decision policies dynamically. External applications such as a Loan Application send application data. RiskForge evaluates the **Risk Acceptance Criteria (RAC)**, calculates the **Scorecard**, maps the score with the **Decision Matrix**, and returns the decision and an audit trail.

Rule changes go through **policy draft → simulation → parameterized multi-level approval → publish**. The risk team can update a policy without changing the application source code, while historical decisions remain traceable to the policy version that was used.

### Portfolio goals

Show the skills of a Backend Engineer through:

- Modular monolith design with clear domain boundaries.
- Domain modeling and relational data design.
- Deterministic dynamic rule evaluation.
- Transactions, locking, concurrency, and idempotency.
- State machine & parameterized approval workflow.
- Security, observability, automated tests, and documentation.

### MVP success

A **Risk Analyst** can create a policy for a synthetic credit product, test sample applications, submit it for approval, and publish the policy after all approvers agree. A **Loan Application Simulator** can call the decision API and receive an `APPROVE`, `REFER`, or `REJECT` response that is traceable to the policy version and decision trace.

---

## 2. Product Scope

### 2.1 In scope — MVP (P0)

| ID | Feature | Expected result |
|---|---|---|
| F01 | Authentication & RBAC | Admin, Risk Analyst, Approver, Auditor, and API Consumer have different access rights. |
| F02 | Product Catalog | Create and manage credit products, without hardcoded product codes. |
| F03 | Data Dictionary & Feature Builder | Variable definitions, data type validation, and basic derived variables such as DSR. |
| F04 | Policy/Rule Management | Draft, clone, RAC, scorecard bins, decision matrix, configuration validation. |
| F05 | RAC Engine | Evaluation of hard reject and refer rules with reason codes. |
| F06 | Scorecard Engine | Produces the total score and the breakdown by characteristic. |
| F07 | Decision Matrix | Produces the grade and decision based on score ranges. |
| F08 | Parameterized Multi-Level Approval | Maker-checker, dynamic tiers, role checks, quorum, locking, publishing. |
| F09 | Policy Simulator | Evaluates a draft without changing the active policy or production transactions. |
| F10 | Decision History & Audit | Persistence of decisions, traces, policy versions, and change history. |

### 2.2 Mandatory technical capabilities for the MVP

- REST API using the Goravel router + Fiber HTTP driver, **OpenAPI 3.1 as the single source of truth**, interactive Swagger UI, and a **Postman Collection regenerated on every endpoint change**.
- Goravel/Artisan database migrations on PostgreSQL, with sensible constraints and indexes.
- Idempotent decision evaluation.
- Explicit error taxonomy (a business decision is not the same as a technical failure).
- Unit tests, integration tests with PostgreSQL, race tests, and CI.
- Structured logging, request/correlation ID, health check, basic metrics.
- Docker Compose to run the API and PostgreSQL locally **with an isolated project namespace per agent/test session, separate volumes, and a database without a host port**, and with test/migration commands run only inside containers.
- Synthetic seed data and a complete demo scenario.

### 2.3 Out of scope — v1.0

- Drag-and-drop UI, DAG orchestration, and a visual policy builder.
- ML scoring, real credit bureau/SLIK/Dukcapil integration, KYC/AML.
- Multi-tenant SaaS, multi-region deployment, microservices.
- Advanced champion-challenger, production batch backtesting, real-time streaming.
- A complete Loan Application system (online origination), loan servicing, collection, or core banking.
- Complex pricing/limit calculation. You may add **static configuration output** in the matrix as a demonstration, but not a full pricing engine.

**Scope principle:** implement one demonstration product, `KTA_DEMO`, first. The design supports adding other products through configuration, without having to build mortgages, leasing, or every type of credit right away.

---

## 3. Assumptions & Initial Decisions

| Area | MVP decision | Reason |
|---|---|---|
| Organization | Single-institution demo | Multi-tenant isolation needs extra complexity. |
| Deployment | One deployable Goravel API (single process) | Consistent with a modular monolith. |
| Agent runtime | Docker Compose v2: Go `api` + PostgreSQL `db` | Isolates network, volumes, processes, and dependencies from the host. Tests run under a separate project name. |
| Go framework | Goravel v1.18, full framework scaffold | Uses the structure, service container, routing, middleware, migrations, and testing of Goravel. |
| HTTP driver | Fiber through `github.com/goravel/fiber` | Use the official Goravel driver, not a separate Fiber application. |
| DB | One PostgreSQL 18.x | Strong transactions, constraints, relational data, JSONB for snapshots. |
| DB access | `github.com/goravel/postgres` + Goravel DB/Query Builder; selective ORM | Native Goravel integration for CRUD and transactions. Explicit SQL for complex operations, without tying the domain to the ORM. |
| Schema migrations | Goravel Artisan migrations in `database/migrations/` | Keep following the standard framework lifecycle and structure. |
| Rule DSL | `expr-lang/expr` | Fits Go expressions. Compilation happens before a policy becomes active. |
| API | Goravel routing + Fiber driver + REST/JSON + OpenAPI 3.1 | `api/openapi/openapi.yaml` is the main contract. HTTP handlers use the Goravel contracts and do not expose Fiber to the domain. |
| API developer experience | Swagger UI + Postman Collection v2.1 (generated) | Interactive documentation and the request collection must always match the contract/routes, without a new server. |
| Cache | Compiled policy cache in application memory | No Redis needed. The key is based on the immutable policy version. |
| Authentication | Identity module on top of Goravel Auth/Hash or a tested custom auth contract | Use framework capabilities only as needed. Role + scope are still enforced server-side. |
| Async events | Not needed for the critical MVP flow | Core consistency is handled synchronously inside a PostgreSQL transaction. |
| Admin UI | Not built at first | Swagger UI is a documentation page for API developers, **not** an admin policy builder. |
| Financial precision | PostgreSQL `NUMERIC` and decimal representation in the Go domain | Avoids floating point rounding errors. |

> **Pin versions:** When creating the repository, pin compatible versions of the Goravel framework, the `goravel/fiber` package, `goravel/postgres`, Go, and PostgreSQL in `go.mod`, the Docker images, and CI. The target follows the Goravel v1.18 documentation and Go 1.26.x (see docs/adr/0029-go-1-26-and-module-path.md, which supersedes docs/adr/0001-go-version.md) / PostgreSQL 18.x. Validate actual compatibility with `go mod tidy`, build, and integration tests. Do not assume that `@latest` packages are always compatible with each other.

**Deliberately deferred decisions:** UI format, multi-tenant support, real external integrations, advanced policy linting, complex pricing/limit output, and the final production SLA targets. The design of these features does not need to be fixed before the MVP is validated.

### 3.1 Goravel + Fiber integration decisions (mandatory)

- **Use Goravel as the application framework** for bootstrap, dependency wiring, route registration, middleware, validation, database migrations, and the relevant testing facilities.
- **Fiber is the official Goravel HTTP driver**, not a second framework initialized by hand. Use `github.com/goravel/fiber`, choose/set the `fiber` driver in `config/http.go`, and keep the default Goravel configuration for the installed version.
- **PostgreSQL uses the Goravel driver** `github.com/goravel/postgres`. Call it through the DB/query builder/ORM adapter in the infrastructure layer. For transactions that need locking/specific SQL, use the same transaction handle within one boundary. Do not run part of the operations on a separate connection.
- **Goravel facades and `http.Context` live only at the transport/infrastructure/composition boundary.** Domain entities, the rule compiler, the rule evaluator, and the approval state machine must be framework-agnostic.
- **The standard Goravel folders are kept.** Do not replace the main bootstrap with `cmd/riskforge-api`, and do not move migrations to `db/migrations` just to follow a generic Go template.
- **MVP default:** choose the full Goravel scaffold, not Goravel Lite, so framework modules do not have to be assembled one by one. Framework features that are not used do not need to be enabled.
- **Implementation documentation:** when the API differs between Goravel releases, follow the documentation and package source of the version actually pinned in the repository. Do not guess function signatures.

**Planned bootstrap (a guide, not commands that have already been executed):**

1. Create the project with the official Goravel installer. Choose the Fiber HTTP driver if it is offered.
2. If the scaffold uses Gin by default, install `github.com/goravel/fiber` with the Goravel package installer mechanism and change the default driver in `config/http.go` to `fiber`.
3. Install `github.com/goravel/postgres` and configure the PostgreSQL connection in `config/database.go`.
4. Verify server boot, API routes, request ID middleware, the database connection, and Artisan migrate with the pinned package versions.

**Technical references:** [Goravel Installation](https://www.goravel.dev/getting-started/installation), [Goravel Routing](https://www.goravel.dev/the-basics/routing.html), [goravel/fiber](https://github.com/goravel/fiber), [goravel/postgres](https://github.com/goravel/postgres).

---

## 4. Users, Roles & Use Cases

| Role | Main actions | Important restrictions |
|---|---|---|
| `ADMIN` | Manage users/roles, product metadata, approval workflow configuration | Is not automatically allowed to bypass policy approval. |
| `RISK_ANALYST` | Create/clone/edit drafts, simulate, submit for approval | Must not approve their own submission. |
| `RISK_APPROVER` | Review the diff, approve/reject according to tier & scope | Must not edit a draft that is under review. |
| `AUDITOR` | Read-only decision trace, policy history, approval history | Cannot create/change policies. |
| `API_CONSUMER` | Calls decision evaluation for authorized products (JWT user or scoped `X-API-Key` client) | Cannot modify policies or approvals. |
| `METRICS_SCRAPER` | Reads `GET /metrics` (`metrics:read` only, added in Phase 2 / ADR 0031) | Least-privilege Prometheus scrape role; no business API access. |

**Use cases:**

1. The analyst creates a new draft policy based on the active policy.
2. The analyst edits the RAC, scorecard bins, and decision matrix.
3. The system rejects expressions with the wrong type, overlapping bins, matrix gaps, or rules without a reason code.
4. The analyst runs a simulation without affecting production traffic.
5. The analyst submits the draft for tiered approval.
6. The approver sees the policy changes compared with the active version and decides to approve/reject.
7. The final approval triggers the atomic publication of the new version.
8. The Loan Application sends an application with an `Idempotency-Key` and receives the decision result.
9. The auditor searches for the evaluation result together with the synthetic input, the applied policy version, and the rule trace.

---

## 5. High-Level Architecture

```mermaid
flowchart TB
  LoanApp[Loan Application Simulator / API Consumer]
  ADMIN[Risk Analyst / Approver / Admin]
  API[Goravel Router / Fiber HTTP Driver / Auth Middleware]
  subgraph APP[RiskForge - Single Goravel Modular Monolith]
    direction TB
    subgraph CONTROL[Control Plane]
      CATALOG[Product Catalog]
      DICT[Data Dictionary]
      POLICY[Policy Management]
      APPROVAL[Approval Workflow]
      SIM[Policy Simulator]
    end
    subgraph EXEC[Execution Plane]
      ORCH[Decision Orchestrator]
      FEATURES[Feature Builder]
      RAC[RAC Evaluator]
      SCORE[Scorecard Evaluator]
      MATRIX[Decision Matrix]
      TRACE[Decision Audit]
    end
    SHARED[Goravel Bootstrap / Providers / DB / Observability]
  end
  DB[(PostgreSQL 18 via Goravel Postgres Driver)]
  LoanApp --> API
  ADMIN --> API
  API --> CONTROL
  API --> ORCH
  POLICY --> DB
  APPROVAL --> DB
  SIM --> FEATURES
  SIM --> RAC
  SIM --> SCORE
  SIM --> MATRIX
  ORCH --> FEATURES --> RAC --> SCORE --> MATRIX --> TRACE
  ORCH --> DB
  TRACE --> DB
  SHARED --> DB
```

### 5.1 Modular Monolith principles

1. **One process, one deployment** for the Goravel API with the Fiber HTTP driver. *Background goroutines* inside the process are allowed only for controlled, non-critical tasks.
2. Each module has its own models, use cases, repository interfaces, and data ownership.
3. Cross-module interactions use exported application interfaces, not imports of another module's internal repository.
4. There must be no circular dependencies.
5. `ruleengine` is a **pure/domain component**: it receives typed facts + a compiled policy and produces a result without access to Goravel/Fiber/HTTP/SQL.
6. `decision` handles orchestration and the transaction boundary. `policy` manages the lifecycle. `approval` manages the right to decide on changes.
7. Shared infrastructure is only for cross-cutting concerns. Do not create a `common` package that holds random business logic.
8. Goravel controllers/requests/middleware only map transport to an application use case. Do not put scoring/approval business logic in controllers.
9. The service provider/composition root is responsible for wiring repositories and use cases. Constructor injection is clearer than calling facades from every module.

### 5.2 Modules and dependencies

| Module | Owns | Depends on |
|---|---|---|
| `identity` | user, credential, roles, API clients | auth/hash adapters from Goravel; framework-free domain |
| `catalog` | products & product status | identity (authorization contract) |
| `dictionary` | variable definitions, feature formulas | catalog |
| `policy` | packages, versions, RAC, scorecard, matrix | catalog, dictionary |
| `ruleengine` | compile, validate, evaluate | **no database dependencies** |
| `simulation` | draft evaluations, sample expected results | policy, dictionary, ruleengine |
| `approval` | workflow templates/versions, requests, actions | identity, policy via application contracts |
| `decision` | request, resolved version, evaluation, result, idempotency | catalog, dictionary, policy, ruleengine |
| `audit` | append-only domain events & decision trace access | decision/policy/approval events |

**Goravel mapping:** `routes/` and `app/http/controllers` = transport. `app/modules/*/application` = use cases. `app/modules/*/domain` = pure business logic. `app/modules/*/infrastructure` = Goravel/Postgres adapters. `bootstrap/` (providers, global middleware, migrations, seeders) and `routes/api.go` (composition root: wiring of repositories and use cases) = dependency composition.

### 5.3 Suggested repository layout — following Goravel

```text
riskforge/
├── main.go                        # standard Goravel entrypoint
├── artisan                        # Goravel Artisan CLI
├── bootstrap/                     # framework bootstrap, route/provider registration
│   ├── app.go
│   └── providers.go               # as generated by the installed scaffold version
├── config/
│   ├── http.go                    # default HTTP driver = fiber
│   └── database.go                # PostgreSQL connection
├── routes/
│   └── api.go                     # route mapping only; registered via bootstrap
├── app/
│   ├── http/
│   │   ├── controllers/           # thin HTTP adapters -> use cases
│   │   ├── middleware/            # auth/RBAC, request ID, security
│   │   └── requests/              # transport input validation/DTOs
│   ├── modules/                   # domain modules: isolated logical boundaries
│   │   ├── identity/              # domain, application, infrastructure
│   │   ├── catalog/
│   │   ├── dictionary/
│   │   ├── policy/
│   │   ├── ruleengine/            # pure evaluator, no framework coupling
│   │   ├── simulation/
│   │   ├── approval/
│   │   ├── decision/
│   │   └── audit/
│   ├── providers/                 # app-level service wiring (as needed)
│   └── models/                    # optional persistence-only Goravel ORM models
├── database/
│   ├── migrations/                # Goravel Artisan versioned migrations
│   └── seeders/                   # synthetic seed fixtures
├── api/
│   ├── openapi/
│   │   └── openapi.yaml           # Existing: OpenAPI 3.1 single source of truth
│   └── postman/                   # DX-001 (implemented): generated, do not edit by hand
│       ├── RiskForge.postman_collection.json    # Generated from OpenAPI; commit
│       └── RiskForge.local.postman_environment.json # Template non-secret; optional
├── tests/                          # framework/integration/E2E tests
├── docs/                         # DOC-001: practical guides that follow the code (see 0.1)
│   ├── README.md                   # index + repository layout explanation
│   ├── GETTING_STARTED.md, ARCHITECTURE.md, DOMAIN_GUIDE.md, API_EXAMPLES.md
│   ├── TESTING.md, DECISION_ENGINE.md, SCRIPTS.md, VERIFICATION.md
│   ├── adr/                        # Architecture Decision Records
│   └── (planned) SECURITY, DATABASE, DEMO_SCENARIOS, OBSERVABILITY, TRADEOFFS
├── compose.yaml                    # Dev & agent runtime: api + db, per-project isolation
├── scripts/
│   ├── init-dev-env.sh           # Generate untracked local secrets
│   ├── generate-postman.sh         # DX-001: deterministic one-shot generator (--check)
│   ├── postman/normalize.js        # DX-001: normalization step used by the generator
│   ├── postman/package*.json       # DX-001: pinned generator/Newman tools (npm ci)
│   ├── smoke-postman.sh            # DX-001: runs the collection against a running stack
│   └── update-swagger-ui.sh        # DX-001: vendors pinned, integrity-checked swagger-ui-dist
├── .env.dev.example              # Template non-secret; .env.dev generated/ignored
├── docs/DEVELOPMENT.md                # Commands for dev/test agent sessions
├── deployments/local/             # Future deployment artefacts (optional)
├── .github/workflows/
├── .env.example
├── go.mod
└── README.md
```

**Important:** This is the target structure **based on the directories of the Goravel v1.18 scaffold**. Do not delete or replace the default bootstrap and provider files just to make the tree look like the example. The names/paths created by the actual installer are the final reference. Create modules step by step, not all empty folders at once. The files under `api/postman/`, the generator scripts, and Swagger UI (`public/swagger/`) already exist on the `fix/M1-hardening` branch (DX-001). The tree above is an initial suggestion: some folders in it are not needed yet (`app/http/requests/`, `app/providers/`, `app/models/`, `deployments/local/`), while the actual layout also contains `app/platform/`, `app/preflight/`, `app/support/`, `app/facades/`, and `public/swagger/`. **The reference for the actual layout is the "Repository layout" section of `docs/README.md`.**

### 5.4 Framework boundary & dependency direction

```mermaid
flowchart LR
  HTTP[Goravel Routes / Fiber Driver] --> HANDLER[Thin Controller + Request DTO]
  HANDLER --> APP[Application Use Case]
  APP --> DOMAIN[Domain Model / Pure Rule Engine]
  APP --> PORT[Repository Port]
  PG[Goravel Postgres DB / Query Builder] --> ADAPTER[Repository Adapter]
  ADAPTER --> PORT
  PROVIDER[Goravel Bootstrap + Service Providers] -.wires.-> HANDLER
  PROVIDER -.wires.-> ADAPTER
```

- A controller receives `Goravel contracts/http.Context`, validates the transport input, and builds the response. **Do not pass the Fiber context or a framework request object** to the domain/application layer.
- Application use cases depend on small interfaces (`PolicyRepository`, `DecisionRepository`, `TransactionManager`, and so on). Infrastructure adapters implement them using Goravel database access.
- Use framework middleware for authentication, authorization, correlation ID, and request size/rate limits. Verify the middleware coverage against the Fiber driver with HTTP integration tests.
- Avoid Goravel facades in pure domain code. Simulation and live evaluation must call the same engine.
- Unit tests of the pure domain run without the Goravel bootstrap. HTTP integration tests run the real Goravel + Fiber stack.

### 5.5 Docker Compose for agent isolation

**Purpose:** so that an AI coding agent can run Goravel + Fiber, PostgreSQL migrations, and the test suite in an environment that is **reproducible and separate** from the host Go/PostgreSQL. This is a development/test baseline, **not a production deployment file**. This section was added in v1.2 as a new requirement. The business features stay the same.

**Only two components are active:** `api` (a Go container that runs the single Goravel/Fiber backend) and `db` (PostgreSQL 18). There are no extra microservices. Docker Compose creates an isolated network and volumes based on `-p <project-name>`. The application source is bind-mounted so the coding agent can change the code and test it right away. PostgreSQL is not exposed on a host port. The API is bound only to the loopback `127.0.0.1`. The presence of the Compose file **does not make the application run by itself until the Goravel scaffold and driver are set up**. <https://docs.docker.com/compose/how-tos/project-name/>

**Files that must exist in the repository root after bootstrap:** `compose.yaml`, `.env.dev.example`, `scripts/init-dev-env.sh`, `docs/DEVELOPMENT.md`, and the `.env` of the Goravel scaffold. The agent must read the instructions in the runbook before using Docker. `.env` and `.env.dev` **must be in `.gitignore`** and must not be committed.

#### 5.5.1 The `compose.yaml` file (agent/dev baseline)

> **Note:** the listing below is the initial design baseline. The actual `compose.yaml` has evolved. The `api` container runs `go build` and then `exec`s the binary (so SIGTERM reaches the application and `lifetime.log` records `stopped`), with `stop_grace_period: 15s`. `JWT_SECRET` is required. `DEMO_USER_PASSWORD`, `DOCS_ENABLED`, and the limit variables (`HTTP_MAX_IN_FLIGHT`, `HTTP_PROXY_HEADER`, `HTTP_TRUSTED_PROXIES`, `RATE_LIMIT_ENABLED`, `LOG_FILES`, `LOG_HTTP_BODIES`) are passed through. `go build` uses `-buildvcs=false` (on the CI runner the `.git` directory belongs to another user). The isolation (project name, no database port, `no-new-privileges`, `cap_drop: ALL`) stays the same, with one capability added back: `cap_add: DAC_OVERRIDE`, so that root in the container can create `storage/logs` in a checkout owned by the Linux runner user.

```yaml
# RiskForge developer/agent environment (not a production deployment).
# Start each worktree/session with a UNIQUE Compose project name (-p).
# Keep the original Goravel scaffold and app entrypoint; do not create a second Fiber server.
services:
  api:
    image: ${GO_IMAGE:-golang:1.26-bookworm}
    working_dir: /workspace
    init: true
    command: ["go", "run", "."]
    environment:
      APP_NAME: RiskForge
      APP_ENV: local
      APP_DEBUG: "true"
      APP_HOST: "0.0.0.0"
      APP_PORT: "3000"
      APP_KEY: ${APP_KEY:?Run ./scripts/init-dev-env.sh first}
      DB_CONNECTION: postgres
      DB_HOST: db
      DB_PORT: "5432"
      DB_DATABASE: ${DB_DATABASE:-riskforge}
      DB_USERNAME: ${DB_USERNAME:-riskforge}
      DB_PASSWORD: ${DB_PASSWORD:?Run ./scripts/init-dev-env.sh first}
    volumes:
      - ./:/workspace
      - go_modules:/go/pkg/mod
      - go_build:/root/.cache/go-build
    ports:
      - "127.0.0.1:${RISKFORGE_HOST_PORT:-3000}:3000"
    depends_on:
      db:
        condition: service_healthy
    networks:
      - backend
    security_opt:
      - no-new-privileges:true
    cap_drop:
      - ALL

  db:
    image: ${POSTGRES_IMAGE:-postgres:18}
    environment:
      POSTGRES_DB: ${DB_DATABASE:-riskforge}
      POSTGRES_USER: ${DB_USERNAME:-riskforge}
      POSTGRES_PASSWORD: ${DB_PASSWORD:?Run ./scripts/init-dev-env.sh first}
    volumes:
      # PostgreSQL 18+ uses /var/lib/postgresql, not /var/lib/postgresql/data.
      - postgres_data:/var/lib/postgresql
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U \"$${POSTGRES_USER}\" -d \"$${POSTGRES_DB}\""]
      interval: 5s
      timeout: 3s
      retries: 20
      start_period: 10s
    networks:
      - backend
    # Intentionally no `ports:`: PostgreSQL is reachable only inside this Compose network.
    security_opt:
      - no-new-privileges:true

networks:
  backend:
    driver: bridge

volumes:
  postgres_data:
  go_modules:
  go_build:
```

**Design choices and their limits:**

- The API image uses the Go toolchain so the **agent does not need to install Go on the host**. The commands `go run .`, `go test ./...`, and `./artisan migrate` run from the container. The Fiber driver is still configured through Goravel, **not through a second `fiber.App`**.
- The PostgreSQL 18 image mounts data at `/var/lib/postgresql` (not `/var/lib/postgresql/data` for version 18+). <https://hub.docker.com/_/postgres>
- `depends_on: condition: service_healthy` waits for the DB to be healthy before `api` starts. It does not replace validation of the actual connection or the application's retries. <https://docs.docker.com/compose/how-tos/startup-order/>
- `postgres_data`, `go_modules`, and `go_build` automatically get the Compose project prefix. The project name must be **unique per agent/task**. Do not use `container_name` or an external volume.
- The source bind mount (`./:/workspace`) is writable because the agent's purpose is to change the codebase. So Compose isolates the **runtime, dependencies, and test data**. It does not protect against an untrusted agent.
- The Docker socket is not mounted in the container. Docker Engine must still run on the host. For a security sandbox for an untrusted agent, use a VM or a disposable remote workspace.
- `APP_KEY`, `DB_PASSWORD`, `JWT_SECRET`, and `DEMO_USER_PASSWORD` must be random values in the Git-ignored `.env.dev` file (created by `scripts/init-dev-env.sh`). The sample values in `.env.dev.example` are **not** real credentials. Do not run this with real sensitive data.
- Database connection (OPS-01): `DB_SSLMODE` defaults to `disable` only for `APP_ENV` `local` and `testing`, and to `require` elsewhere. `disable`, `allow`, and `prefer` are rejected at startup outside those two environments. The pool is set with `DB_MAX_OPEN_CONNS` (1 to 90, default 64) and `DB_MAX_IDLE_CONNS`. `DB_STATEMENT_TIMEOUT_MS` (100 to 2900, default 2500) and `DB_IDLE_IN_TRANSACTION_TIMEOUT_MS` are sent together with the connection string and do not apply to `artisan` commands. The full list is in `.env.example`.
- Pin the image tags/digests after the environment has booted and been verified. Make sure the versions in use are compatible with the actual scaffold.

#### 5.5.2 Agent workflow (before a ticket starts)

After the **full Goravel scaffold** is installed, copy the kit files and run from the repository root:

```sh
./scripts/init-dev-env.sh
# Stable project name for personal development
docker compose -p rf-dev --env-file .env.dev config --quiet
docker compose -p rf-dev --env-file .env.dev up -d
# Once migrations are available
docker compose -p rf-dev --env-file .env.dev exec -T api ./artisan migrate
# Once RF-001 has created the health endpoint
curl -fsS http://127.0.0.1:3000/health/live
```

For an **isolated test** that does not touch the development database, use a unique project name and do not run a permanent API container:

```sh
docker compose -p rf-test-rf012 --env-file .env.dev up -d db
docker compose -p rf-test-rf012 --env-file .env.dev run --rm --no-deps api ./artisan migrate
docker compose -p rf-test-rf012 --env-file .env.dev run --rm --no-deps -e HASH_BCRYPT_ROUNDS=4 api go test -race -count=1 ./...
# Remove ONLY the database, network, and cache that belong to rf-test-rf012
docker compose -p rf-test-rf012 --env-file .env.dev down -v --remove-orphans
```

**Mandatory:** `rf-dev` and `rf-test-rf012` are different environments. Use other names for other agents/tests. The `down -v` command is destructive and must not be run without an explicit project scope. If several APIs are started at the same time, set a different `RISKFORGE_HOST_PORT` in each session, or run only one-off tests without publishing a port.

#### 5.5.3 Isolation acceptance criteria

Status: all criteria were verified during RF-001/RF-002 (evidence in `docs/VERIFICATION.md`).

- [x] Compose is valid with `docker compose -p rf-dev --env-file .env.dev config --quiet`.
- [x] The Goravel/Fiber API boots successfully and the `/health/live` endpoint is reachable on `127.0.0.1`.
- [x] The PostgreSQL healthcheck passes. No PostgreSQL port is published on the host.
- [x] `./artisan migrate` and `go test ./...` run from the Go container and do not rely on the host Go or PostgreSQL.
- [x] Two different projects produce separate networks and DB volumes.
- [x] Cleaning up `rf-test-*` does not affect the data of `rf-dev`.
- [x] The agent does not mount the Docker socket, use privileged mode, or bypass domain boundaries.

**Latest status (17 November 2026):** RF-001..RF-004 are merged into `main`. `docs/VERIFICATION.md` records the container, migration, and isolated test verification. This note is **not** a claim of independent re-testing. The `api + db` baseline is kept when adding Swagger/Postman. The generator tooling runs as a *one-off container*, not as a third service.


### 5.6 Swagger UI, OpenAPI, and Postman Collection

> **DX-001 implementation status (17 November 2026, branch `fix/M1-hardening`):** done. `GET /swagger`, `GET /swagger/assets/{file}`, and `GET /openapi.yaml` are active when `DOCS_ENABLED=true` (startup rejects this value outside `local`/`testing`). Swagger UI `swagger-ui-dist` **5.35.0** is vendored into `public/swagger/vendor`. The generator `scripts/generate-postman.sh` uses `openapi-to-postmanv2` **6.3.3** + `js-yaml` 4.1.0 and produces a v2.1 collection with **8 requests** that are byte-identical between runs (`--check`). Parity of `(METHOD, path)` between the registered routes, the spec, and the collection is tested in `tests/feature/api_contract_test.go`. Decisions and limits: `docs/adr/0005-swagger-ui-and-generated-postman.md`. Small deviations from the plan below: `/swagger` is served directly (without a redirect to `/swagger/`, because the non-strict Fiber router treats both as the same), and the assets are at `/swagger/assets/{file}` with a whitelist of three files.

**Mandatory decision starting after Milestone 1:** the HTTP API documentation must always stay in sync with the implementation. The **single source of truth** is OpenAPI **3.1** in `api/openapi/openapi.yaml` (the file **already exists** on the `main` branch since RF-004). Swagger UI reads that file. The Postman Collection is **generated from the same file** and is not rewritten by hand. This change is a *developer experience requirement*. It does not change the number of active services: **still `api` + `db`**.

**M1 snapshot confirmed in the repository** (`main` commit `07e9ebea`): 8 HTTP operations: `GET /health/live`, `GET /health/ready`, `POST /api/v1/auth/login`, `GET /api/v1/auth/me`, `GET /api/v1/products`, `POST /api/v1/products`, `GET /api/v1/products/{code}`, and `PATCH /api/v1/products/{code}`. The entries in Section 13 that are not yet implemented are **plans**. They must not be treated as live endpoints or be added to the spec automatically. The tooling routes `/swagger`, `/openapi.yaml`, and the Swagger assets are not part of the API domain and are deliberately **excluded** from the eight-request Postman baseline. This exclusion must be recorded in the parity checker.

#### 5.6.1 Swagger UI (DX-001, implemented)

- **Documentation page:** `GET /swagger` (may redirect to `/swagger/` for relative assets) renders the interactive Swagger UI. **Raw contract:** `GET /openapi.yaml` serves the exact content of `api/openapi/openapi.yaml` with the appropriate YAML Content-Type. These two documentation routes live in the **same Goravel + Fiber app**, not in a separate web process/container.
- Use a **Swagger UI 5.x** distribution that supports OpenAPI 3.1, and **pin** the asset/dependency version after verification. Prefer local/bundled assets for offline access in Docker. Do not build a standalone Fiber application or guess the Goravel route handler API. Implementation: the assets are in `public/swagger/`, and `.dockerignore` excludes `public/swagger` and `api/`, so the Swagger files and `openapi.yaml` **never** enter the release image.
- **Security:** the documentation and spec are active explicitly in `local`/`testing` (for example `DOCS_ENABLED=true`). They are off by default in production, or protected with proper authentication if they must be enabled. The Swagger page may provide an *Authorize* button for synthetic JWTs. Do not embed demo tokens, passwords, JWT secrets, or credentials in the spec, HTML, or static assets.
- Test through an HTTP integration test: `GET /swagger` returns a page that loads Swagger UI. `GET /openapi.yaml` returns a valid OpenAPI 3.1 document. The page reads the existing endpoints. Business routes are still enforced by the auth/permission middleware (`401`/`403` must not be bypassed by Swagger).

#### 5.6.2 Postman Collection — mandatory on every endpoint change

- **Versioned output:** `api/postman/RiskForge.postman_collection.json` (Postman Collection **v2.1** format, importable). Create one *request item* for every **HTTP method + path** combination in OpenAPI, including health, auth, product, and all M2–M5 endpoints that will be added later. Folders follow the OpenAPI `tags`. Request names come from a stable `operationId`/summary.
- **Environment template:** `api/postman/RiskForge.local.postman_environment.json` (or an equivalent documentation template) may contain `baseUrl=http://127.0.0.1:3000`, an empty `accessToken`, `productCode=KTA_DEMO`, and other non-secret variables. **Do not commit access tokens, real demo passwords, or secrets**. Normalize the converted server URL to `{{baseUrl}}` automatically if the generator does not do it. Do not edit the generated JSON by hand.
- **Single generator:** `scripts/generate-postman.sh` must run from a one-off Docker / tool container, using the official `openapi-to-postmanv2` converter at a **pinned version**. Run it after every spec change. The implementation may use the CLI below as a baseline, and then do the variable normalization and the deterministic ordering/formatting inside the script. There is no need to install Node.js on the host and no permanent Compose service is added.

  ```sh
  # From the repo root (Linux/macOS; on Windows adjust the Docker host volume mapping).
  mkdir -p api/postman
  docker run --rm -v "$PWD:/workspace" -w /workspace node:22-alpine sh -lc \
    'npx --yes --package=openapi-to-postmanv2@6.3.3 openapi2postmanv2 \
      -s api/openapi/openapi.yaml \
      -o api/postman/RiskForge.postman_collection.json -p'
  # Implemented: scripts/generate-postman.sh wraps this command (lockfile, image digest,
  # conversion without network) and normalizes baseUrl/auth.
  ```

- That CLI supports OpenAPI **3.1** and the options `-s` / `-o` / `-p`. **Note:** the sample code above is a *planned command*, not a claim that it has been run. The final script must produce valid, importable JSON that is stable between two runs on the same input spec. If the converter version changes, pin it through an ADR/script and verify the output/diff.
- **Coverage:** every implemented HTTP request has a unique `operationId`, method, path, parameters, auth requirement, a request body if needed, success + error responses, and safe sample payloads. The committed Collection **must not lose** operations after the spec is updated. A change that deletes/renames an endpoint must also delete/rename the operation in the collection through regeneration.
- **Verification gate:** parse the OpenAPI and the Collection. Compare the set of `(METHOD, normalized path)` one by one between the two, not only the count. Check for duplicate operationIds, and for bearer auth on protected requests. Run an import/smoke test of the collection for the changed endpoints using a synthetic dataset. If you use extra Postman testing scripts, do not store custom business tests directly in the generated file without a deterministic sync strategy.

#### 5.6.3 Mandatory workflow for **every** ticket that touches the HTTP API

1. Before implementation, open `api/openapi/openapi.yaml`. Create or revise the relevant operation: method/path, tag, `operationId`, parameters (path/query), request/response schema, status codes, headers (`X-Request-ID`, `Idempotency-Key` where relevant), success and failure examples, `bearerAuth` and `x-required-permission` if protected.
2. Implement the route, controller, and middleware in Goravel/Fiber, and then the unit/integration tests. **The contract must match the actual behavior**. If an approved design change exists, update the spec in the same PR.
3. Validate the spec with the Redocly CLI (the M1 repository already uses `redocly/cli:2.79.0`):

   ```sh
   docker run --rm -v "$PWD/api/openapi:/spec:ro" redocly/cli:2.79.0 lint /spec/openapi.yaml
   ```

4. Run `./scripts/generate-postman.sh` (then `./scripts/smoke-postman.sh` against the running stack), and then commit the resulting `api/postman/RiskForge.postman_collection.json` and the environment template file if they changed. Compare the operation coverage and test the new requests through Postman/the local API.
5. Test `/swagger` and `/openapi.yaml` in Compose dev/test. *Swagger UI* must reflect the same spec. The UI/API consumer must not get privileged access just because the documentation is available.
6. **The PR is not done** if a new/changed endpoint can already be reached but the OpenAPI, Swagger, or Postman Collection does not follow yet. CI (job `contract`, `scripts/contract-check.sh`) must lint the spec, generate the collection from scratch, check the byte/diff result, and verify `(method,path)` parity. The agent runs the same gate locally (`./scripts/contract-check.sh`) and pastes the result in the PR description.

**DX-001 acceptance criteria (cross-cutting; does not change RF-001..RF-026):** `/swagger` and `/openapi.yaml` work in Goravel/Fiber in local/test mode, the existing `api/openapi/openapi.yaml` stays authoritative, the Postman baseline contains **exactly 8 HTTP operations** that are live in M1, `scripts/generate-postman.sh` can run twice with stable output, and the negative tests for docs routes/security pass. **There is no Redis, no extra Swagger service, and no database schema change.**

**References:** [Swagger UI](https://github.com/swagger-api/swagger-ui), [OpenAPI-to-Postman](https://github.com/postmanlabs/openapi-to-postman), [Postman API conversion](https://learning.postman.com/docs/developer/collection-conversion), [Redocly CLI](https://redocly.com/docs/cli/installation).

---

## 6. Domain Model & Core Concepts

### 6.1 Term definitions

- **Product:** the identity of a credit product, for example `KTA_DEMO`.
- **Policy Package:** the complete set of rules/scorecard/matrix definitions that works as one release unit.
- **Policy Version:** an immutable snapshot of the package when it is submitted/published. It includes the input schema, feature formulas, and evaluator metadata.
- **RAC:** eligibility/knock-out evaluation. A failure produces `REJECT` or `REFER`, based on the rule's action.
- **Scorecard:** characteristics, bins, points, and the base score.
- **Decision Matrix:** maps the total score to a risk grade and a decision.
- **Approval Workflow Version:** the fixed definition of tiers, roles, and quorum that an application uses.
- **Decision Run:** one execution against one policy version, with the input and result recorded.
- **Reason Code:** a stable code that explains the result. Do not store only a human-readable message.

### 6.2 Entity relationship (conceptual)

```mermaid
erDiagram
  PRODUCT ||--o{ POLICY_PACKAGE : has
  POLICY_PACKAGE ||--o{ POLICY_VERSION : versions
  POLICY_VERSION ||--o{ RAC_RULE : contains
  POLICY_VERSION ||--o| SCORECARD : has
  SCORECARD ||--o{ SCORECARD_CHARACTERISTIC : contains
  SCORECARD_CHARACTERISTIC ||--o{ SCORECARD_BIN : bins
  POLICY_VERSION ||--o{ DECISION_MATRIX_ROW : contains
  POLICY_VERSION ||--o{ APPROVAL_REQUEST : submitted_for
  APPROVAL_WORKFLOW_VERSION ||--o{ APPROVAL_REQUEST : snapshot_for
  APPROVAL_REQUEST ||--o{ APPROVAL_ACTION : logs
  DECISION_REQUEST ||--o{ DECISION_RUN : produces
  POLICY_VERSION ||--o{ DECISION_RUN : evaluated_by
  DECISION_RUN ||--o{ DECISION_RULE_TRACE : emits
```

### 6.3 Immutability decisions

- A draft can be edited only while it is `DRAFT`.
- On submit, the policy is frozen through a version snapshot. All approvals reference the same content.
- A published policy must not be edited in place.
- Approval history, policy changes, and decision results must not be deleted through the normal application path.
- Rollback means **publishing a new version whose content is copied from a version that was known to be good**. It still goes through governance. It does not mean editing a historical version again.

---

## 7. Database Design — PostgreSQL

Use **one PostgreSQL database** with logical schemas, through the official `goravel/postgres` driver. The tables and columns below are a conceptual design. Finalize the **Goravel Artisan migrations** in `database/migrations` **at the related milestone**, not all at once.

| Schema | Core tables | Notes |
|---|---|---|
| `identity` | `users` (incl. `token_version`, `tokens_valid_after`, `failed_login_attempts`, `locked_until`), `roles` (incl. `METRICS_SCRAPER`), `user_roles`, `user_approval_scopes`, `revoked_tokens`, `refresh_tokens`, `api_clients`, `api_client_products` | Credential/token/key hashes are never exposed to consumers; Phase 3 added session revocation, refresh rotation, lockout, user/scope API, and scoped `X-API-Key` clients (`ADR 0032`). |
| `catalog` | `products` | Unique product code and active state. |
| `dictionary` | `schema_state`, `variables`, `variable_versions` (RF-005). Feature formulas (RF-011) live in code, not in a table: see 8.2 | Type, nullability, scale, unit, valid range; append-only versions with a global schema version (8.1). |
| `policy` | `policy_packages`, `policy_versions` (RF-006), `rac_rules` (RF-007), `scorecards`, `scorecard_characteristics`, `scorecard_bins` (RF-008), `decision_matrix_rows` (RF-009), `test_cases` (RF-010), `active_policy_bindings` | Relational constraints & version references. |
| `approval` | `workflow_definitions`, `workflow_versions`, `workflow_steps` (RF-018, Section 11.5), `requests`, `actions` (RF-019, Section 11.6); approver scope in `identity.user_approval_scopes` | Role, quorum, frozen workflow snapshot. Configuration is append-only; a version never changes. |
| `decision` | `requests`, `runs`, `rule_traces`, `runs_archive` (monthly range-partitioned archive, Phase 2) | Idempotency, policy ref, result, score breakdown, execution status. |
| `audit` | `events` (RF-020, `seq` RF-022, expanded Phase 3 `SEC-17`), `events_archive` (monthly range-partitioned archive, Phase 2), function `audit.ensure_monthly_partition(regclass, date)` | Append-only event metadata and actor across auth, access control, users, API clients, catalog, dictionary, policy drafts, and governance. |

### 7.0 Database access strategy (Goravel)

- **Primary access:** the Goravel DB/query builder through a repository adapter per module. The Goravel ORM may be used selectively for simple CRUD (for example Product Catalog), but it does not become the domain model.
- **Complex consistency:** for approval quorum, atomic publish, idempotency, and decision persistence, use database transactions with explicit locking/constraints. The implementation may use parameterized SQL inside a Goravel transaction if the query builder cannot express the operation safely.
- **One transaction boundary:** all critical updates of one business operation must go through the **same transaction/connection**. It is forbidden for some repositories to use the Goravel transaction while other repositories silently write through the default connection outside the transaction.
- **Migrations:** use Goravel Artisan and the available schema migration. For PostgreSQL-specific features (partial unique index, advanced constraints), controlled and tested SQL migrations are allowed.
- **`pgx + sqlc` is not required:** the earlier design used both. With the Goravel database facade as the main access, there is no need to introduce a parallel data-access stack in the MVP. If `pgx/sqlc` is needed someday, decide it through an ADR and an isolated adapter.

### 7.1 Data type guidelines

- Primary keys: UUID/UUIDv7 or `BIGINT`. Pick one consistent convention. **Recommendation:** UUID for public IDs, internal IDs as needed.
- Monetary/financial amounts: `NUMERIC(p, s)`, with explicit precision and unit.
- Score/points: `NUMERIC`, or integer points if the whole scorecard is designed as integer. **The MVP chooses `NUMERIC(12,2)`**.
- Dates: `TIMESTAMPTZ` for event time and `DATE` for calendar dates.
- JSONB only for **frozen snapshots, variable facts, test input, rule traces, change diff**. It is not a replacement for the whole relational model.
- Use foreign keys, unique constraints, and check constraints. Do not rely only on validation in the service layer.

### 7.2 Mandatory constraints

- Unique `(package_id, version_number)` on `policy.policy_versions` (with `UNIQUE (product_id, scope)` on `policy.policy_packages`).
- Exactly one **active pointer** per product+scope for the MVP (`active_policy_bindings` has a unique key). The pointer never points to a draft.
- Unique `(policy_version_id, rule_code)`.
- Unique `(policy_version_id, characteristic_code, bin_order)`.
- Validate score bin overlap/gaps in the application layer with explicit tests. Use DB constraints if the range representation supports it.
- Unique `(request_id, actor_id)` to prevent double voting: one person gets only one action per request, which is stricter than per step (implemented in RF-019, Section 11.6 and ADR 0020).
- Unique `(client_id, idempotency_key)` on `decision.requests`.
- `decision.runs` must reference `policy_version_id`, `policy_checksum`, and the normalized input snapshot.

### 7.3 Initial indexing

- Product code, package/product foreign keys, active policy bindings.
- Approval request: `(status, submitted_at DESC)`, `current_step`, `(product_code, submitted_at DESC)`; approval action: `(request_id, created_at)`.
- Decision history: `(application_id, created_at DESC)`, `(policy_version_id, created_at DESC)`, `(client_id, created_at DESC)`, plus Phase 2 composite indexes `(product_code, created_at DESC)`, `(final_decision, created_at DESC)`, `(created_at DESC, id DESC)`.
- Audit events: `(aggregate_type, aggregate_id, occurred_at)`, `(occurred_at DESC)`, partial `(actor_id, occurred_at DESC)`, plus Phase 2 composite indexes `(action, occurred_at DESC)`, `(occurred_at DESC, seq DESC)`.
- Identity sessions & API clients (Phase 3): `revoked_tokens (expires_at)`, partial `refresh_tokens (user_id, expires_at DESC) WHERE revoked_at IS NULL`, partial unique `api_clients (secondary_key_prefix) WHERE secondary_key_prefix IS NOT NULL`, `api_client_products (product_code)`.

**Do not create an index for every JSONB field without a real query.** Phase 2 (`20261211000001`, ADR 0031) added monthly range-partitioned archive tables (`audit.events_archive`, `decision.runs_archive`) and `audit.ensure_monthly_partition(regclass, date)` for time-based partitioning.

### 7.4 Audit & PII

For the demo, use **synthetic data**. If it is ever used for real personal data, data minimization, masking, encryption at rest/in transit, authorization, retention policy, and secure erasure must be designed specifically. Do not put NIK, full addresses, or credentials in application logs. An audit event must store *who, when, action, entity, version, and result*. Keep payload detail to only what is needed.

---

## 8. Data Dictionary & Feature Builder

The **input dictionary** is the contract between the Loan Application and the engine. Input definitions are versioned together with the policy, or referenced immutably, so that decisions can be replayed.

| Variable | Type | Required | Example | Definition |
|---|---|---|---|---|
| `age_years` | integer | Yes | `29` | Age on the application date (per the example rule). |
| `monthly_income` | decimal IDR | Yes | `12000000` | Verified/synthetic monthly income. |
| `existing_installment` | decimal IDR | Yes | `2500000` | Existing monthly installment. |
| `employment_tenure_months` | integer | Yes | `36` | Length of employment in months. |
| `slik_max_kol` | integer | Yes (demo) | `1` | Simulated collectability number; no SLIK connection. |
| `is_blacklisted` | boolean | Yes | `false` | Synthetic input flag. |
| `dsr_ratio` | decimal | Derived | `0.2083...` | `existing_installment / monthly_income` for the demo. |
| `net_disposable_income` | decimal IDR | Derived | `9500000` | `monthly_income - existing_installment`. |

**Validation contract:**

1. A missing/null/wrong-type required field → `INPUT_VALIDATION_ERROR`, **not** `REJECT`.
2. `monthly_income <= 0` → validation error. Division by zero must not happen.
3. `age_years`, `employment_tenure_months`, and amounts must not be negative. Realistic ranges are defined by the dictionary.
4. Basic formulas are executed by a testable feature builder. The expression DSL must not freely perform I/O, access the database, or call the network.
5. Derived values are stored in the trace with the formula definition/version for replay.
6. Rounding and units must be explicit. For example, `dsr_ratio` uses a 0–1 ratio (not 0–100), and rounding is done only on display output, not in the middle of a calculation.

> **Domain note:** The DSR formula here is a **simple synthetic example**. In a real financial product, the DSR/DBR definition may differ (including proposed installments, income eligibility, and so on). Do not present this formula as a universal banking standard.

### 8.1 Data dictionary implementation (RF-005)

Status: implemented on branch `feature/RF-005-data-dictionary`. Full decision: `docs/adr/0006-data-dictionary-versioning.md`.

**Model.** A variable has a fixed identity (`code`, `origin` `INPUT`/`DERIVED`, `type` `INTEGER`/`DECIMAL`/`BOOLEAN`) and an immutable history of definition versions: `description`, `unit`, `required`, `nullable`, `scale`, `min_value`, `max_value`. Every definition change adds one version row (no UPDATE) and raises the global dictionary **schema version** by one. The dictionary at schema version *N* = the latest version of each variable with `schema_version <= N`. This way the input shape used by a decision can be reconstructed exactly (`GET /dictionary/variables?schema_version=N`). RF-006 stores this number *N* in the policy snapshot.

**Definition validation rules** (repeated as CHECK/FK in PostgreSQL):

| Rule | Issue (`details[].issue`) |
|---|---|
| `code` `^[a-z][a-z0-9_]{2,63}$`; `description` required, max 500 characters; `unit` max 20 characters, single line | `invalid_format`, `required`, `too_long`, `invalid_characters` |
| `required` and `nullable` must not both be `true`; a `DERIVED` variable must not be `required` | `not_allowed_when_required`, `must_be_false_for_derived` |
| `scale` (0..8, default 2) only for `DECIMAL` | `must_be_between_0_and_8`, `not_allowed_for_type` |
| `min_value`/`max_value` are decimal strings (max 18 integer digits, no exponent), not for `BOOLEAN`; whole numbers for `INTEGER`; matching `scale` for `DECIMAL`; `min <= max` | `invalid_format`, `not_allowed_for_type`, `exceeds_scale`, `less_than_min_value` |
| `code`, `origin`, `type` cannot be changed (referenced by policies) | `not_allowed` |

**Required / null.** `required=true` means the key must be present and not `null`. A missing key and `null` are both `required` (Section 8, contract 1). `nullable=true` is only for optional variables that may explicitly be `null`. The pure function `domain.ValidateInput(dictionary, input)` applies this contract (`required`, `null_not_allowed`, `invalid_type`, `exceeds_scale`, `below_min_value`, `above_max_value`). The feature builder (RF-011) and the Decision API (RF-014) will use it. A violation is always `INPUT_VALIDATION_ERROR`, not `REJECT`. This function is not yet connected to any HTTP endpoint.

**Limits.** A range is a data *sanity check* (for example `age_years` 0..120), not credit policy. Eligibility limits such as minimum age stay in the RAC (RF-007), so that a violation becomes a `REJECT` decision, not an input error. The formulas of `DERIVED` variables (`dsr_ratio`, `net_disposable_income`) are defined in RF-011 (Section 8.2). RF-005 defines only their type, unit, and scale contract. Each version records `created_by` (user) for audit. The `audit.events` table arrives only in RF-022.

### 8.2 Feature builder (RF-011)

Status: implemented on branch `feature/RF-011-feature-builder`, from `main`. Full decision: `docs/adr/0012-feature-builder.md`.

**Function.** `domain.BuildFeatures(dictionary, input)` (`app/modules/dictionary/domain/feature.go`) validates the applicant input, then computes every `DERIVED` variable in the dictionary, ordered by `code`. It is a pure package: no Goravel, HTTP, SQL, clock, or float. Every value is an exact `big.Rat`. Rounding exists only in `FeatureValue.Display()` (half rounded away from zero, to the dictionary `scale`). The evaluator therefore compares exact values, and the `0.30` threshold in the scorecard is never wrong because of rounding.

| Formula (version 1) | Definition | Input preconditions |
|---|---|---|
| `dsr_ratio` | `existing_installment / monthly_income` (ratio 0..infinity, not a percentage) | `monthly_income > 0`, `existing_installment >= 0` |
| `net_disposable_income` | `monthly_income - existing_installment` (can be negative) | same |

**Formulas live in code, not in a table.** A formula is logic that is executed and tested. It is not policy configuration. The only way to change it is to raise the formula `Version`. Every `FeatureValue` carries `FormulaVersion`, `Expression`, `Unit`, the exact value (`Exact()`, for example `5/24`), and the display value (`Display()`, for example `0.208333`) so that the trace (Section 8, contract 5) can be replayed. The table `dictionary.feature_definitions`, which Section 7 originally mentioned, is not created. It has no reader or writer, and storing formulas in the database opens the way to free-form expressions that contract 4 forbids. Storing the formula version in the policy snapshot is deferred until a consumer exists (RF-014/RF-015).

**Errors.**

| Condition | Result |
|---|---|
| A required field is missing/`null`/wrong type, out of range, or exceeds `scale` | `*InputError` with the `ValidateInput` issue (`required`, `invalid_type`, `exceeds_scale`, `below_min_value`, ...). Later mapped to `INPUT_VALIDATION_ERROR`. |
| `monthly_income <= 0` | `*InputError`, `must_be_positive`. Division by zero never happens, even if the dictionary has no `min_value`. |
| `existing_installment < 0` | `*InputError`, `must_not_be_negative` |
| The applicant sends a value for a `DERIVED` variable | `*InputError`, `derived_not_allowed` (same as the RF-010 test case). The caller must not choose its own ratio. |
| A `DERIVED` variable without a formula, a formula input that is missing/derived/non-numeric/not required, or a derived type that is not `DECIMAL` | An error wrapping `ErrFeatureConfiguration`, checked before the input. Later mapped to `POLICY_CONFIGURATION_ERROR`. It is not a caller error and it is **not** `REJECT`. |

All input problems are reported at once, ordered by field name. Unknown input keys are still ignored here, as in `ValidateInput`.

**Not present yet (intentional).** Calls from the RAC and scorecard evaluators (RF-012, RF-013), writing derived values to the trace and to `decision_runs` (RF-015), mapping errors to HTTP responses (RF-014), and rejecting the creation of a `DERIVED` variable without a formula in `POST /dictionary/variables` (see `docs/M3_NOTES.md`). RF-011 adds no endpoint, so OpenAPI and the Postman Collection do not change.

---

## 9. Policy Model & Lifecycle

### 9.1 Policy package

One publishable package includes:

- Product and scope identifiers.
- Data dictionary version + feature formula definitions.
- RAC rules + reason codes + ordering.
- Scorecard base score, characteristics, bins, points.
- Decision matrix rows + output fields.
- Evaluator/DSL version, canonical snapshot, checksum.
- Regression test cases with expected results.

### 9.2 State machine

```mermaid
stateDiagram-v2
  [*] --> DRAFT
  DRAFT --> PENDING_APPROVAL: validate + simulate + submit
  PENDING_APPROVAL --> REJECTED: reject / request revision
  REJECTED --> DRAFT: create new draft as a copy
  PENDING_APPROVAL --> APPROVED: final quorum reached
  APPROVED --> ACTIVE: atomic publish
  ACTIVE --> ARCHIVED: replaced by new active version
```

**MVP simplification:** final approval and publication happen in **one business operation** using a DB transaction. `APPROVED` may be a very short transitional state. There must be no approved-but-untracked partial publish. If scheduled activation is wanted in the future, separate its operation explicitly and define retry/recovery semantics.

### 9.3 Invariants

- A draft can be changed. Pending/approved/active/archived versions cannot be changed.
- A policy can be submitted only when all expressions are valid, rules have reason codes, scorecard bins and the matrix are unambiguous, and the required test cases pass.
- A policy approval is valid only against the same policy checksum & workflow version as at submission.
- There must not be two active versions for the same product+scope in the MVP.
- Active version resolution must be consistent at the start of one decision run.

### 9.4 Policy publication transaction

When the last approver gives approval:

1. Lock the approval request and the active policy binding.
2. Verify the actor, role, quorum, status, and submitted snapshot checksum.
3. Save the last approval action.
4. Change the request to approved and set the binding to the new version.
5. Mark the previous version as archived and the new version as active.
6. Save the domain audit event.
7. **Commit everything or roll back everything**.

Compile rules during validation before publish. Do not activate a policy that fails to compile. After commit, the engine can load the new compiled version by its immutable ID.

*(Implemented in RF-020, Section 11.7: steps 1 to 7 run inside the transaction of the last approval action.)*

### 9.5 Policy package and version implementation (RF-006)

Status: implemented on branch `feature/RF-006-policy-package-version-model`. Full decision: `docs/adr/0007-policy-version-immutability.md`.

**Model.** One *policy* (`policy.policy_packages`) is one product and one scope (MVP: `DEFAULT`), unique per `(product, scope)`. It has *versions* numbered 1, 2, 3, ... (`policy.policy_versions`, unique per `(package, version_number)`). Each version stores its status (Section 9.2), a change note, the source version if it is a clone (`based_on_version_id`), and `dictionary_schema_version`, which is the data dictionary version (Section 8.1) that the version uses. A package is never changed or deleted. A version is never deleted.

**Operations.**

| Operation | Rule |
|---|---|
| `POST /policies` | The product must exist and be `ACTIVE` (`unknown_product`, `product_inactive`). One transaction creates the package and draft version 1, pinned to the current dictionary schema version. The same product and scope twice: `409 POLICY_CONFLICT`. |
| `POST /policies/{policy_id}/clone` | Creates the next-numbered draft as a copy of any version, including frozen or rejected ones (Section 9.2: `REJECTED → DRAFT` through a copy). Default source: the `ACTIVE` version, or if none, the latest version. The package is locked (`SELECT ... FOR UPDATE`) during numbering, so parallel clones get unique numbers without gaps. The new draft is pinned to the current dictionary. The RAC, scorecard, and matrix content will be copied by RF-007..RF-009 in the same transaction. |
| `PATCH /policy-versions/{version_id}` | `DRAFT` only: change the note or `dictionary_schema_version` (0 up to the current version). Any status other than `DRAFT`: `409 POLICY_VERSION_FROZEN`. A request with no effect writes nothing. The status cannot be changed through PATCH. |
| `POST /policy-versions/{version_id}/submit` | Freezes the draft: builds the canonical snapshot, stores the SHA-256 checksum, records `submitted_by` and `submitted_at`, and changes the status to `PENDING_APPROVAL`, all in one transaction with a row lock. A second or parallel submit: exactly one succeeds, the others get `409 POLICY_VERSION_FROZEN`. |

**Snapshot.** The canonical JSON (sorted keys, no spaces) contains `format`, `evaluator_version`, `package` (product code and scope), `version_number`, `dictionary` (the schema version **together with the full definitions of all variables at that version**), and `rac_rules`, `scorecard`, and `decision_matrix`, which exist but are empty until RF-007..RF-009. `checksum` is the SHA-256 of that canonical form. The change note is not included because it is not policy content. Because the dictionary is copied into the snapshot, changing the dictionary later does not change a version that is already frozen. PostgreSQL stores JSONB with its own key order, so the API returns the snapshot in canonical form and `domain.VerifySnapshot` verifies the checksum from that form. A change to the snapshot format raises `format`.

**Immutability in the database** (repeated from the service because Section 6.3 requires it): the trigger `policy_versions_guard` rejects `DELETE`, changes to identity (id, package, number, source, creator), status moves outside the table in Section 9.2, and every content change (note, dictionary version, snapshot, checksum, submitter) on a version that is not `DRAFT`. CHECK constraints require that a draft has no snapshot and that a frozen version has a snapshot, a checksum, and a submit time. `policy_packages` is append-only.

**Not present yet (intentional).** The content gate of submit in Section 9.3 is built in stages: RAC expressions since RF-007 (Section 9.6), the scorecard since RF-008 (Section 9.7), the decision matrix since RF-009 (Section 9.8), and since RF-010 full validation with completeness and test cases (Section 9.9). Golden test execution follows in RF-013. Transitions out of `PENDING_APPROVAL` (reject, approve, publish) come with M4, so in M2 a submitted version stays `PENDING_APPROVAL`. To revise it, clone it. *(Since RF-019, reject and approve happen through an approval request, Section 11.6. Publish follows in RF-020.)* `active_policy_bindings` and the rule of one active version per product and scope come with RF-020. Audit events come with RF-022. Until then, each version stores `created_by`, `submitted_by`, and their times. Demo data: `DemoPolicySeeder` creates the package `KTA_DEMO`/`DEFAULT` with draft version 1. The seeder does not submit or activate anything.

### 9.6 RAC management implementation (RF-007)

Status: implemented on branch `feature/RF-007-rac-management`, on top of RF-006. Full decision: `docs/adr/0008-rac-rules-and-expression-language.md`.

**Model.** Each policy version has an ordered list of RAC rules (`policy.rac_rules`). A rule has `rule_code`, `reason_code`, `expression`, `action` (`REJECT` or `REFER`), an optional `description`, and an evaluation order. The `expression` is the condition that must be **met for the applicant to pass** that rule (Section 10.2). The `action` decides the consequence when the condition fails. `rule_code` is unique per version (Section 7.2) and the order is also unique per version, so the evaluation order is always total and deterministic. `reason_code` is required on every rule (use case 3, Section 4) and may be shared. Code format: `^[A-Z][A-Z0-9_]{2,63}$`. Maximum 100 rules per version.

**Operations.** `GET .../rac-rules` returns the ordered rules for any status. `PUT .../rac-rules` replaces the whole list in one transaction with a row lock on the version. The position in the array is the evaluation order, so changing the order is a PUT with the same list in another order, and an empty list removes all rules. Nothing is stored unless the whole list is valid. All problems are reported at once with a path (`rules[2].expression`). A list identical to the stored one writes nothing. Any status other than `DRAFT`: `409 POLICY_VERSION_FROZEN`.

**Expression language.** The `expr-lang/expr` language (Section 3) is restricted with an allowlist, because Section 15 forbids expressions from accessing anything except the allowed variables. Allowed: comparisons (`== != < <= > >=`), `and`/`or`/`not` (also `&& || !`), arithmetic (`+ - * / %`), `in` and `not in` against a list of numbers or booleans, number and boolean literals, `nil`, parentheses, and dictionary variable names. Rejected (`unsupported_syntax`): function calls and built-ins, strings, member access and slicing, ternary, `??`, `**`, ranges, `matches`/`contains`, maps, closures, variable declarations. All `expr` built-ins are disabled.

**Checks** (`ruleengine.Analyze`, a pure package without Goravel/HTTP/SQL) run in order and stop at the first stage that finds a problem: (1) syntax (`syntax_error`); (2) the allowed subset and known names (`unsupported_syntax`, `unknown_variable`); (3) types and a boolean result (`type_error`). The type environment comes from the dictionary at the draft's `dictionary_schema_version` (Section 8.1): `INTEGER`, `DECIMAL`, and `BOOLEAN`. A list that mixes numbers and booleans is rejected. The analysis does not evaluate anything. Evaluation and decimal precision at runtime are decided in RF-012.

**Lifecycle.** Clone copies the rules as they are, in the same transaction as the draft creation (without re-validation, because the new draft is pinned to the latest dictionary). Submit re-checks all expressions against the draft's dictionary before building the snapshot. If any fails, the answer is `422 POLICY_VALIDATION_FAILED` with the same paths, and the draft stays `DRAFT`. The snapshot contains the ordered `rac_rules` (`order`, `rule_code`, `reason_code`, `action`, `expression`, `description`), so the order and content of the rules are part of the checksum. `SnapshotFormat` stays 1 in RF-007 (it becomes 2 in RF-010, Section 9.9): that section has existed and been empty since RF-006, and old snapshots remain valid. The table `policy.rac_rules` can be written only when its parent version is `DRAFT`. A trigger rejects insert, update, and delete otherwise, so the RF-006 freeze covers the rules even if the service is bypassed.

**Rule evaluation, trace, and runtime errors (`EVALUATION_ERROR`) exist since RF-012 (Section 10.7).** Nothing is left pending here except the following. The scorecard submit gate was added in RF-008 (Section 9.7), the matrix in RF-009 (Section 9.8), completeness and test cases in RF-010 (Section 9.9), and golden test execution in RF-013. Diff between versions (Section 11.4) comes with RF-021. Demo data: `DemoPolicySeeder` gives draft version 1 of `KTA_DEMO` three example rules (`RAC_MIN_AGE`, `RAC_BLACKLIST`, `RAC_SLIK`) only while that draft has no rules yet.

### 9.7 Scorecard management implementation (RF-008)

Status: implemented on branch `feature/RF-008-scorecard-management`, on top of RF-007. Full decision: `docs/adr/0009-scorecard-bins-and-score-arithmetic.md`.

**Model.** A policy version has at most one scorecard: `base_score` (`policy.scorecards`), ordered characteristics (`policy.scorecard_characteristics`), and ordered bins per characteristic (`policy.scorecard_bins`). Each characteristic has a `characteristic_code` (unique per version, in the dictionary variable format), one dictionary `variable` of type `INTEGER` or `DECIMAL`, an optional `description`, an optional `missing_points`, and 1..50 bins. One variable may be used by several characteristics. Maximum 20 characteristics. `total_score = base_score + Σ selected bin points` (Section 10.3). Unique `(policy_version_id, characteristic_code, bin_order)` (Section 7.2), enforced with a composite foreign key from the bin to its characteristic.

**Interval semantics.** Each bin is a half-open interval `[min_value, max_value)`: `min_value` is included, `max_value` is not. An empty `min_value` means no lower bound and an empty `max_value` means no upper bound. Bins are written in ascending order and must cover every valid value of the variable **exactly once**. The first bin starts at or below the dictionary's lower bound (or has no `min_value`). Each bin starts exactly where the previous bin ends. The last bin ends above the dictionary's upper bound (or has no `max_value`), because `max_value` is exclusive. Issues: `gap`, `overlap`, `min_not_less_than_max`, `does_not_cover_lower_bound`, `does_not_cover_upper_bound`. As a result, every input that passes the dictionary selects one bin, so `POLICY_CONFIGURATION_ERROR` caused by zero or multiple matching bins (Section 10.3) does not happen on a validated version. `Characteristic.SelectBin` (used by the RF-013 evaluator) still returns an error if it happens.

**Numbers.** Bin bounds follow the variable type: whole numbers for `INTEGER` (`must_be_integer`), at most the variable's `scale` for `DECIMAL` (`exceeds_scale`). They are stored as `NUMERIC(26,8)` and returned in the shortest decimal form (`"0.30"` becomes `"0.3"`). `base_score`, `points`, and `missing_points` are decimal strings with at most two digits after the decimal point, stored as `NUMERIC(12,2)` (Section 7.1) and returned with exactly two digits. They may be negative. The absolute value must be below 10^10 (`out_of_range`). All score arithmetic uses `math/big.Rat`, so addition is exact and there is no rounding: points have scale two, so their sum also has scale two. The response includes `score_range` (the lowest and highest possible total score). It is derived and not stored, and it is used to check the coverage of the decision matrix in RF-009.

**Missing data.** Section 10.3 allows an "explicit missing-data outcome". `missing_points` are the points when the variable is absent or `null`. It is allowed only for optional input variables (`required=false`). A required or `DERIVED` variable is never missing after input validation (`variable_always_present`).

**Operations.** `GET .../scorecard` returns the scorecard (or `null`) for any status. `PUT .../scorecard` replaces the whole scorecard in one transaction with a row lock on the version. Nothing is stored unless the whole is valid. All problems are reported with a path (`characteristics[1].bins[2].min_value`). Content identical to the stored content writes nothing. `DELETE .../scorecard` removes it (204). Any status other than `DRAFT`: `409 POLICY_VERSION_FROZEN`. Validation uses the dictionary at the draft's `dictionary_schema_version`.

**Lifecycle.** Clone copies the scorecard as it is, in the same transaction. Submit re-checks the RAC rules and the scorecard against the draft's dictionary and reports all problems of both together (`422 POLICY_VALIDATION_FAILED`, scorecard paths start with `scorecard.`). The draft stays `DRAFT`. The snapshot contains `scorecard` (without `score_range`) or `null`, and is part of the checksum. `SnapshotFormat` stays 1 in RF-008 (2 since RF-010). The three tables can be written only when their parent version is `DRAFT` (trigger).

**Not present yet (intentional).** Bin selection and summation at decision time, the score trace, and the use of `missing_points` at runtime come with RF-013. The check that the decision matrix covers `score_range` was added in RF-009 (Section 9.8). Demo data: `DemoPolicySeeder` gives draft version 1 of `KTA_DEMO` the illustrative scorecard of Section 20.2 (range 420.00..685.00; the example applicant in 20.4 gets 685.00) only while that draft has no scorecard.

### 9.8 Decision matrix management implementation (RF-009)

Status: implemented on branch `feature/RF-009-decision-matrix`, on top of RF-008. Full decision: `docs/adr/0010-decision-matrix-coverage.md`.

**Model.** The decision matrix of a policy version is its rows (`policy.decision_matrix_rows`). No rows means no matrix. Each row maps the total score to a `grade` (`^[A-Z][A-Z0-9_]{0,15}$`, may be used by more than one row), a `decision` (`APPROVE`, `REFER`, or `REJECT`; there is no default value, Section 10.4), and an optional `label`. Maximum 50 rows. Minimum one (to remove the matrix, use `DELETE`).

**Interval semantics.** Same as scorecard bins (Section 9.7): each row is `[min_score, max_score)`. An empty `min_score` is allowed only for the first row (no lower bound) and an empty `max_score` only for the last row (no upper bound). Rows are written in ascending order and each starts exactly where the previous row ends (`gap`, `overlap`, `min_not_less_than_max`). Bounds are decimal strings with at most two digits after the decimal point, stored as `NUMERIC(12,2)` and returned with exactly two digits.

**Score domain.** Section 10.4 asks for a matrix that is complete for the *supported score domain*. That domain is taken from the scorecard of the same version: `score_range` (Section 9.7), which is the lowest and highest total score the scorecard can produce. If the version has a scorecard, the rows must cover that whole range. The first row starts at or below the minimum (or has no lower bound), and the last row ends above the maximum (or has no upper bound), because `max_score` is exclusive (`does_not_cover_score_range`). The example in Section 20.3 (`[0, 500)`, `[500, 650)`, `[650, 901)` for domain 0..900) covers the demo scorecard (420.00..685.00). This way every score the version can produce finds exactly one row, and "no matching row" (Section 10.4) does not happen on a validated version. `DecisionMatrix.Lookup` (used by RF-013) still returns an error if it happens, and never defaults to `APPROVE`.

**Operations.** `GET .../decision-matrix` returns the rows (or `null`), the scorecard's `score_range` (or `null`), and `covers_score_range` (or `null` if there is no scorecard or matrix). This value becomes `false` if the scorecard is changed after the matrix. `PUT .../decision-matrix` replaces the whole matrix in one transaction with a row lock on the version. Nothing is stored unless the whole is valid. All problems are reported with a path (`rows[1].min_score`). Identical content writes nothing. `DELETE` removes it (204). Any status other than `DRAFT`: `409 POLICY_VERSION_FROZEN`.

**Lifecycle.** Clone copies the matrix. Changing the scorecard does not re-check the matrix (editing order is free), but submit re-checks the RAC rules, scorecard, and matrix together, including the matrix coverage of the stored scorecard (`422 POLICY_VALIDATION_FAILED`, paths start with `decision_matrix.`). The draft stays `DRAFT`. The snapshot contains the ordered `decision_matrix` (an empty list if there is none) and is part of the checksum. `SnapshotFormat` stays 1 in RF-009 (2 since RF-010). The table can be written only when its parent version is `DRAFT` (trigger). A CHECK constraint requires one of the three decisions on every row.

**Not present yet (intentional).** Lookup at decision time and the precedence in Section 10.4 (hard RAC REJECT > matrix REJECT > soft RAC REFER > matrix APPROVE/REFER) come with RF-013. The requirement that a submitted version has a scorecard and a matrix (policy completeness) was added in RF-010 (Section 9.9). A matrix `PUT` without a scorecard still checks only order and continuity, but such a version cannot be submitted. The "optional demonstrative output fields" of Section 10.4 do not exist yet. The only extra output is `label`, until the shape of the decision response is set in RF-014. Demo data: `DemoPolicySeeder` gives draft version 1 of `KTA_DEMO` the matrix of Section 20.3 only while that draft has no matrix. A complete demo draft (RAC, scorecard, matrix) passes submit.

### 9.9 Full policy validation implementation (RF-010)

Status: implemented on branch `feature/RF-010-full-policy-validation`, on top of RF-009. Full decision: `docs/adr/0011-full-policy-validation-and-test-cases.md`.

**Test cases.** Section 9.1 requires *regression test cases with expected results* inside the package. A policy version has an ordered list of test cases (`policy.test_cases`, maximum 100). Each test case has `case_code` (`^[A-Z][A-Z0-9_]{2,63}$`, unique per version), an optional `description` (max 200 characters), `required` (default `true`), `input` (applicant facts as the Decision API will receive them: integers as JSON numbers, decimals as strings, booleans; JSONB, max 8 KiB in canonical form), and `expected`. `expected.outcome` is `DECISION` (`decision` `APPROVE`/`REFER`/`REJECT` is required; `grade` and `reason_codes` are optional) or `INPUT_VALIDATION_ERROR` (without `decision`, `grade`, or `reason_codes`: `not_allowed_for_outcome`). The second outcome represents the contract of Section 8: invalid input is an error, not a `REJECT`. `reason_codes` is a set and is stored sorted.

**Test case checks** (on `PUT` and on validation): the `input` keys must be dictionary input variables at the draft's `dictionary_schema_version` (`unknown_variable`, `derived_not_allowed`: `DERIVED` variables are computed by the feature builder, not sent). The `grade` must be a grade in the decision matrix (`unknown_grade`). Each reason code must belong to a RAC rule of that version (`unknown_reason_code`). The input is **run against the data dictionary** (`ValidateInput`, Section 8.1): a `DECISION` case must pass (dictionary issues are reported at `input.<variable>`), and an `INPUT_VALIDATION_ERROR` case must fail (`validation_error_not_raised`). The policy domain does not import the dictionary domain. An infrastructure adapter provides the `CheckInput` port.

**Full validation.** `domain.ValidatePolicy` runs all the checks of Section 9.3 against the stored content at once: completeness (a scorecard, a decision matrix, and at least one required test case: `missing_section`, `no_required_test_cases`; RAC rules are optional because a policy without RAC is still meaningful), all RAC expressions (Section 9.6), the scorecard (Section 9.7), the matrix coverage of `score_range` (Section 9.8), and the test cases. Paths follow the editing endpoints, prefixed with `scorecard.` and `decision_matrix.` for those parts. `POST .../validate` returns a report (`valid`, `summary`, `score_range`, `issues`, `pending_checks`) without changing anything, for any status. A frozen version is re-checked against the dictionary it is pinned to. This endpoint is a *dry run* of submit, so it uses the `policy:submit` permission. Submit runs the same function and rejects with `422 POLICY_VALIDATION_FAILED` (the same issues) if anything fails. The draft stays `DRAFT`.

**Golden test execution (RF-013).** Up to RF-012, every report listed `pending_checks: [{check: golden_test_execution, ...}]`. Since RF-013, `ValidatePolicy` runs every test case through the decision pipeline (Section 10.8) and compares the result. The summary is in `golden_tests` in the `validate` response. A required test case that fails becomes an issue (`decision_mismatch`, `grade_mismatch`, `reason_codes_mismatch`, `input_rejected`, `validation_error_not_raised`, `evaluation_failed`), so `valid` is false and submit is rejected with `422 POLICY_VALIDATION_FAILED`. An optional case is only reported. `pending_checks` now contains `golden_test_execution` only when the cases are not run because of another validation issue, so "not run" is never read as "passed".

**Lifecycle.** `GET .../test-cases` (any status) and `PUT .../test-cases` (replace the whole list, `DRAFT` only, transaction with a row lock on the version; an identical list writes nothing; an empty list removes all). Clone copies the test cases. The snapshot contains the ordered `test_cases` and is part of the checksum. `SnapshotFormat` rises to **2**. A format 1 snapshot (RF-006..RF-009) is never rewritten because the checksum covers it. The table can be written only when its parent version is `DRAFT` (trigger). CHECK constraints require consistent results (`DECISION` with one of the three decisions, `INPUT_VALIDATION_ERROR` without a decision, grade, or reason code).

**Not present yet (intentional).** Batch simulation and diff between versions (RF-021). Single-applicant simulation exists since RF-017 (Section 10.12). Demo data: `DemoPolicySeeder` gives draft version 1 of `KTA_DEMO` six test cases (`GOLDEN_HAPPY_PATH`, `GOLDEN_AGE_BELOW_MINIMUM`, `GOLDEN_BLACKLISTED`, `GOLDEN_SLIK_REFER`, `GOLDEN_MISSING_INCOME`, `GOLDEN_ZERO_INCOME`) only while that draft has no test cases. The demo draft passes full validation.

---
## 10. Decision Engine Design

### 10.1 Pipeline

```mermaid
flowchart TD
  A[Request + Idempotency-Key] --> B[Authenticate & Authorize]
  B --> C[Validate Schema / Normalize Input]
  C --> D[Resolve Active Policy Version]
  D --> E[Build Derived Features]
  E --> F[RAC Evaluation]
  F -->|Hard Reject| J[Build Rejected Result]
  F -->|Pass / Soft Refer| G[Scorecard Binning]
  G --> H[Decision Matrix]
  H --> I[Apply REFER Precedence]
  I --> K[Build Final Result]
  J --> L[Persist Run + Trace Atomically]
  K --> L
  L --> M[Return Decision Response]
```

### 10.2 RAC rules

- Rule has `rule_code`, stable `reason_code`, expression, action on fail (`REJECT` / `REFER`), and order.
- Expressions are compiled and type-checked **before** activation; at runtime only precompiled expressions are executed.
- A hard reject ends scoring **after** recording all traces already evaluated; response is `REJECT` with reason code.
- A soft failure sets `refer_flag=true`; scorecard continues.
- If matrix returns `APPROVE` while `refer_flag=true`, final decision is `REFER`.
- If matrix returns `REJECT`, final remains `REJECT`.
- Expression runtime error → **technical evaluation failure**, not silent rejection.

### 10.3 Scorecard

- Each characteristic contributes **exactly one** bin result unless the policy explicitly defines a missing-data outcome.
- Bin boundaries must be non-overlapping; selected interval semantics are consistent (recommend `[min, max)` with final upper boundary documented).
- `total_score = base_score + Σ selected_bin_points`.
- If no valid bin or more than one bin matches, return `POLICY_CONFIGURATION_ERROR`; such cases should be prevented by pre-publish validation.
- Points are decimal, with deterministic rounding and documented scale.

### 10.4 Decision Matrix

- Maps total score to grade + decision + optional demonstrative output fields.
- Matrix ranges must be complete for the supported score domain, non-overlapping, and use explicit interval semantics.
- No matching row → configuration error (never default APPROVE).
- Decision precedence: hard RAC REJECT > matrix REJECT > soft RAC REFER > matrix APPROVE/REFER.

### 10.5 Decision statuses vs system errors

| Category | Values | Meaning |
|---|---|---|
| Business result | `APPROVE`, `REFER`, `REJECT` | Policy evaluation succeeded. |
| Processing state | `COMPLETED` (design also considered `RECEIVED`, `FAILED`) | Internal run status; only `COMPLETED` rows are committed (see 10.7). |
| System errors | `INPUT_VALIDATION_ERROR`, `POLICY_NOT_ACTIVE`, `POLICY_CONFIGURATION_ERROR`, `EVALUATION_ERROR`, `IDEMPOTENCY_CONFLICT`, `FORBIDDEN` | The evaluation did not produce a valid business decision. |

**Do not** turn a failure from PostgreSQL, the parser, a timeout, or a bug into `REJECT`, because that disguises a technical incident as a risk assessment of the customer.

### 10.6 Compiled policy cache

- Cache per `policy_version_id` + checksum (immutable key).
- **MVP:** read the active version pointer from PostgreSQL for each decision (a small indexed query), then use the compiled policy from the in-memory cache.
- No Redis and no complex cache invalidation are needed in the single-instance MVP.
- If the compiled object is missing, load & compile from the DB and put it in the cache in a concurrency-safe way.
- Publish does not cancel in-flight evaluation. Each run keeps using the version resolved at the start of the run.
- For a multi-instance setup in the future, put version correctness before optimizing the active binding cache.

### 10.7 RAC evaluator implementation (RF-012)

Status: implemented on branch `feature/RF-012-rac-evaluator`, on top of RF-011. Full decision: `docs/adr/0013-rac-evaluator.md`.

**Pure package API** (`app/modules/ruleengine/evaluate.go`, no Goravel/HTTP/SQL/clock): `CompileRules(rules, env)` compiles an ordered list of rules once. `CompiledRules.Evaluate(facts)` runs them and returns a `RACResult`. The compiled result is immutable and goroutine-safe (ready for the RF-016 cache). Glue: `dictionary/domain.BuildFacts(dictionary, input)` (validation + RF-011 features + `Facts`) and `policy/domain.RuleSet.EngineRules()`.

**Arithmetic.** The evaluator does not use the `expr` VM (which is `float64`-based). It walks the allowlisted AST (Section 9.6) with `big.Rat`. Decimal literals are read from the text (`0.3` is exactly 3/10). This way `dsr_ratio <= 0.3` and `0.1 + 0.2 == 0.3` are exactly correct, with no rounding in the middle of a calculation (Section 8, contract 6).

**Evaluation rules.**

| Condition | Result |
|---|---|
| Expression `true` | The rule passes |
| Expression `false`, action `REFER` | `ReferFlag=true`, `Outcome=REFER`, evaluation continues |
| Expression `false`, action `REJECT` | `Outcome=REJECT`, evaluation stops. Later rules go into `NotEvaluated`. A `ReferFlag` that is already set stays set. |
| All pass | `Outcome=PASS` |

`ReasonCodes` contains the reason codes of the failed rules in rule order, each once. `Results` contains one `RuleResult` per rule that ran: order, rule code and reason, action, expression, `Passed`, and the values of the variables used (`5/24`, `0.3`, `true`, `null`). Rules run by `Order`, not by code.

**`nil`.** `nil` is meaningful only with `==`, `!=`, and `in` (`nil` equals `nil` and does not equal any other value). With other operators it is an `EvaluationError`. `and`/`or` use short-circuit, so `x == nil or x > 3` is safe. For a `required` variable, `x == nil` is always `false` after the input is validated. It is still accepted (ADR 0013, item 4).

**Failures.** A missing or wrongly typed fact, division by zero, `nil` in arithmetic or comparison, or a non-boolean result produces an `*EvaluationError` (`EVALUATION_ERROR`) without a `RACResult`. `Partial` holds the trace of the rules already finished. A rule that cannot be compiled (outside the subset, unknown variable, duplicate code, unknown action) produces a `*CompileError` for which `errors.Is(ErrConfiguration)` holds (`POLICY_CONFIGURATION_ERROR`). Neither is a `REJECT` (Section 10.5).

**Not present yet (intentional).** The combination with the scorecard, matrix, and final precedence was added in RF-013 (Section 10.8). Mapping errors to HTTP responses and selecting the active version come in RF-014. Trace storage comes in RF-015. The compile-result cache comes in RF-016. RF-012 adds no endpoint, so OpenAPI (30 operations) and the Postman Collection do not change. The six demo golden cases are run through the whole pipeline by `TestTheDemoGoldenCasesAllPass` (Section 10.8).

### 10.8 Scorecard, matrix, precedence, and golden test evaluator implementation (RF-013)

Status: implemented on branch `feature/RF-013-scorecard-matrix-evaluator`, on top of RF-012. Full decision: `docs/adr/0014-scorecard-matrix-evaluator-and-golden-tests.md`.

**Evaluator.** `policy/domain.CompilePolicy(content, dictionary)` produces an immutable, goroutine-safe `CompiledPolicy` (compiled RAC rules, scorecard, matrix). `Evaluate(facts)` runs the RAC (Section 10.7), then the scorecard, the matrix lookup, and `Precedence`. Facts come from `dictionary/domain.BuildFacts`. It is a pure package. Numbers are `big.Rat`. The total score is formatted to two decimals only on output.

| Stage | Behavior |
|---|---|
| RAC hard `REJECT` | Result `REJECT`. No score, no grade, `Scored=false` |
| Scorecard | One `[min, max)` bin per characteristic in order. A `nil` fact uses `missing_points`. `total = base_score + Σ points`. Trace per characteristic (value read, bin, points) |
| Matrix | The row that contains the total gives the grade and the decision |
| Precedence (`Precedence`) | hard RAC `REJECT` > matrix `REJECT` > soft RAC `REFER` > matrix `APPROVE`/`REFER` |

**Failures** are not `REJECT`. A scorecard fact that is missing or not a number is a `*ScoringError` (`EVALUATION_ERROR`). A value outside all bins, a score outside all matrix rows, a `nil` without `missing_points`, or a policy that cannot be compiled wraps `ErrPolicyConfiguration` (`POLICY_CONFIGURATION_ERROR`). There is never a default `APPROVE`. A matrix row has no reason code, so a `REJECT`/`REFER` from the matrix adds no reason code (an open decision for RF-014, `docs/M3_NOTES.md`).

**Golden test.** `domain.RunTestCases(compiled, prepare, cases)` runs every test case with the same input validation and feature builder as a real request (`InputPreparer`, filled by the dictionary adapter). `DECISION`: the decision must be the same. Reason codes are compared as a set (an empty list means none). The grade is compared only if it is stated. `INPUT_VALIDATION_ERROR`: the input must be rejected. A technical failure never passes. `ValidatePolicy` runs them only when the static checks are clean. A required test case that fails becomes an issue and blocks submit. An optional case is only reported in `golden_tests`. The input check when saving a test case (`CheckInput`) now uses the feature builder, so the formula precondition (`monthly_income > 0`) applies the same when saving and when executing.

**Not present yet (intentional).** Active version resolution, the evaluate endpoint, and mapping errors to HTTP (RF-014). Run and trace storage and idempotency (RF-015). The `CompiledPolicy` cache (RF-016). The simulator (RF-017). There is no new evaluation endpoint. The only contract change is the `validate` response (Section 13).

### 10.9 Decision API implementation (RF-014)

Status: implemented on branch `feature/RF-014-decision-api`, on top of RF-013. Full decision: `docs/adr/0015-decision-api-and-active-policy-resolution.md`.

**Endpoint.** `POST /api/v1/decisions/evaluate` (permission `decision:evaluate`, `API_CONSUMER` only). The Goravel route and controller (`controllers.DecisionController`) only map HTTP. The use case is in the `decision` module (`EvaluationService`) and knows only the `PolicyResolver`/`ResolvedPolicy` ports. The adapter `decision/infrastructure.PolicyResolver` calls `PolicyService.ActiveVersion`, `ParseSnapshot`, `CompilePolicy`, and `dictionary.BuildFacts`. Body: `application_id`, `product_code`, `applicant` (other top-level keys are rejected).

**Active policy.** The table `policy.active_policy_bindings` (`package_id` primary key, unique `policy_version_id`) points to the `ACTIVE` version. A trigger rejects a pointer to a version that is not `ACTIVE` or that belongs to another package. Resolution reads one row, checks the product, and verifies the snapshot checksum. Evaluation uses that frozen snapshot and does not read the content tables, so a publish while a request is running does not change the version in use (Section 9.3). `DRAFT` and `PENDING_APPROVAL` versions are never evaluated. Because approval and atomic publish are M4, in development the active version is created by `DemoActivePolicySeeder` (only `APP_ENV` local/testing, through `db:seed`). This is a shortcut that Section 17 allows. The demo draft is submitted through `PolicyService.Submit` (full validation and golden tests must pass), then `PENDING_APPROVAL -> APPROVED -> ACTIVE` and the binding happen in one transaction. No production endpoint or use case bypasses approval.

**Input.** The pipeline of Section 10.1: validation and normalization against the snapshot's dictionary, then the feature builder (Section 8.2). Decimal values are strings. A JSON number for money is rejected (`invalid_type`). An `applicant` key that is not a dictionary variable is rejected (`unknown_variable`). A derived value is rejected (`derived_not_allowed`). All problems are reported at once, with path `applicant.<variable>`, `422 INPUT_VALIDATION_ERROR`.

**Success response (`200`).** `application_id`, `product_code`, `policy_version` (`id`, `number`, `checksum`), `status` `COMPLETED`, `final_decision`, `risk_grade` and `total_score` (null if the RAC rejects before scoring), `reason_codes`, `refer_flag`, `derived_features` (display value, exact value, formula version and text), `rac_results` (per rule: order, code, reason code, action, passed or not, input values used), `rac_not_evaluated`, `base_score`, `score_breakdown` (characteristic, variable, value, bin as label and order, points), and `matrix`. Deviations from the example in Section 13.3: `policy_version` is an object, `bin` is a label, there is no `decision_id` (RF-015), and there is no `execution_ms` (a value that changes on every call breaks a repeatable response).

**Error mapping (Section 10.5, 13.4).** 401 `UNAUTHENTICATED`; 403 `FORBIDDEN`; 404 `PRODUCT_NOT_FOUND`; 409 `POLICY_NOT_ACTIVE` (product inactive or without an active version); 422 `INPUT_VALIDATION_ERROR`; 500 `POLICY_CONFIGURATION_ERROR` (unsupported snapshot, policy that cannot be compiled, value outside all bins or matrix rows) and `EVALUATION_ERROR` (missing fact, division by zero); 500 `INTERNAL_ERROR` for other failures. A technical failure never becomes `REJECT`, and an error response contains no decision. The cause appears only in `error.log`.

**Not present yet at RF-014 (historical).** *(Run and trace storage, `decision_id`, `GET /decisions/{decision_id}`, `Idempotency-Key`, and locking of duplicate requests were added in RF-015; compiled policy cache in RF-016; real publish in RF-018..RF-020; scoped `api_clients` and per-product limits in Phase 3, ADR 0032.)*

### 10.10 Decision persistence and idempotency implementation (RF-015)

Status: implemented on branch `feature/RF-015-decision-persistence`, on top of RF-014. Full decision: `docs/adr/0016-decision-persistence-and-idempotency.md`.

**Tables** (schema `decision`, all append-only: triggers reject `UPDATE` and `DELETE`):

| Table | Content |
|---|---|
| `requests` | `client_id`, `idempotency_key`, `request_hash` (SHA-256); unique `(client_id, idempotency_key)` |
| `runs` | the stored decision: `application_id`, `product_code`, `policy_version_id`, `policy_checksum`, `input_snapshot` (JSONB, the normalized input), `final_decision`, `risk_grade`, `total_score`, `reason_codes`, `outcome` (JSONB, the whole result and trace), `created_at`; one run per request |
| `rule_traces` | one row per RAC rule evaluated: order, rule code and reason, action, expression, passed or not, input used |

An insert trigger on `runs` makes sure `policy_checksum` equals the checksum of the version it names and that the version is `ACTIVE` or `ARCHIVED`, so every decision can be tied to the frozen snapshot that made it (Section 7.2). Indexes: `(application_id, created_at DESC)`, `(policy_version_id, created_at DESC)`, `(client_id, created_at DESC)` (Section 7.3).

**Flow of one request** (`EvaluationService.Evaluate`, one transaction; the response is sent after commit, Section 13.5): validate the envelope and key without touching the database. Compute the canonical request hash. Claim the key with `INSERT ... ON CONFLICT DO NOTHING`. If the key already exists and the hash differs, `409 IDEMPOTENCY_CONFLICT`. If the hash is the same, the stored decision is returned without evaluation and without reading the policy (header `Idempotent-Replayed: true`). If the key is new: resolve the active policy (Section 10.9), evaluate, and store the run and trace.

**Concurrent duplicates.** A second insert with the same key waits for the first transaction. After a commit it finds the row and returns the same decision. After a rollback it becomes the owner. There are never two runs for one key. The wait limit is the request timeout. Tested with 12 goroutines (same key and same request: one run, 11 replays; same key and different payload: one winner, the rest replay or conflict; different keys: all evaluated), repeated eight times.

**What is not stored.** Invalid input, an unknown product, no active policy, and a technical failure roll back the transaction together with its key claim, so the key stays free and a corrected retry is evaluated. The statuses `RECEIVED` and `FAILED` (Section 10.5) are states inside the transaction or in the error response, not rows.

**Contract.** `Idempotency-Key` is required (`422`, field `Idempotency-Key`). The evaluation response adds `decision_id` (UUID) and `created_at`. `GET /decisions/{decision_id}` (permission `decision:read`) returns the same response. A consumer reads only decisions of its own requests, an auditor reads all, and anyone else gets 404 `DECISION_NOT_FOUND`. *(Phase 3, ADR 0032, added scoped `identity.api_clients` + `identity.api_client_products` and caller-scoped `GET /decisions`.)*

**Not present yet at RF-015 (historical).** Retention policy (Section 7.4). *(Monthly range-partitioned archive tables were added in Phase 2 / ADR 0031; audit search in RF-022; scoped API clients with per-product limits in Phase 3 / ADR 0032; policy cache in RF-016.)*

### 10.11 Compiled policy cache implementation (RF-016)

Status: implemented on branch `feature/RF-016-policy-cache`, on top of RF-015. Full decision: `docs/adr/0017-compiled-policy-cache.md`. It implements Section 10.6.

**Flow per decision.** (1) `PolicyService.ActiveReference` reads the product and one small join query (binding, version, package, product, without the snapshot column) and returns an `ActiveRef` (id, number, status, checksum). The pointer is read on **every** decision, inside the decision transaction. (2) `PolicyResolver` looks up `(VersionID, Checksum)` in the cache. (3) Only on a miss: `PolicyService.LoadActiveSnapshot` reads the version row (rejecting a status other than `ACTIVE`/`ARCHIVED`, a checksum different from the reference, or a snapshot that does not match its checksum), then `ParseSnapshot`, `CompilePolicy`, and building `resolvedPolicy`. The result is immutable and shared by all requests.

**Cache** (`decision/infrastructure/policy_cache.go`): LRU with 64 entries, no invalidation, no Redis. Simultaneous misses for one key share one load (single-flight). The leader loads with the context and transaction of its caller. If the leader is cancelled while a waiter is still alive, the waiter takes over. A waiter whose context ends stops waiting. A panic in the loader releases all waiters. Stored: the compiled policy and errors that are deterministic for the version (`ErrPolicyConfiguration`), so a broken version costs one load. Not stored: temporary failures.

**Correctness after publish.** Because the pointer is read on every decision and the key is immutable, a publish (RF-020: the binding moves to the new version, the old version becomes `ARCHIVED`) is visible to the next decision without invalidation. A run that has already resolved the old version holds that version's immutable object and finishes its evaluation with it (Section 9.3, 10.6). An idempotency replay does not touch the policy (Section 10.10). A deactivated product or a revoked binding is visible immediately because it is read again. In M3, publish is done by hand in tests (SQL: `APPROVED`, `ACTIVE`, move the binding, `ARCHIVED`), the same sequence that RF-020 will use.

**Informal measurement** (`BenchmarkResolveAndEvaluate`, one machine, no database latency, not a baseline): about 133 µs per decision with a warm cache versus about 571 µs when compiled every time. Evidence from the query log on the real stack: the first decision runs one snapshot read query (`policy_versions`), and later decisions do not.

**Not present yet (intentional).** Cache warm-up at start. *(Cache metrics in `GET /metrics` and `lock_timeout` for waiting duplicates were added in RF-023, Section 15.5.)* A cache for draft versions or simulation intentionally does not exist: the simulator (RF-017, Section 10.12) does not use it.

### 10.12 Policy simulator implementation (RF-017)

Status: implemented on branch `feature/RF-017-policy-simulator`, from `main` (which already contains M3). Full decision: `docs/adr/0018-policy-simulator.md`. It implements Section 12.

**Endpoint.** `POST /api/v1/policy-versions/{version_id}/simulate`, permission `policy:simulate` (`RISK_ANALYST` only; this permission already exists in the matrix of Section 4). Body `{"applicant": {...}}`. Other top-level keys are rejected. The version may have any status: draft (the content stored at the time of the request), `PENDING_APPROVAL`, `ACTIVE`, or `ARCHIVED`.

**The same evaluation core.** The `simulation` module (`application.Service`, port `Source`) loads the version content through `PolicyService.LoadForSimulation` (read-only: no lock, no write, no reading of the active binding) and compiles it with `decision/infrastructure.NewEvaluablePolicy`, the function that the Decision API resolver also uses for frozen snapshots. Input validation against that version's dictionary, the feature builder, RAC, scorecard, matrix, and precedence (Section 10.1) are therefore one body of code. The response is built with the same function as the decision response (`toOutcomeResponse`), and its OpenAPI schema references the `DecisionResult` properties, so the two cannot drift apart. Tested: for five applicants, the simulation of the active version is exactly equal to the decision in every trace field.

**No side effects (Section 12).** No rows in `decision.requests`, `decision.runs`, or `decision.rule_traces`. No `Idempotency-Key` (the same request may be repeated and gives the same result). `active_policy_bindings` and the version row do not change. The compiled policy cache is neither read nor filled, because a draft has no immutable key (Section 10.11). Every simulation compiles the content it reads, so an edit to the draft is visible on the next call. A production decision for the same applicant still uses the active version (tested with a stricter draft).

**Success response (`200`).** `status` `SIMULATED`, `stored` `false`, `policy_version` (`id`, `number`, `status`, `product_code`, `scope`, and a `checksum` that is `null` for a draft), then the same trace fields as a decision: `final_decision`, `risk_grade`, `total_score`, `reason_codes`, `refer_flag`, `derived_features`, `rac_results`, `rac_not_evaluated`, `base_score`, `score_breakdown`, `matrix`. There is no `decision_id`, `created_at`, `application_id`, or top-level `product_code`, because nothing is stored.

**Error mapping.** 401; 403 (without `policy:simulate`); 404 `POLICY_VERSION_NOT_FOUND` (including an id that is not a UUID); 422 `INPUT_VALIDATION_ERROR` (invalid applicant data, the full list with path `applicant.<variable>`, same as a decision; also a missing `applicant`, one that is not an object, or one with more than 100 keys); and **422 `POLICY_NOT_EVALUABLE`** for a version that cannot be evaluated yet: a draft without a scorecard or matrix, a matrix that does not cover the score range, an expression that no longer compiles, or a value outside all bins. `message` states the cause, because the draft content belongs to the analyst. This code is new and intentionally different from the decision, which maps similar failures to 500 (`POLICY_CONFIGURATION_ERROR`, `EVALUATION_ERROR`): on an active policy that is a server error, on a draft it is an error the caller can fix. None of them becomes a decision. Other failures are 500 `INTERNAL_ERROR`.

**Logging.** The request and response bodies of the simulate route never enter `activity.log`: `logging.BodyWithheld` now also withholds every path of the form `/api/v1/policy-versions/.../simulate`, including paths with an empty id that match no route. Other `policy-versions` routes are still logged with redaction. This closes SEC-04 for the simulator.

**Not present yet (intentional).** Batch simulation over all stored test cases (`POST .../validate` already runs them, Section 9.9), simulation over a set of inputs or historical data (v1.1, Section 21), comparing results with the active version (diff, RF-021), and simulation audit events (RF-022).

---

## 11. Parameterized Multi-Level Approval

### 11.1 Example configuration

| Step | Name | Required role | Min distinct approvers |
|---|---|---|---|
| 1 | Risk Lead Review | `RISK_APPROVER` (`RISK_LEAD` scope) | 1 |
| 2 | Head of Risk Review | `RISK_APPROVER` (`HEAD_OF_RISK` scope) | 1 |

The engine does not hardcode the number of tiers. The workflow master can have 1..N steps. The MVP implementation uses **sequential tiers**. Conditional tier skip is deferred.

### 11.2 Application lifecycle

```mermaid
flowchart TD
  A[Maker submits draft] --> B[Freeze policy checksum + workflow version]
  B --> C[Step 1 Pending]
  C --> D{Authorized action?}
  D -->|Reject| R[Close request as REJECTED]
  D -->|Approve| E{Quorum reached?}
  E -->|No| C
  E -->|Yes| F{More steps?}
  F -->|Yes| G[Advance step] --> C
  F -->|No| H[Atomic final approve + publish]
```

### 11.3 Approval invariants

- `submitted_by != actor_id` in all steps.
- Role+scope must be correct **based on server-side identity**, not on an `actor_role` value sent by the client.
- One actor may have only one valid approval on one step. Unique approvers are counted for quorum.
- Only the active step accepts actions.
- An approval request uses the workflow version snapshot. A change to the workflow master does not affect a request that is already running.
- If two approvers press the button at the same time: transaction locking + unique constraints produce the quorum and the transition **exactly once**.
- The maker cannot edit the draft while it is pending. A rejected request stays on record, and a revision creates a new draft/submission.
- The approval workflow configuration itself needs a restricted admin permission and an audit. Layered approval of the workflow configuration can be an enhancement if needed.

### 11.4 Changes an approver can review

The system provides a `change_summary` and the differences against the active policy:

- Added/modified/removed RAC rules.
- Changes to scorecard characteristic/bin/points.
- Changes to matrix boundaries/grade/decision.
- Changes to the input dictionary/derived formula.
- Regression test results (pass/fail) and a summary of the simulation impact.

*(Implemented in RF-021, Section 11.8.)*

### 11.5 Approval workflow configuration implementation (RF-018)

Status: implemented on branch `feature/RF-018-approval-workflow-config`, on top of RF-017. Full decision: `docs/adr/0019-approval-workflow-configuration.md`.

**Model.** One *workflow* (`approval.workflow_definitions`) per product and policy scope (unique `(product_id, policy_scope)`, default scope `DEFAULT`, same as the policy package). A workflow has *versions* numbered 1, 2, 3, ... (`approval.workflow_versions`, unique per `(definition_id, version_number)`), and each version is an ordered list of *steps* (`approval.workflow_steps`, key `(version, step_order)`). A step stores `name` (single line, unique per version, case-insensitive), `required_role`, `required_scope` (optional), and `min_approvers` (quorum of **distinct** approvers, 1 to 5, default 1). The number of steps is 1 to 10. Steps run sequentially (Section 11.1), and conditional skip is deferred. The *current version* is the highest-numbered version. `WorkflowService.CurrentVersion(product, scope)` is the contract that submit (RF-019) will use to choose the version to pin.

**Role and scope.** `required_role` must be a role that holds `approval:act` (today only `RISK_APPROVER`, taken from the identity permission matrix through `identitydomain.ApproverRoles`), so a configuration can never hand approval to the maker (`RISK_ANALYST`) or to the admin who configures it (`not_an_approver_role`). The approval scope is a fixed vocabulary in identity (`RISK_LEAD`, `HEAD_OF_RISK`; `identitydomain.ApprovalScope`), and `null` means every holder of the role. Assigning scopes to users and checking them against server-side identity (Section 11.3) come with RF-019.

**Immutability.** The configuration is append-only: triggers reject `UPDATE` and `DELETE` on all three tables. The insert trigger rejects steps for a version that was not created in the same transaction (`created_at = now()`), so a stored version cannot get a new tier. A deferred constraint trigger rejects the commit of a version without steps. Changing a workflow means a new version. A request that pinned an old version is not affected (Section 11.3). A new version whose steps are exactly the same as the current version is not stored (`200` with the current version). Version numbering is serialized with `FOR UPDATE` on the workflow row. Concurrent duplicate workflow creation produces exactly one (unique + `ON CONFLICT DO NOTHING`, the rest get `409`).

**Endpoints** (Section 13.1): `GET`/`POST /approval-workflows`, `GET /approval-workflows/{workflow_id}`, `POST /approval-workflows/{workflow_id}/versions`, `GET /approval-workflow-versions/{workflow_version_id}`. Writing: `workflow:manage` (`ADMIN` only, Section 4 and 11.3 "restricted admin permission"). Reading: `approval:read` (approver, auditor) **or** `workflow:manage` (the `RequireAnyPermission` middleware; OpenAPI `x-required-permission` plus `x-alternative-permissions`, tested by `ContractBehaviourTestSuite` for every demo role). Errors: `404 APPROVAL_WORKFLOW_NOT_FOUND`, `404 APPROVAL_WORKFLOW_VERSION_NOT_FOUND`, `409 APPROVAL_WORKFLOW_CONFLICT`, `422 INPUT_VALIDATION_ERROR` (all problems at once, path `steps[i].<field>`; product `unknown_product`/`product_inactive`).

**Demo data.** `DemoWorkflowSeeder` (only `APP_ENV` local/testing, through `db:seed`) creates the workflow `KTA_DEMO`/`DEFAULT` version 1 with the two steps of Section 11.1 (`Risk Lead Review`/`RISK_LEAD`, `Head of Risk Review`/`HEAD_OF_RISK`, one approver each). An existing workflow is not touched.

**Not present yet (intentional).** *(Approval requests, actions, the state machine, self-approval prevention, unique votes, and assigning scopes to users were added in RF-019, Section 11.6.)* Atomic publish (RF-020). Diff and review (RF-021). Audit events for workflow changes have been written since the M4 review (`APPROVAL_WORKFLOW_CREATED`, `APPROVAL_WORKFLOW_VERSION_CREATED`), and their search comes in RF-022. Layered approval of the workflow configuration itself (an enhancement, Section 11.3). A default workflow for a product without a configuration (submit without a workflow has been rejected since RF-019).

### 11.6 Approval state machine implementation (RF-019)

Status: implemented on branch `feature/RF-019-approval-state-machine`, on top of RF-018. Full decision: `docs/adr/0020-approval-state-machine.md`. It implements Section 11.2, 11.3, and 14.1 up to, but not including, publish.

**Submit opens a request.** `POST /policy-versions/{version_id}/submit` is now served by the `approval` module (`RequestService.Submit`). In one transaction, the version is read and the current workflow of its product + scope is looked up (`409 APPROVAL_WORKFLOW_NOT_CONFIGURED` if there is none). The draft is validated and frozen by `PolicyService.Submit` (full validation and golden tests as before). Then one `approval.requests` row is created that pins `policy_version_id`, `policy_checksum`, and `workflow_version_id`, with status `PENDING` at step 1. If any of these fails, everything is cancelled and the draft stays `DRAFT`. The policy module does not know about approval. Approval calls policy through the `PolicyGateway` port. `PolicyService.Submit` without a request is used only by the development shortcut `DemoActivePolicySeeder`.

**State machine** (`approval/domain.Decide`, pure). For one action, these checks run in order: the request is open (`409 APPROVAL_REQUEST_CLOSED`); the `step` sent, if any, is the active step (`409 APPROVAL_STEP_NOT_ACTIVE`); the actor is not the submitter (`403 SELF_APPROVAL_FORBIDDEN`, also for a user who holds the analyst and approver roles at once); the actor has not yet acted on this request (`409 APPROVAL_ALREADY_GIVEN`); the actor holds the step's role and, if one is stated, its scope (`403 APPROVER_NOT_ELIGIBLE`). `REJECT` (`comment` required) closes the request as `REJECTED` and the policy version becomes `REJECTED`. Revision is through clone. `APPROVE` counts toward the step quorum (distinct approvers). When it is reached, the next step becomes active. After the last step, the request is closed as `APPROVED` and the version becomes `APPROVED` (`PolicyService.ConcludeReview`, only if the version checksum is still the same as the one submitted, Section 9.3). One person acts at most once per request, so one approver never fills two tiers. This is stricter than the "one approval per step" of Section 11.3. It was chosen because the purpose of multi-level approval is to have a different person per tier.

**Server-side identity.** The approval role and scope are read from the database on every request (`identity.user_approval_scopes`, new; `Principal.ApprovalScopes`). The action body cannot claim a role (other keys are rejected as `not_allowed`). `GET /auth/me` shows `approval_scopes`. The demo seeder gives `demo_approver_1` the scope `RISK_LEAD` and `demo_approver_2` the scope `HEAD_OF_RISK`.

**Concurrency.** `Act` locks the request row (`FOR UPDATE`) for the transaction, so concurrent actions are decided in sequence and the quorum and the transition happen exactly once. Tested: four concurrent approvers on a step with quorum 2 produce two actions and two `409 APPROVAL_REQUEST_CLOSED`. Six concurrent actions from one approver produce one. Unique `(request_id, actor_id)` is the last safeguard. Concurrent submits of one draft open exactly one request (the row lock of the version, owned by policy, and unique `policy_version_id`).

**Database.** `approval.requests`: one per version. It is opened only for a `PENDING_APPROVAL` version with the same checksum, `PENDING` at step 1. Only `status`, `current_step`, and `closed_at` change. The step only moves forward. A closed request no longer changes. There is no `DELETE`. `approval.actions`: append-only. It rejects an action if the actor is the submitter, if the step is not the active step of an open request, or if it is a `REJECT` without a comment. Indexes of Section 7.3: `(status, submitted_at)`, `current_step`.

**Endpoints** (Section 13.1): `GET /approval-requests` (filters `status`, `product_code`), `GET /approval-requests/{request_id}`, `POST /approval-requests/{request_id}/actions`. Read: `approval:read` (approver, auditor) or `policy:submit` (the analyst follows their own submissions). Actions: `approval:act`. The request response contains the policy version and checksum, the pinned workflow version, the steps with `state` (`WAITING`, `ACTIVE`, `APPROVED`, `REJECTED`, `NOT_REACHED`) and the approval count, and all actions.

**Not present yet (intentional).** *(Atomic publish on the last approval was added in RF-020, Section 11.7.)* Diff and change summary for reviewers (RF-021). Audit events (RF-022). Withdrawal of a submission by the maker. A limit of one open request per policy package. Granting scopes through the API (seeder/SQL only).

### 11.7 Atomic publish implementation (RF-020)

Status: implemented on branch `feature/RF-020-atomic-publishing`, on top of RF-019. Full decision: `docs/adr/0021-atomic-publishing.md`. It implements Section 9.2 (`APPROVED --> ACTIVE`, `ACTIVE --> ARCHIVED`), 9.3, and 9.4.

**One transaction.** The `APPROVE` action that completes the last step (`RequestService.Act`) runs the following inside the transaction that already holds the request row lock: save the action; version `PENDING_APPROVAL -> APPROVED` (`PolicyService.ConcludeReview`, checksum checked); `PolicyService.Publish`; audit event; close the request as `APPROVED`. `Publish` locks the version row, the policy package row, and the binding row (`FOR UPDATE`). It checks that the version is `APPROVED` with the approved checksum, and that the snapshot is verified and can be parsed and compiled (`ParseSnapshot`, `CompilePolicy`; a policy that fails to compile never becomes active, `409 POLICY_NOT_PUBLISHABLE`). Then it archives the previous active version (`ACTIVE -> ARCHIVED`), activates the new version (`APPROVED -> ACTIVE`), and moves `policy.active_policy_bindings` (with `activated_by` and `activated_at`). Any failure, including writing the audit, cancels everything: the last action is not recorded and the request stays open at the last step. No "approved but not yet published" state is left behind. `APPROVED` exists only inside the transaction.

**Older version.** Publishing a version with a lower number than the active version is rejected with `409 POLICY_VERSION_SUPERSEDED` (the request stays open and the approver rejects it). A rollback is a new version cloned from an older good version, through approval again (Section 6.3). A historical version is never reactivated in place.

**Concurrency.** The package row lock serializes publish within one package. Two concurrent last approvals for two versions produce exactly one `ACTIVE` version, the newer one (tested). A decision that runs during a publish uses one whole version, old or new, with its own checksum, without error (tested with 16 concurrent decisions). The publish is visible to the next decision without cache invalidation (Section 10.6, 10.11). Lock order: request (approval), package, version, binding (policy), the same as `Clone` (M4 review: a version-first order can deadlock with clone). The database also enforces one `ACTIVE` version per package (partial unique index `policy_versions_one_active_key`, M4 review).

**Audit.** The table `audit.events` (append-only; triggers reject `UPDATE`/`DELETE`; index `(aggregate_type, aggregate_id, occurred_at)` of Section 7.3) and the `audit` module (`application.Recorder`). Publish writes `POLICY_VERSION_PUBLISHED` for `POLICY_VERSION` with the actor (the last approver) and identifier data only: request, package, product, scope, version number, checksum, workflow version, archived version. It never includes applicant data (Section 7.4). Approval calls audit through the `AuditTrail` port.

**Contract.** There is no new operation (still 41). The action response is still the request. The policy version is now `ACTIVE` and the previous version `ARCHIVED` (`GET /policy-versions/{version_id}`). New error codes on the action: `409 POLICY_VERSION_SUPERSEDED`, `409 POLICY_NOT_PUBLISHABLE`. OpenAPI 0.17.0.

**Development shortcut.** `DemoActivePolicySeeder` now uses the same `ConcludeReview` and `Publish` (without an approval request and without an audit event), so only one body of code moves the binding.

**Not present yet (intentional).** Scheduled activation (Section 9.2, needs a separate operation with retry). Audit search (RF-022). Audit for approval actions other than publish (RF-022). The metric `policy_publish_total` *(added in RF-023, Section 15.5)*. The diff for reviewers was added in RF-021 (Section 11.8).

### 11.8 Policy diff and approval review implementation (RF-021)

Status: implemented on branch `feature/RF-021-policy-diff-review`, on top of RF-020. Full decision: `docs/adr/0022-policy-diff-and-review.md`. It implements Section 11.4.

**Pure diff.** `policy/domain.CompareVersions(base, target)` compares the content of two versions by part: RAC rules (key `rule_code`: order, expression, action, reason code, description), the scorecard (base score; characteristics by code: variable, `missing_points`, description, order; bins by order: bounds, points, label), decision matrix rows (by order: bounds, grade, decision, label), data dictionary variables (by code: origin, type, unit, required, nullable, scale, range, definition version; and schema version), and test cases (by code: required, canonical input, expectation, description). Each value is text exactly as stored. The result is `ADDED`/`REMOVED`/`MODIFIED` per item with before/after fields, counts per part, and a `change_summary` with one line per change. Derived feature formulas live in code (Section 8.2), so they are never a diff item.

**Comparison** (`PolicyService.Compare(target, base)`, read-only). Any version can be compared with another version of the same package. Without a base: the active version. If the target is the active version or none is active, the version it was cloned from (`based_on_version_id`). If there is neither, there is no base (`NONE`, everything is `ADDED`). The response adds the full validation report of the target with the golden test results (same as `validate`) and the **simulation impact**: each test case of the target is run with the base and the target, using the same evaluation core (`CompilePolicy`, `RunTestCases`). A case whose decision, grade, or reason codes differ is marked `changed`. A draft that cannot be evaluated yet still gets a diff, with `impact.available: false` and the reason.

**Endpoints** (Section 13.1): `GET /policy-versions/{version_id}/diff?base_version_id=` (permission `policy:read`; a base from another package gives `422 not_in_policy`) and `GET /approval-requests/{request_id}/review` (permission `approval:read` or `policy:submit`): the request together with the comparison of the submitted version against the version active at the time of the call. Neither writes anything.

**Not present yet (intentional).** Simulation impact over historical data or a large sample (v1.1, Section 21). A textual diff per expression line. Storing the review summary with the request. Comments per item.

### 11.9 Audit search and approval history implementation (RF-022)

Status: implemented on branch `feature/RF-022-audit-endpoints`, from `main` (M4 is already merged). Full decision: `docs/adr/0023-audit-search.md`. It implements Section 7.4 and scenario number 9 of Section 4.

**Approval events.** In the same transaction as its change, `RequestService` now writes three events for the aggregate `APPROVAL_REQUEST` (id = request id): `APPROVAL_REQUEST_OPENED` on submit (actor: the submitter; data: policy version, number, checksum, product, scope, workflow version), `APPROVAL_ACTION_RECORDED` for each `APPROVE`/`REJECT` (actor: the approver; data: policy version, step, action, request status afterwards), and `APPROVAL_REQUEST_CLOSED` when the request is closed (data: version, checksum, final status). The last approval still writes `POLICY_VERSION_PUBLISHED` for `POLICY_VERSION` between the two. The approver's comment is free text and is not copied into the event. It stays in `approval.actions`. A failure to write the event cancels the submit or the action. This closes M4-ARC-01.

**Event search.** `GET /audit/events` (`audit` module, `application.SearchService`, adapter `infrastructure.EventSearch`): filters `action`, `aggregate_type`, `aggregate_id`, `actor_id`, `from` (inclusive), `to` (exclusive), `order` (`desc` default, `asc`), `page`, `per_page`. The actor appears as id and username. `data` passes through `logging.RedactMap` when read, so sensitive keys never come out. Ordering is `occurred_at, seq`. The column `audit.events.seq` (identity, migration `20261202000001`) keeps events of one transaction in order (M4-REL-03 for events). The approval history of one request: `aggregate_type=APPROVAL_REQUEST&aggregate_id=<id>&order=asc`.

**Outcome history.** `GET /audit/decisions` (`decision` module, `application.HistoryService`, `DecisionRepository.Search`): filters `application_id`, `product_code`, `final_decision`, `policy_version_id`, `from`, `to`, `page`, `per_page`, newest first. Each row contains the decision id, application, product, policy version (id, number, checksum), final decision, grade, score, and reason codes. There is no applicant input and no trace (the query does not read `input_snapshot`, `outcome`, or `rule_traces`). The trace of one decision is still `GET /decisions/{decision_id}`. The body of this route does not enter `activity.log`.

**Permissions and contract.** Both use `audit:read` (`AUDITOR` only; the permission is already in the matrix). An invalid parameter gives `422 INPUT_VALIDATION_ERROR` with `details[]`. OpenAPI 0.19.0, 45 operations. Postman is regenerated. There is no new path parameter, so there is no new Postman variable.

**Not present yet (intentional).** Events for evaluate, decision reads, and simulation (SEC-07; this adds a write to the hot path, to be decided after the RF-024 measurement). Events for requests opened before RF-022 (no backfill). Audit export. Retention and partitioning of `audit.events`. A single index `decision.runs (created_at)` for searches without a filter (measured in RF-024).

---

## 12. Policy Simulator & Regression Testing

The simulator uses the **same evaluation core** as production evaluation, but:

- It uses a specific draft policy/version.
- It does not replace the active policy binding.
- It does not create a production decision transaction or affect approval metrics.
- It returns the details of rules, score breakdown, grade, final decision, and reason codes.
- It provides stored test cases with input and expected result, for checks before submit.

**Minimum golden cases for `KTA_DEMO`:**

1. Happy path with result `APPROVE`.
2. `age_years` below the RAC threshold → hard reject.
3. `is_blacklisted=true` → hard reject.
4. A soft RAC fail condition → `REFER` even if the scorecard is high enough.
5. Total score exactly on each matrix boundary.
6. A `null` value / missing input / wrong type → validation error.
7. `monthly_income=0` → validation error, no division by zero.
8. Score bin overlap / matrix gap → the policy fails validation.
9. A draft simulation does not affect production decisions of the active version.
10. Re-evaluation against the same input & policy snapshot produces the same output.

**Implementation status.** The single-applicant simulator (`POST /policy-versions/{version_id}/simulate`) exists since RF-017 (Section 10.12). Case 9 is tested by `TestSimulatingADraftWritesNothingAndLeavesTheActivePolicyAlone`, and case 10 by `TestSimulationIsRepeatableAndNeedsNoIdempotencyKey`. Stored test cases are run by `validate` and submit (RF-013). *(Since RF-024, all ten cases run over HTTP in `tests/feature/golden_test.go`, Section 16.3.)*

---

## 13. API Contracts (Conceptual v1)

Business base path: `/api/v1` (health and docs are outside the prefix). All admin endpoints require authentication and RBAC. The decision API uses an authenticated API consumer. **Routes are registered through the Goravel Router with the Fiber HTTP driver**. Handlers use the Goravel HTTP contracts, not `fiber.Ctx` directly. **The running source of truth:** `api/openapi/openapi.yaml` (OpenAPI 3.1) is served by Swagger UI and is the source for Postman generation. The policy examples and future endpoints below remain a **design contract**, not an implementation. See [Section 5.6](#56-swagger-ui-openapi-and-postman-collection).

### 13.1 Endpoint inventory

**Implemented (Milestone 1):** the following eight operations are on `main` at commit `07e9ebea` and are listed in `routes/api.go` and in OpenAPI 3.1. Swagger UI and the Postman Collection covering all eight (DX-001) are on branch `fix/M1-hardening`, waiting to be merged into `main`.

| Method | Absolute path | Auth / Permission |
|---|---|---|
| `GET` | `/health/live` | Public / health probe |
| `GET` | `/health/ready` | Public / DB readiness |
| `POST` | `/api/v1/auth/login` | Public / obtains a JWT |
| `GET` | `/api/v1/auth/me` | Bearer / current user |
| `GET` | `/api/v1/products` | Bearer + `product:read` |
| `POST` | `/api/v1/products` | Bearer + `product:write` |
| `GET` | `/api/v1/products/{code}` | Bearer + `product:read` |
| `PATCH` | `/api/v1/products/{code}` | Bearer + `product:write` |

**Implemented (Milestone 2, RF-005, branch `feature/RF-005-data-dictionary`):** four data dictionary operations. With these, OpenAPI, Swagger UI, and the Postman Collection cover 12 operations. Design in Section 8.1.

| Method | Absolute path | Auth / Permission |
|---|---|---|
| `GET` | `/api/v1/dictionary/variables` | Bearer + `dictionary:read` (filters `origin`, `schema_version`, paging) |
| `POST` | `/api/v1/dictionary/variables` | Bearer + `dictionary:write` |
| `GET` | `/api/v1/dictionary/variables/{variable_code}` | Bearer + `dictionary:read` |
| `PATCH` | `/api/v1/dictionary/variables/{variable_code}` | Bearer + `dictionary:write` (creates a new version) |

The initial design had only `GET` + `POST` ("Browse/create variable definitions"). It was extended with `GET {variable_code}` and `PATCH` because a versioned definition must be changeable without overwriting history. There is no `DELETE`: policies reference variables and variables are never deleted.

**Implemented (Milestone 2, RF-006, branch `feature/RF-006-policy-package-version-model`):** seven policy package and version operations. OpenAPI, Swagger UI, and the Postman Collection total 19 operations. Design in Section 9.5.

| Method | Absolute path | Auth / Permission |
|---|---|---|
| `GET` | `/api/v1/policies` | Bearer + `policy:read` (filter `product_code`, paging) |
| `POST` | `/api/v1/policies` | Bearer + `policy:write`; creates the package and draft version 1 |
| `GET` | `/api/v1/policies/{policy_id}` | Bearer + `policy:read`; the package with all its versions |
| `POST` | `/api/v1/policies/{policy_id}/clone` | Bearer + `policy:write`; a new draft as a copy |
| `GET` | `/api/v1/policy-versions/{version_id}` | Bearer + `policy:read`; snapshot and checksum once frozen |
| `PATCH` | `/api/v1/policy-versions/{version_id}` | Bearer + `policy:write`; `DRAFT` only |
| `POST` | `/api/v1/policy-versions/{version_id}/submit` | Bearer + `policy:submit`; freezes the draft |

Differences from the planning table: `{id}` in `/policies/{id}/clone` is the **package** id (with an optional `source_version_id` in the body). `GET /policies/{policy_id}`, and `GET` and `PATCH /policy-versions/{version_id}`, were added because a draft must be readable and editable before submit. `ADMIN` does not have `policy:read` (permission matrix in Section 4), so an admin cannot read policies.

**Implemented (Milestone 2, RF-007, branch `feature/RF-007-rac-management`):** two RAC operations. OpenAPI, Swagger UI, and the Postman Collection total 21 operations. Design in Section 9.6.

| Method | Absolute path | Auth / Permission |
|---|---|---|
| `GET` | `/api/v1/policy-versions/{version_id}/rac-rules` | Bearer + `policy:read`; ordered rules |
| `PUT` | `/api/v1/policy-versions/{version_id}/rac-rules` | Bearer + `policy:write`; replaces the whole list, `DRAFT` only |

**Implemented (Milestone 2, RF-008, branch `feature/RF-008-scorecard-management`):** three scorecard operations. OpenAPI, Swagger UI, and the Postman Collection total 24 operations. Design in Section 9.7.

| Method | Absolute path | Auth / Permission |
|---|---|---|
| `GET` | `/api/v1/policy-versions/{version_id}/scorecard` | Bearer + `policy:read`; `scorecard` is null if none exists yet |
| `PUT` | `/api/v1/policy-versions/{version_id}/scorecard` | Bearer + `policy:write`; replaces the whole scorecard, `DRAFT` only |
| `DELETE` | `/api/v1/policy-versions/{version_id}/scorecard` | Bearer + `policy:write`; deletes the draft scorecard (204) |

`DELETE` was added beyond the plan (`GET`/`PUT`) because a cloned draft inherits the scorecard of its source and must be able to return to "no scorecard".

**Implemented (Milestone 2, RF-009, branch `feature/RF-009-decision-matrix`):** three decision matrix operations. OpenAPI, Swagger UI, and the Postman Collection total 27 operations. Design in Section 9.8.

| Method | Absolute path | Auth / Permission |
|---|---|---|
| `GET` | `/api/v1/policy-versions/{version_id}/decision-matrix` | Bearer + `policy:read`; with the scorecard `score_range` and `covers_score_range` |
| `PUT` | `/api/v1/policy-versions/{version_id}/decision-matrix` | Bearer + `policy:write`; replaces the whole matrix, `DRAFT` only |
| `DELETE` | `/api/v1/policy-versions/{version_id}/decision-matrix` | Bearer + `policy:write`; deletes the draft matrix (204) |

`DELETE` was added for the same reason as for the scorecard.

**Implemented (Milestone 2, RF-010, branch `feature/RF-010-full-policy-validation`):** three test case and validation operations. OpenAPI, Swagger UI, and the Postman Collection total 30 operations. Design in Section 9.9.

**Contract change in Milestone 3 (RF-013, branch `feature/RF-013-scorecard-matrix-evaluator`):** no new operations (still 30). The response of `POST /policy-versions/{version_id}/validate` gains `golden_tests` (`executed`, `passed`, `failed`, `results[]` containing `case_code`, `required`, `passed`, `actual`, `mismatches`) and an empty `pending_checks` when all checks run. Submit can reject with a new golden test issue. OpenAPI 0.11.0, Postman regenerated. Design in Sections 9.9 and 10.8.

| Method | Absolute path | Auth / Permission |
|---|---|---|
| `GET` | `/api/v1/policy-versions/{version_id}/test-cases` | Bearer + `policy:read`; ordered test cases |
| `PUT` | `/api/v1/policy-versions/{version_id}/test-cases` | Bearer + `policy:write`; replaces the whole list, `DRAFT` only |
| `POST` | `/api/v1/policy-versions/{version_id}/validate` | Bearer + `policy:submit` (Analyst); full validation report for any status, changes nothing |

`GET`/`PUT test-cases` were added beyond the plan because Section 9.1 makes test cases part of the package and validation needs them. `validate` uses `policy:submit` because it is a *dry run* of submit.

**Implemented (Milestone 3, RF-014, branch `feature/RF-014-decision-api`):** one decision operation. OpenAPI 0.12.0, Swagger UI, and the Postman Collection total 31 operations. Design in Section 10.9.
| Method | Absolute path | Auth / Permission |
|---|---|---|
| `POST` | `/api/v1/decisions/evaluate` | Bearer + `decision:evaluate` (API consumer); evaluates one application against the active policy of its product; does not store anything yet |
**Implemented (Milestone 3, RF-015, branch `feature/RF-015-decision-persistence`):** one read operation and a contract change to evaluate. OpenAPI 0.13.0, Swagger UI, and the Postman Collection total 32 operations. Design in Section 10.10.
| Method | Absolute path | Auth / Permission |
|---|---|---|
| `GET` | `/api/v1/decisions/{decision_id}` | Bearer + `decision:read`; an API consumer reads its own decisions, an auditor (`audit:read`) reads all; otherwise 404 |
`POST /decisions/evaluate` now requires the `Idempotency-Key` header, stores the decision, and adds `decision_id` and `created_at` to the response (header `Idempotent-Replayed: true` on replay; `409 IDEMPOTENCY_CONFLICT`).
**Implemented (Milestone 4, RF-017, branch `feature/RF-017-policy-simulator`, from `main`):** one simulator operation. OpenAPI 0.14.0, Swagger UI, and the Postman Collection total 33 operations. Design in Section 10.12.
| Method | Absolute path | Auth / Permission |
|---|---|---|
| `POST` | `/api/v1/policy-versions/{version_id}/simulate` | Bearer + `policy:simulate` (Analyst); evaluates one applicant against any version (draft or frozen) with the Decision API evaluation core; does not store anything |

Differences from the planning table: the path uses `{version_id}` like the other `policy-versions` routes, the body is `{"applicant": {...}}`, and the permission is `policy:simulate`, which already exists in the matrix.

**Implemented (Milestone 4, RF-018, branch `feature/RF-018-approval-workflow-config`, on top of RF-017):** five approval workflow configuration operations. OpenAPI 0.15.0, Swagger UI, and the Postman Collection total 38 operations. Design in Section 11.5.
| Method | Absolute path | Auth / Permission |
|---|---|---|
| `GET` | `/api/v1/approval-workflows` | Bearer + `approval:read` or `workflow:manage`; filter `product_code`, paging; current version per workflow |
| `POST` | `/api/v1/approval-workflows` | Bearer + `workflow:manage` (Admin); product workflow + policy scope with version 1 |
| `GET` | `/api/v1/approval-workflows/{workflow_id}` | Bearer + `approval:read` or `workflow:manage`; the workflow with all its versions |
| `POST` | `/api/v1/approval-workflows/{workflow_id}/versions` | Bearer + `workflow:manage`; next version (201), or the current version if the steps are the same (200) |
| `GET` | `/api/v1/approval-workflow-versions/{workflow_version_id}` | Bearer + `approval:read` or `workflow:manage`; one version with its steps |

These operations are not in the planning table. Section 11.3 asks for workflow configuration with limited admin permission, and RF-018 asks for a versioned tier. The version path parameter is named `workflow_version_id` so it is not confused with the policy `version_id` in Postman.

**Implemented (Milestone 4, RF-019, branch `feature/RF-019-approval-state-machine`, on top of RF-018):** three approval request operations and a contract change to submit. OpenAPI 0.16.0, Swagger UI, and the Postman Collection total 41 operations. Design in Section 11.6.
| Method | Absolute path | Auth / Permission |
|---|---|---|
| `GET` | `/api/v1/approval-requests` | Bearer + `approval:read` or `policy:submit`; filters `status`, `product_code`, paging, newest first |
| `GET` | `/api/v1/approval-requests/{request_id}` | Bearer + `approval:read` or `policy:submit`; pinned steps with state and approval count, all actions |
| `POST` | `/api/v1/approval-requests/{request_id}/actions` | Bearer + `approval:act` (Approver); `APPROVE`/`REJECT` on the active step |

`POST /policy-versions/{version_id}/submit` now also opens an approval request in the same transaction. The response adds `approval_request`, and a product + scope without a workflow is rejected with `409 APPROVAL_WORKFLOW_NOT_CONFIGURED`. `GET /auth/me` adds `approval_scopes`.

**Implemented (Milestone 4, RF-021, branch `feature/RF-021-policy-diff-review`):** two read operations. OpenAPI 0.18.0, Swagger UI, and the Postman Collection total 43 operations. Design in Section 11.8. The diff is not part of `GET /approval-requests/{id}` as the planning table had it, because it loads and evaluates two versions. It is placed in a separate review operation.
| Method | Absolute path | Auth / Permission |
|---|---|---|
| `GET` | `/api/v1/policy-versions/{version_id}/diff` | Bearer + `policy:read`; optional `?base_version_id=` (a version of the same package) |
| `GET` | `/api/v1/approval-requests/{request_id}/review` | Bearer + `approval:read` or `policy:submit`; the request + a comparison with the active version |

**Contract change in Milestone 4 (RF-020, branch `feature/RF-020-atomic-publishing`):** no new operations (still 41). The last approval through `POST /approval-requests/{request_id}/actions` now publishes the version atomically (Section 11.7) and can be rejected with `409 POLICY_VERSION_SUPERSEDED` or `409 POLICY_NOT_PUBLISHABLE`. OpenAPI 0.17.0, Postman regenerated.

**Implemented (Milestone 5, RF-022, branch `feature/RF-022-audit-endpoints`, from `main`):** two read operations. OpenAPI 0.19.0, Swagger UI, and the Postman Collection total 45 operations. Design in Section 11.9. The planned `/audit/...` table was split into two real operations. Approval history is an event search with an aggregate filter, not a third operation.

| Method | Absolute path | Auth / Permission |
|---|---|---|
| `GET` | `/api/v1/audit/events` | Bearer + `audit:read` (Auditor); filters `action`, `aggregate_type`, `aggregate_id`, `actor_id`, `from`, `to`, `order`, `page`, `per_page`; `data` is sanitized |
| `GET` | `/api/v1/audit/decisions` | Bearer + `audit:read` (Auditor); filters `application_id`, `product_code`, `final_decision`, `policy_version_id`, `from`, `to`, `page`, `per_page`; results without applicant input and without trace |

**Implemented (Milestone 5, RF-023, branch `feature/RF-023-observability-security`, on top of RF-022):** one read operation. OpenAPI 0.20.0, Swagger UI, and the Postman Collection total 46 operations. Design in Section 15.5.

| Method | Absolute path | Auth / Permission |
|---|---|---|
| `GET` | `/metrics` | Bearer + `metrics:read` (`ADMIN` at RF-023; `ADMIN` or `METRICS_SCRAPER` since Phase 2 / ADR 0031); process metrics in Prometheus text format; outside `/api/v1` like `/health/*` |

The login, evaluate, simulate, validate, diff, and review operations can now also answer `429 RATE_LIMITED` (with `Retry-After`). Evaluate can answer `503 SERVICE_BUSY` for a duplicate that waits too long. Approval actions can answer `409 APPROVAL_STATE_CONFLICT`.

**Phase 3 additions (PR #27, ADR 0032, `v1.0.0`):** 16 additional operations bringing OpenAPI 3.1, Swagger UI, and the Postman Collection to **62 operations** total: `POST /api/v1/auth/refresh`, `POST /api/v1/auth/logout`, 6 user/role/scope routes under `/api/v1/users*` (`user:manage`), 6 scoped API client routes under `/api/v1/api-clients*` (`user:manage`), `GET /api/v1/decisions` (`decision:read`), and `POST /api/v1/policy-versions/{version_id}/backtest` (`policy:simulate`).

**Next targets (planned, not automatically live):** new operations are added to `openapi.yaml` **only in the related implementation ticket**.

For every operation, you must update **OpenAPI 3.1 → Swagger UI → Postman Collection** in the same PR. The OpenAPI document covers pagination, security per permission, the standard error shape, `X-Request-ID`, `Idempotency-Key` where applicable, and validation messages. Postman is produced with the generator in Section 5.6. Do not mix planned endpoints with endpoints that are already live.

### 13.2 Example decision request

```http
POST /api/v1/decisions/evaluate
Authorization: Bearer <API_CONSUMER_TOKEN>
Idempotency-Key: loan-application-demo-001-v1
Content-Type: application/json
```

```json
{
  "application_id": "LOAN-APP-DEMO-0001",
  "product_code": "KTA_DEMO",
  "applicant": {
    "age_years": 29,
    "monthly_income": "12000000.00",
    "existing_installment": "2500000.00",
    "employment_tenure_months": 36,
    "slik_max_kol": 1,
    "is_blacklisted": false
  }
}
```

> Monetary amounts are sent as decimal strings so that JSON floating-point does not lose precision. OpenAPI must document this format. Do not silently accept a different type without normalization.

### 13.3 Example success response

```json
{
  "decision_id": "dec_demo_0001",
  "application_id": "LOAN-APP-DEMO-0001",
  "product_code": "KTA_DEMO",
  "policy_version": "1.0",
  "status": "COMPLETED",
  "final_decision": "APPROVE",
  "risk_grade": "A",
  "total_score": "685.00",
  "reason_codes": [],
  "rac_results": [
    {"rule_code": "RAC_MIN_AGE", "passed": true},
    {"rule_code": "RAC_BLACKLIST", "passed": true}
  ],
  "score_breakdown": [
    {"characteristic": "age_group", "bin": "25_to_45", "points": "85.00"},
    {"characteristic": "dsr_ratio", "bin": "up_to_30_pct", "points": "150.00"},
    {"characteristic": "employment_tenure", "bin": "24_months_or_more", "points": "100.00"}
  ],
  "execution_ms": 8
}
```

This example assumes `base_score = 350.00` and synthetic bins: 350 + 85 + 150 + 100 = 685. Score values/thresholds are demo-only. `execution_ms` is a sample response field, **not a measured benchmark**.

### 13.4 Example error response

```json
{
  "error": {
    "code": "INPUT_VALIDATION_ERROR",
    "message": "monthly_income must be greater than zero",
    "details": [{"field": "applicant.monthly_income", "issue": "invalid_range"}]
  },
  "request_id": "req_demo_0001"
}
```

**Suggested HTTP mapping:**

- 400/422 — invalid input / semantic validation (choose one consistently in OpenAPI).
- 401 — unauthenticated.
- 403 — unauthorized role/scope.
- 404 — resource not found.
- 409 — illegal state transition, no active policy, idempotency hash mismatch.
- 500/503 — unexpected failure or dependency unavailable; does not produce a credit decision result.

### 13.5 Idempotency rules

- The key is scoped by `(client_id, idempotency_key)`. Store the request payload hash.
- Same key + same payload → the same decision response, without re-evaluation.
- Same key + different payload → `409 IDEMPOTENCY_CONFLICT`.
- If a duplicate request arrives while the first request is still in progress, use bounded waiting or an explicit retriable conflict. Do not produce two decision runs.
- A success response is sent **after** the decision run, result, and trace are committed. If the DB fails to commit, do not send a successful business decision.

---

## 14. Detailed Operational Flows

### 14.1 Publish policy

```mermaid
sequenceDiagram
  actor Maker
  participant API
  participant Policy
  participant Approval
  actor Approver
  participant DB as PostgreSQL
  Maker->>API: Submit policy draft
  API->>Policy: Validate + freeze policy checksum
  Policy->>DB: Store pending snapshot + workflow version
  DB-->>API: Approval request ID
  API-->>Maker: Approval request ID
  loop Each active tier
    Approver->>API: APPROVE / REJECT
    API->>Approval: Verify identity, scope, quorum
    Approval->>DB: Transaction: lock + action + transition
  end
  Approval->>DB: Final transaction: activate pointer + archive old + audit
  DB-->>API: Committed
  API-->>Maker: Published policy version
```

### 14.2 Run decision

```mermaid
sequenceDiagram
  participant LoanApp as Loan Application
  participant API
  participant DB as PostgreSQL
  participant Engine as Pure Decision Engine
  LoanApp->>API: Evaluate + Idempotency-Key
  API->>DB: Find prior request by client/key
  alt Existing key and same payload
    DB-->>API: Stored response
    API-->>LoanApp: Same decision response
  else New request
    API->>DB: Resolve active policy version
    API->>Engine: Compiled policy + validated facts
    Engine-->>API: Evaluation + trace
    API->>DB: Commit request + run + result + audit
    DB-->>API: Committed
    API-->>LoanApp: Decision response
  end
```

---

## 15. Security, Reliability & Observability

### 15.1 Security baseline

- TLS at ingress for public environments.
- Secrets come from the environment or a secret manager. Do not commit tokens, passwords, or DB credentials.
- Access tokens have a limited lifetime. Credentials are stored with hashing suitable for passwords. API tokens are stored hashed where possible.
- RBAC is verified server-side for every endpoint. Tests cover privilege escalation and maker-checker bypass.
- SQL parameterization goes through the Goravel DB/Query Builder/ORM adapters. SQL is never built from rule expressions. Raw SQL for critical operations must use parameter binding.
- The expression evaluator may only access allowlisted variables/functions. There is no arbitrary code execution.
- Rate limits and payload-size limits for the public decision endpoint.
- Sanitize logs, audit access, backup/restore drill.

### 15.2 Reliability rules

- PostgreSQL is the source of truth for the active version, approvals, and decisions.
- Use transactions for state transitions with concurrency guards (`SELECT ... FOR UPDATE` or optimistic versioning, depending on the case).
- Docker isolation for agents/testing must use a unique Compose project name. By default there is no database/credential sharing with the host.
- HTTP timeouts and request cancellation must be handled explicitly on the Goravel + Fiber driver. Do not assume `net/http` behavior is the same as Fiber/fasthttp. Propagate cancellation/deadlines to DB operations in a way the framework/driver version supports, then verify with integration tests.
- Graceful shutdown: stop new requests, and give in-flight requests time to finish or fail cleanly. Since OPS-03 (REL-12): the `riskforge:drain` runner (shutdown priority -100, before the HTTP server at priority 0) marks the process `draining` on SIGINT/SIGTERM, so `/health/ready` immediately answers `503 {"status":"draining"}` while `/health/live` stays 200. The runner then waits `SHUTDOWN_DRAIN_MS` (0 to 10000, default 0) before the HTTP server is stopped, and Fiber finishes the requests it has already accepted. The release image has a `HEALTHCHECK` that calls `main healthcheck` (it checks `/health/live`, without booting the application).
- A process without required configuration must not appear to finish normally. Without `APP_KEY` the server refuses to start with status 1 (RF-025, `app/preflight`; Goravel itself exits with status 0). Incomplete configuration, or docs enabled in production, panics with a non-zero status (`app/support`).
- The in-memory cache may be lost on restart. The application can reload policies from the DB.
- There is no best-effort audit for successful decisions. Mandatory audit persistence must share one durability boundary with the result.

### 15.3 Observability MVP

| Signal | Example |
|---|---|
| Logs | `request_id`, `decision_id`, `product_code`, `policy_version`, `error_code` (without PII). In the release image, request/response bodies are **not** logged (`LOG_HTTP_BODIES=false`). The code default is `false` since REV-01 (SEC-25); `compose.yaml` turns it on for dev/test with synthetic data, and startup refuses `true` outside `local` and `testing`. Bodies are logged after redaction (15.4). |
| Metrics | `decision_requests_total{outcome}`, `decision_duration_seconds`, `approval_actions_total`, `policy_publish_total`. Implemented in RF-023 (Section 15.5) with the prefix `riskforge_`, at `GET /metrics`. |
| Health | `/health/live`, `/health/ready` and DB connectivity. `ready` answers `503 draining` after SIGTERM (OPS-03). |
| Trace | A correlation ID from the API to DB operations. OpenTelemetry is optional if it is simple. |

**Performance:** do not claim "1ms latency" without a benchmark. Measure **engine-only latency** and **end-to-end HTTP+DB latency** separately, with the dataset and hardware specification stated. The initial target is correctness. Performance SLOs are finalized after a benchmark baseline.

### 15.4 Structured logs per type and per module (LOG-001, implemented)

Four JSON-lines files in `storage/logs` (also to stdout when `LOG_PRINT=true`), written by `app/platform/logging`. Full decision: `docs/adr/0004-structured-logging.md`.

| File | Contents | Key fields |
|---|---|---|
| `activity.log` | One entry per HTTP request, including rejected ones (401/403/404/422) and panics (500). | Gateway format: `app_name`, `host`, `clientip`, `clientapp` (`X-App`), `path`, `path_alias` (`X-Path-Gateway`), `requestID`, `requestFrom`, `requestUser`, `deviceID`, `requestTags`, `requestBody`, `responseBody`, `responseTime` (ms), `httpCode`, `memoryUsage`, `requestAt`; plus `module`, `method`, `userID` (verified), `requestHeaders`, `responseHeaders`. |
| `error.log` | Panics (with stack trace) and handled errors/warnings. | `module`, `requestID`, `message`, `error`, `panic`, `stack`. |
| `lifetime.log` | The process lifecycle from start to stop. | `event` (`starting`, `signal_received`, `stopped`, `startup_failed`, `crashed`), `pid`, `hostname`, `uptimeSeconds`. |
| `query.log` | Every SQL statement and transaction result. | `module` (owning repository), `requestID`, `kind`, `sql`, `args` (count only), `rows`, `durationMs`, `slow`, `inTransaction`. |

**Security invariant:** bodies and headers are redacted before being written (password, token, secret, session, signature, JWT, Authorization, cookie, and similar become `[REDACTED]`; the `Referer` query string is dropped). For a body that cannot be redacted (not valid JSON, or too large), only its size is logged. SQL argument values are never logged.

**Per environment:**

| Setting | Dev/test (Compose) | Release image (`Dockerfile`) |
|---|---|---|
| `LOG_HTTP_BODIES` | `true` (synthetic data, for debugging) | `false`: headers and metadata only |
| `LOG_FILES` | `true`: four files in `storage/logs`, rotated by size since OPS-02 (`LOG_MAX_FILE_MB` 20, `LOG_MAX_FILES` 3, at most about 320 MB) | `false`: no structured log files written and Goravel's `stack` channel switches to JSON stdout (Phase 2, ADR 0031) |
| `LOG_PRINT` | `false` | `true`: all entries go to stdout (`docker logs`) |

**Bodies that are never logged (M3 review).** Requests and responses of the `/api/v1/decisions...` routes carry the applicant's financial data and the resulting decision. Redaction based on key names does not recognize values such as `monthly_income`, and the data dictionary is configurable. So the whole body of those routes is replaced with `{"_omitted":"sensitive_route"}` (`logging.BodyWithheld`), even when `LOG_HTTP_BODIES=true`. Still logged: caller, route, status, duration, `requestID`. This list is a deny list. Since RF-017 it also withholds `/api/v1/policy-versions/{id}/simulate` (Section 10.12), and any later route that accepts applicant data must be added (`docs/BACKLOG.md` SEC-04).
**The status that is logged** is the one the client actually received. A request that passes the 3-second timeout is logged as `408` even if the handler finishes later, and a panic after the deadline still goes into `error.log`.

### 15.5 Observability and security implementation (RF-023)

Status: implemented on branch `feature/RF-023-observability-security`, on top of RF-022. Full decision: `docs/adr/0024-observability-and-rate-limits.md`. It carries out Sections 15.1, 15.2, and 15.3.

**Metrics.** `GET /metrics` (outside `/api/v1`, like `/health/*`; Bearer + permission `metrics:read`, `ADMIN` or `METRICS_SCRAPER` since Phase 2) returns Prometheus text format 0.0.4 from `app/platform/metrics`, with no dependency. It contains: `riskforge_http_requests_total{module,code}` and `riskforge_http_request_duration_seconds{module}` for every request (including 401, 403, 404, 408, 422, 429, 500); `riskforge_decision_requests_total{outcome}` and `riskforge_decision_duration_seconds{outcome}` with the outcomes `APPROVE`, `REFER`, `REJECT`, `replayed`, and one value per failure (`input_error`, `product_not_found`, `policy_not_active`, `idempotency_conflict`, `busy`, `policy_error`, `evaluation_error`, `error`; a failure is never counted as `REJECT`); `riskforge_approval_actions_total{action}` and `riskforge_policy_publish_total` (counted after commit); policy cache statistics `riskforge_policy_cache_{hits,misses,loads,waits}_total` and `_entries`; `riskforge_rate_limited_total{limiter}`; and uptime, goroutines, and heap. Labels come only from a fixed set. There are no ids, usernames, or applicant data, and a single metric stops at 200 label combinations.

**Rate limit.** An in-memory token bucket per process (`app/platform/ratelimit`, middleware `RateLimit`) after `Authenticate` and before the permission check: `login` per client address (30/minute, burst 10), `POST /decisions/evaluate` per user (1200/minute, burst 100), and `simulate`, `validate`, `diff`, `review` per user, sharing one budget (60/minute, burst 20). A rejection is `429 RATE_LIMITED` with `Retry-After`. The `RATE_LIMIT_*` settings (`config/ratelimit.go`, `.env.example`) are validated at start. `RATE_LIMIT_ENABLED=false` turns everything off. The table is limited to 100,000 clients. With multiple instances, the budget applies per instance.

**Timeouts and duplicates.** The request timeout stays at 3 seconds from the driver. A duplicate `Idempotency-Key` that waits for the first request is now bounded by a `lock_timeout` of 2 seconds on the claim. After that it gets `503 SERVICE_BUSY` with `Retry-After: 1`, nothing is stored, and a retry with the same key and body returns the stored decision (Section 13.5).

**Security headers.** Every application response carries `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, and `Content-Security-Policy: default-src 'none'; frame-ancestors 'none'`. Swagger UI sets its own CSP and cache headers. 408 and 413 are written by the driver and do not carry them.

**Other.** An inconsistent state in an approval action (`ErrVersionNotPending`, `ErrVersionNotApproved`, `ErrRequestExists`) is answered with `409 APPROVAL_STATE_CONFLICT` and logged as an integrity alert, not `500`. Configuration validation at start rejects `RATE_LIMIT_*` values outside the allowed bounds.

**Contract.** One new operation (`getMetrics`). All limited operations get a `429` response, evaluate gets `503` for duplicates, and approval actions get `APPROVAL_STATE_CONFLICT`. OpenAPI 0.20.0, 46 operations, Postman regenerated.

**M5 validation (Section 17.5, ADR 0028).** Load shedding `HTTP_MAX_IN_FLIGHT` (default 64, 0 turns it off): above the limit the response is `503 SERVICE_BUSY` with `Retry-After: 1`, and `/health/*` is excluded. When the limiter table is full, new keys share one bucket (they are not let through). IPv6 addresses are counted per /64. Behind a proxy: `HTTP_PROXY_HEADER` and `HTTP_TRUSTED_PROXIES`, and start is refused if the header is set without a trusted proxy. Additional metrics: `riskforge_rate_limiter_table_full_total`, `riskforge_requests_shed_total`, `riskforge_http_in_flight`.
**Not yet present (deliberate).** Log file rotation for the release image (development has been rotated since OPS-02; the release image stays `LOG_FILES=false`, logging to stdout); a TTL for cached policy errors (REL-01); requiring `step` on approval actions (M4-REL-04, changes the contract); a stable reason code on `POLICY_NOT_EVALUABLE` (M4-SEC-02); HTML escaping in JSON (M4-TOOL-02); OpenTelemetry tracing; alerts; a rate limit shared across instances.

---

## 16. Testing Strategy & Definition of Done

### 16.1 Test pyramid

- **Unit:** formula builder, DSL compile/validation, RAC precedence, bin selection, matrix boundary, approval state machine.
- **Integration:** Goravel migrations, constraints, CRUD, DB transactions, locking, idempotency, audit persistence with a real PostgreSQL **in a test Compose project separate from rf-dev**.
- **HTTP/E2E (Goravel + Fiber):** auth/RBAC middleware, request validation, route binding, error response, then draft → simulate → submit → tier approvals → active policy → evaluate → audit lookup.
- **API documentation parity:** lint OpenAPI 3.1. `/openapi.yaml` and the `/swagger` page are available only according to the docs configuration. An automated test ensures that every implemented `(method,path)` that is deliberately exposed is in the spec, and every spec operation is in the Postman JSON. Verify that regeneration is deterministic and contains no secrets.
- **Concurrency:** 2+ approvers pressing approve at the same time; duplicate evaluate requests; concurrent publish attempts.
- **Security:** anonymous access, role mismatch, maker approving self, secret/PII logging.
- **Load/benchmark:** stable test dataset, baseline throughput and p50/p95/p99, resource consumption, results in `docs/`.

### 16.2 Global Definition of Done

A ticket is done only if:

- [ ] The requirements and acceptance criteria of the implementation are clear.
- [ ] Business rules are not hardcoded if they are policy configuration.
- [ ] The API contract and data migration are updated if the interface/storage changes.
- [ ] **If an HTTP endpoint is created/changed/removed:** OpenAPI 3.1 is updated and lint passes; Swagger UI shows the change; Postman Collection v2.1 is regenerated and committed; operation parity (`METHOD + path`) and request examples are tested in the same PR. **It must not be deferred to RF-025.**
- [ ] The relevant unit tests and integration tests pass.
- [ ] Error scenarios are mapped and do not pose as `REJECT`.
- [ ] Authorization, data sensitivity, and audit are considered.
- [ ] Formatting, static analysis, race tests (if concurrency is involved), and CI pass.
- [ ] If the code needs a database, tests run in a separate `rf-test-*` Compose project. They never use the development DB.
- [ ] README/docs/demo steps are updated.
- [ ] No component outside the scope without an ADR/review.

### 16.3 Test, e2e, and benchmark implementation (RF-024)

Status: implemented on branch `feature/RF-024-tests-benchmark`, on top of RF-023. Full decision: `docs/adr/0025-tests-e2e-and-benchmark.md`. There are no new endpoints and no change to the request path. OpenAPI stays at 0.20.0 (46 operations), and lint and `generate-postman.sh --check` were run again.

**Golden cases.** The ten minimum cases of Section 12 run over HTTP on the `KTA_DEMO` policy in `tests/feature/golden_test.go`, one test per case (`TestGolden01` to `TestGolden10`): happy path, age threshold (20 rejected, 21 passes), blacklist, soft RAC `REFER` even with grade A, a score exactly at each matrix boundary (0.00; 499.99; 500.00; 649.99; 650.00; 900.00) through a draft with a scorecard that maps one age to one score, null/missing/wrong-type input as `422` with no decision stored, `monthly_income = 0` as `422` (not 500 or a division by zero), overlapping bins and matrix gaps rejected without changing the draft, a draft simulation that does not change production, and deterministic re-evaluation (including a stored decision and a simulation of the same version). More subtle cases remain in the unit tests of the domain package.

**E2E.** `scripts/e2e.sh` (formerly `m4-e2e.sh`) runs 130 checks across the whole API on a running stack, in five parts M1 to M5: foundation and catalog, policy configuration, golden cases through the Decision API, governance (simulate, review, two-tier approval, publish, rejection, rollback), and audit, metrics, and rate limit. With `--project rf-live-<name>` the script creates a disposable stack, runs the checks and the Postman collection, then removes it with `down -v` on that project only.

**One command for all tests.** `scripts/test.sh` runs `gofmt` (Windows CRLF is stripped first, so the check is useful on a Windows checkout), `go vet`, all packages with `-race` (unit, database integration, golden, HTTP, contract), then repeats the concurrency tests several times, in a disposable `rf-test-*` project.

**Benchmark.** `scripts/benchmark.sh` measures two things separately: (a) *engine-only*: Go benchmarks for policy evaluation, idempotency hashing, metrics, and the limiter (`go test -bench`, without HTTP and database), and (b) *end-to-end* HTTP + database: `scripts/bench/load.js` in a Node container on the project network, with concurrency 1, 8, and 32 for health, `auth/me`, evaluate (new key and replay), read decision, and simulate. It reports req/s, average, p50, p95, p99, and maximum, plus peak container CPU and memory. The results, machine specification, dataset, and how to read them are in `docs/BENCHMARK.md`. The numbers are a comparison baseline on one machine, not a capacity claim or an SLO.

**Findings.** (1) `test.sh` found that the file `policy/domain/diff.go` (RF-021) was not `gofmt` clean. This was fixed. (2) The largest cost per request is the database round trip (about 1.5 ms per query between containers on Docker Desktop; one authenticated request runs three queries to load the caller), not the policy engine (25 to 60 µs): REL-08. Since OPS-04 the caller is loaded with one query (`json_agg` per role and scope, still read on every request). The p50 of `GET /auth/me` dropped from about 10 ms to 5.6 to 6.5 ms. (3) Dev file logs reduce the throughput of the cheapest route to one fifth and make database routes 1.5 to 1.8 times slower: REL-07.

**Not yet present (deliberate).** *(Running all these scripts in CI was added in RF-025, Section 16.4.)* A latency budget or performance gate (there is no SLO yet, Section 15.3); benchmarks for login, publish, and a large database; multiple instances; optimizations for the findings above.

### 16.4 CI/CD and local run implementation (RF-025)

Status: implemented on branch `feature/RF-025-ci-cd-local-run`, on top of RF-024. Full decision: `docs/adr/0026-ci-pipeline-and-quality-gates.md`. Guide: `docs/CI.md`. There is no new operation. There is one small contract change: the `operationId` `me` becomes `getCurrentUser` (OpenAPI 0.20.1; Postman does not change because the request name is the summary).

**Pipeline.** `.github/workflows/ci.yml` (pull request, push to `main`, manual) runs parallel jobs that each call one script: `docs` (`docs-check.sh`: Markdown links, repository paths in code spans, the list of scripts and guides, and actionlint for workflows), `contract` (`contract-check.sh`: Redocly OpenAPI 3.1 lint with no warnings, the Postman collection regenerated from scratch and compared byte for byte, contract tests, then `git diff --exit-code api/postman`), `migrations` (`migration-check.sh`), `tests` (`test.sh --repeat 3`), `e2e` (`e2e.sh --project`), `image` (`image-check.sh`), `vulnerabilities` (`vuln-check.sh`), and `vulnerabilities-image` (Trivy on the image OS packages, blocking), plus a status job `CI passed` that waits for all eight jobs and is the required check. Every database job uses a unique Compose project from the run id (`rf-test-ci-<run>-<job>`, `rf-live-ci-<run>`) with a fresh PostgreSQL and `down -v` on that project only. Permissions are only `contents: read`, with no secrets. Actions are pinned to a SHA. Dependabot proposes updates. `scripts/ci.sh` runs the same gates in sequence on a developer machine (`--quick`, `--only`, `--skip`).

**API documentation coverage.** Besides `(METHOD, path)` parity, the contract tests check: a unique `operationId` in lower camel case, a unique summary (the Postman request name), one declared tag per operation (the collection folder), a collection name and folders equal to the spec, `401`/`403`/`408`/`500` responses on protected operations, and `429` on limited operations (`tests/feature/api_contract_documentation_test.go`).

**Migrations.** `migration-check.sh` proves that all registered migrations (18 at RF-025; 22 as of Phase 3) can go up, go down one step at a time (every step must run and change the schema fingerprint), leave no application objects behind, go up again to the same schema, and that `migrate:reset` followed by `migrate` gives the same schema (closes M4-TOOL-03).

**Release image.** `image-check.sh` builds the `Dockerfile` and checks the contents (no `.env`, `api/`, Swagger UI, or sources), a non-root user, a failing start status when docs are enabled in production, `APP_KEY` is missing, or the configuration is incomplete (without printing secrets), migration with the image binary, readiness, `/swagger` and `/openapi.yaml` absent, security headers, `/metrics` needing a token, logs to stdout without files, and a clean stop on SIGTERM. This check found that Goravel exits with status 0 when `APP_KEY` is missing. The `app/preflight` package now refuses to start with status 1 (Section 15.2).

**Vulnerabilities.** `vuln-check.sh` runs `govulncheck` against `scripts/vuln-baseline.txt` and fails on a new finding. The first scan found 26 reachable vulnerabilities. Raising indirect dependencies within their release line removed 9, and the remaining 17 were recorded with reasons. In the M5 validation (SEC-11, ADR 0029), Go 1.26.11 and `x/net` v0.63.0 removed 13 findings in the standard library and `x/net`, and OpenTelemetry v1.46.0 removed one more. 3 remain in the OpenTelemetry log signal (GO-2026-6508, GO-2026-6615, GO-2026-6974). The fix needs `otel/log` v0.21 or newer, which Goravel v1.18.1 cannot compile (SEC-15). Trivy for the image OS packages first passed on GitHub (run 45596210311) and is now blocking.

**Format.** `.gitattributes` forces LF for `*.go`, `go.mod`, `go.sum`, and YAML (TST-02). The PR template contains the Definition of Done from Section 16.2.

**Not yet present (deliberate).** Publishing the image to a registry (the registry and credentials are not decided) and a CD job; a Go module cache across runs; a performance gate (Section 15.3); a Goravel upgrade that removes the three OpenTelemetry log signal findings (SEC-15); `CI passed` as a required check on `main` (a repository setting, not code).

### 16.5 Developer experience and demo (RF-026)
Status: implemented on branch `feature/RF-026-developer-experience-demo`, on top of RF-025. Full decision: `docs/adr/0027-demo-and-developer-experience.md`. Guide: `docs/DEMO.md`. There is no API contract change (OpenAPI stays at 0.20.1, 46 operations) and no application code change.
**Demo.** `scripts/demo.sh --project rf-live-<name>` creates a new Compose project with a new database, runs migrate and seed, then runs a twelve-step story with synthetic data: login for the six demo accounts (five roles, two approver scopes), the active `KTA_DEMO` policy, five applicants (approve, refer, two rejects, invalid input), idempotency replay, a policy draft that raises the minimum age to 30, simulation, a diff with the impact on golden cases, submit, two-tier approval, the next decision with the new policy (the same applicant is now rejected, the old decision stays APPROVE), the audit trail, and metrics. Each step checks its result and stops the script if it differs. The result of one run is in `docs/DEMO.md`.
**Synthetic fixtures.** `scripts/demo/applications/*.json` (five files, the full body of `POST /decisions/evaluate`, with no personal data). The test `TestDemoFixturesGetTheirDocumentedOutcome` (`tests/feature/demo_fixtures_test.go`) ensures that each file gets the outcome written in `docs/DEMO.md` and that there are no orphan files.
**Documentation.** The README ("See it work" section, status and roadmap), `docs/DEMO.md`, a flow diagram from change to verified release in `docs/ARCHITECTURE.md`, stale "planned" markers removed, `docs/SCRIPTS.md`, and the index `docs/README.md`.
**Not yet present (deliberate).** Screenshots (replaced by real API output), `demo.sh` as a CI gate (`e2e.sh` already proves the same flow), an automatic check that `docs/DEMO.md` matches the script output, Mermaid rendering of the new diagram (the `mermaid-cli` image cannot be downloaded from this machine).
---

## 17. Milestones & Release Gates

| Milestone | Scope | Release gate |
|---|---|---|
| M1 — Foundation | Goravel + Fiber driver bootstrap, Compose agent sandbox, Postgres driver, config, migrations, auth/RBAC, product catalog | **Done on `main` (PR #1..#4, commit `07e9ebea`);** runtime evidence is in `docs/VERIFICATION.md`. |
| M2 — Policy Configuration | Data dictionary (DX-001 Swagger UI + Postman baseline already done), versioned draft, RAC/scorecard/matrix CRUD + validation | Valid & invalid policy examples pass contract tests; every M2 endpoint is available in OpenAPI, Swagger UI, and Postman. |
| M3 — Decision Engine | Derived features, RAC, scorecard, matrix, decision API, idempotency | Golden dataset passes; decision run stored durably. **Reached on the ticket branches RF-011 to RF-016, collected in branch `feature/M3-decision-engine`** (already merged into `main`): six demo golden cases pass through the full pipeline and `validate`/submit, decisions are stored with trace and idempotency, and the compiled policy is cached. Milestone audit (COMPLETE/PARTIAL/MISSING with evidence) and semantic/security review: Section 17.3 and `docs/M3_NOTES.md`. Deferred findings: `docs/BACKLOG.md`. |
| M4 — Governance | Simulator, workflow config, tier approval, publish/rollback semantics | Self-approval blocked; concurrency tests pass; version is immutable. **Reached on the ticket branches RF-017 to RF-021, collected in branch `feature/M4-governance`** (already merged into `main`): simulator, versioned workflow, approval state machine, atomic publish with audit, diff and review. Self-approval is blocked, concurrency tests pass (repeated three times with `-race`), and versions are immutable. Milestone audit and semantic/security review: Section 17.4 and `docs/M4_NOTES.md`. Deferred findings: `docs/BACKLOG.md`. |
| M5 — Portfolio Hardening | Audit search, observability, CI for OpenAPI validation + Postman parity, tests, demo | Complete E2E demo reproducible from a new Compose project + fresh DB; docs/collection drift fails in CI. |

**Order:** M1 (done) → DX-001 (done) → M2 (done) → M3 (done) → M4 (done) → M5 (done, PR #10). For a quick demo, it is allowed to apply a seed policy **for development/test only** before the approval workflow is finished. But the production evaluation endpoint must not have a bypass of policy publishing in the final version.

### Portfolio demo script (5–10 minutes)

1. Run `docker compose -p rf-demo --env-file .env.dev up -d` and show Goravel/Fiber + PostgreSQL from an independent Compose project.
2. Authenticate as Risk Analyst, show the product `KTA_DEMO`.
3. Clone the active policy as a draft; change one RAC threshold.
4. Simulate two synthetic applications and show the difference in the decision trace.
5. Submit the draft, try to self-approve (must be rejected), then approve through two roles according to the workflow.
6. Evaluate an application as an API Consumer and show the new policy version.
7. Resend the request with the same idempotency key; show that the decision ID does not change.
8. Show the full audit trail; show that earlier changes are still traceable.
9. Open `/swagger`, show the live contract; import the collection `api/postman/RiskForge.postman_collection.json` into Postman and demonstrate the same request (a local environment with a temporary token, not a committed token).

### 17.1 M1 hardening (M1 review result, branch `fix/M1-hardening`)

An independent review of RF-001..RF-004 found no high-severity defect in authN/authZ or SQL, but found the following hardening gaps. All were fixed before DX-001/M2 and tested in `tests/feature/hardening_test.go` and related unit tests.

| # | Finding | Fix |
|---|---|---|
| 1 | The default Goravel panic handler logs headers (Bearer token) and body (login password). | `middleware.Recover` replaces the default handler. It logs only the request ID, module, method, path, panic value, and stack trace (without headers and body), then returns `500 INTERNAL_ERROR`. |
| 2 | `JWT_TTL=0` was accepted and the guard turned it into a 100-year token. | Startup validation: `JWT_TTL` 1–1440 minutes. |
| 3 | `body_limit: 4096` turned out to be KiB (4 MiB) on the public login endpoint. | `body_limit: 64` (KiB), the unit is noted in `config/http.go`. |
| 4 | A NUL byte in a username/product name produced a 500 from PostgreSQL. | A username outside the format is answered `401` directly without a query. A product name/description with control characters becomes `422 invalid_characters`. |
| 5 | Login with bcrypt cost 12 and no limit could exhaust the CPU. | A semaphore on the password hasher (`HASH_MAX_CONCURRENT`, `HASH_QUEUE_TIMEOUT_MS`). When full, `503 SERVICE_BUSY` + `Retry-After`, never `401`. See ADR 0003. Rate limit per client/IP: RF-023 (Section 15.5). |
| L | An unbounded `page` could overflow the offset; no upper bound on the bcrypt cost; release image logs were unreadable; 404 was plain text; OpenAPI did not yet include 500/408/413; a runbook claim about `Down()` was wrong. | `page` ≤ 10000; bcrypt cost 10–14; the log directory is written by user `app` + `LOG_PRINT=true` in the image; the 404 fallback is JSON `ROUTE_NOT_FOUND`; OpenAPI 0.4.1 lints clean; the runbook was corrected. |

**Accepted limits:** `408` (timeout) and `413` (body too large) are produced by the Fiber driver before application code runs, and `goravel/fiber` v1.18.1 provides no error handler hook. So the bodies of both stay plain text and are documented that way in OpenAPI. An unregistered method on an existing path produces `404 ROUTE_NOT_FOUND`, not `405`.

**New rule for upcoming tickets:** test-only routes are registered once in `tests/routes.go` (the driver installs the 404 fallback as a catch-all on the first request, so routes registered afterwards are shadowed).

**Could not be verified:** the dependency vulnerability scan (`govulncheck`) failed to run from the development environment because `vuln.go.dev` was not reachable. *(Run in RF-025: `scripts/vuln-check.sh` and CI, Section 16.4; 26 findings, 9 fixed, 14 removed by Go 1.26.11 and OpenTelemetry 1.46 in the M5 validation (SEC-11, ADR 0029), 3 in the baseline (SEC-15).)*

### 17.2 Follow-up review (hardening + LOG-001 + DX-001)

A second independent review of `fix/M1-hardening` (no high-severity findings) produced the following fixes, all tested:

| Finding | Fix |
|---|---|
| A URL with an invalid escape (`/%zz`) became a 500 because body logging called `Origin()`, which panics. | Reading the body for the log is panic-safe. The request is still routed (JSON 404). Unit test + `curl` verification. |
| A request that timed out was logged with the handler status (for example 200), and a panic after the deadline was missing from `error.log`. | The logged status is `408` once the deadline has passed. A panic after the deadline is written by `ActivityLog`. Real HTTP test (3.5 seconds). |
| Bodies were also logged in the release image; log files had no rotation. | Release image: `LOG_HTTP_BODIES=false`, `LOG_FILES=false`, stdout only (15.4). Size-based rotation for development was added later (OPS-02). |
| The generator script mounted the whole repo (including `.env.dev`) with network access; dependencies were not locked. | Lockfile `scripts/postman/package-lock.json` + `npm ci`, the Node image pinned by digest, conversion with `--network none` and a narrow mount. Swagger UI integrity is verified (sha512). |
| The parity test covered only method+path. | Added spec vs collection parameters, a check that `x-required-permission` is known, and real behavior tests: operations with `security` reject anonymous requests (401), and permissions match the matrix for every role (403). |
| There was no evidence of a Postman import. | `scripts/smoke-postman.sh` runs the collection with Newman against a real stack (8/8). |
| Minor: double parsing of `DOCS_ENABLED`, missing sensitive keys, a wrong large-body size, a DB deadline labeled "hashing saturated", ROLLBACK at error level, headers missing when the body is turned off, an `Authorization` header in the example for a public endpoint, `Referer` carrying a query string. | All fixed. |

**Third review (before publication):** an accidentally deleted `artisan` was restored, the executable bit of scripts was fixed, the smoke test password no longer appears on the `docker` command line, redaction coverage was extended (`pwd`, `pass`, `passphrase`, card data, `nik`, `user:password@` in URLs), the ROLLBACK log level distinguishes a business rollback (`warn`) from a BEGIN/COMMIT/deadline failure (`error`), and the Dockerfile base image was pinned by digest. Details: `docs/VERIFICATION.md`.

**New finding during verification:** `./artisan migrate:fresh` does not match the logical schema (it only drops tables in `public`, then fails with `relation already exists`, yet still prints "success"). The correct reset: `./artisan migrate:reset && ./artisan migrate`, or `down -v` for a Compose project. See `docs/DEVELOPMENT.md`.

---

### 17.3 Milestone 3 validation and review (`feature/M3-decision-engine`)

M3 was validated as a whole (evidence and numbers: `docs/VERIFICATION.md`; COMPLETE/PARTIAL/MISSING audit per gate: `docs/M3_NOTES.md`): `go vet` is clean, 666 tests pass with `-race` (0 failed, 0 skipped), OpenAPI 0.13.2 passes lint with 32 operations, Postman was regenerated and `--check` passes, Newman smoke is 32/32, and the happy and unhappy flows of the Decision API were run on a real stack. The semantic and security review of RF-011 to RF-016 produced the following fixes, all tested:

| Finding | Fix |
|---|---|
| Security: `activity.log` contains the full decision request and response bodies (income, installment, decision) when `LOG_HTTP_BODIES=true`, the dev/test default. Redaction based on key names does not recognize `monthly_income`, and the dictionary is configurable (15.4). | The body of `/api/v1/decisions...` routes is replaced with `{"_omitted":"sensitive_route"}`. Metadata is still logged. A unit test and an HTTP test check that no income, installment, application id, or score is in the log. ADR 0004 was amended. |
| Security (resource): an applicant decimal string may have an unbounded number of fraction digits (up to the 64 KiB body limit), then is parsed and stored. | Applicant input is limited to 32 fraction digits (`invalid_type` if more). Limits set by the analyst do not change. |
| Test gap: isolation between API consumers was only unit tested. | HTTP test: another consumer gets the same `404 DECISION_NOT_FOUND` as for an unknown id. The same `Idempotency-Key` from another consumer is a new request (not a replay, not a conflict). |

Findings that are not fixed now are recorded as post-M5 work in `docs/BACKLOG.md` (security: applicant data without retention or encryption, no rate limit, a consumer is an ordinary user without a per-product limit, the `withheldBodyPrefixes` list is a deny list; reliability: a duplicate waits without `lock_timeout`, cache errors do not expire; design: matrix rows without a reason code, a policy activation shortcut in the seeder; tooling: Postman smoke does not run the decision happy path, `gofmt` on a CRLF checkout).

### 17.4 Milestone 4 validation and review (`feature/M4-governance`)

M4 was validated as a whole (evidence and numbers: `docs/VERIFICATION.md`; COMPLETE/PARTIAL audit per gate: `docs/M4_NOTES.md`): `go vet` is clean, 794 tests pass with `-race` (0 failed, 0 skipped), the M4 concurrency tests were repeated three times, OpenAPI 0.18.0 passes lint with 43 operations, Postman was regenerated and `--check` passes, Newman smoke is 43/43, and the M4 end-to-end flow on a real stack (`scripts/e2e.sh`, 40 happy and unhappy checks: simulation, workflow, diff, submit, review, tier approval, publish, next decision, rollback). An independent semantic and security review of the whole M4 diff produced the following fixes, all tested:

| Finding | Fix |
|---|---|
| Security: the simulator body was withheld from `activity.log` only for the exact path `.../simulate`. Fiber also routes `/Simulate` and `/simulate/` (case-insensitive, trailing slash). The decision prefix has the same gap. | `logging.BodyWithheld` normalizes the path (lowercase, no trailing slash) before matching. Variant tests. |
| Concurrency: the last approval locks the version then the package, while `Clone` locks the package then takes a share lock on the source version through a foreign key. A clone during the first publish could deadlock (one transaction aborted, the caller got 500). | `ConcludeReview` and `Publish` lock the package first. A test runs a clone concurrently with the last approval (five rounds). |
| Audit: a workflow configuration change did not write an audit event (Section 11.3). | `APPROVAL_WORKFLOW_CREATED` and `APPROVAL_WORKFLOW_VERSION_CREATED` (with tiers and total approvals) in the same transaction. |
| Data integrity: "one `ACTIVE` version per package" (Section 9.3) was guaranteed only by the publish lock. | A partial unique index `policy_versions_one_active_key`. |
| Documentation: OpenAPI did not say that submit looks up the workflow before validating. | The submit description was updated. |

Findings that are not fixed now are recorded in `docs/BACKLOG.md` (security: maker-checker compares only the submitter, machine error text is returned to the analyst, test case input in logs, no throttle for simulate/diff/review, granting scopes without an API; reliability: old `PENDING_APPROVAL` versions without a request, a status drift error becomes 500, transaction start timestamp, optional `step`, a request for a superseded version stays open, reviewing a closed request is compared with the current active version; architecture: audit of submit and approval actions, a shared home for the evaluation core, a seeder without approval, scheduled activation; tooling: e2e and smoke in CI, HTML escaping in JSON, a migration rollback test).

### 17.5 Milestone 5 validation and review (`feature/M5-hardening`)
M5 was validated as a whole on branch `feature/M5-hardening` (from RF-026). Evidence: `docs/VERIFICATION.md`. COMPLETE/PARTIAL audit per gate and blockers: `docs/M5_NOTES.md`. Stress test: `docs/STRESS.md`. Security test: `docs/SECURITY_TESTING.md`. Decision: `docs/adr/0028-load-shedding-proxy-and-limiter-overflow.md`. Before the changes, `test.sh --repeat 2` passed in Compose (872 tests). During the second stress test Docker lost all volumes and the network dropped, so validation continued on the host (Go 1.25.0, PostgreSQL 18 in a container). After the network returned, all gates were run again in Compose on the final code and passed: `docs`, `contract` (Postman collection regenerated), `migrations`, `image`, `vuln` (17 findings, all in the baseline), `test.sh` 881 tests with `-race`, `e2e.sh` 130 checks and Postman smoke 46/46, `stress.sh`, `security-check.sh` 124 checks, and `demo.sh`. OpenAPI became 0.20.3 (46 operations, no new operations).
| Finding | Fix |
|---|---|
| Overload: from 128 concurrent clients all evaluate requests got `408` because of an unbounded queue. The server still worked on requests the client had already abandoned. | Load shedding `HTTP_MAX_IN_FLIGHT` (default 64): above the limit `503 SERVICE_BUSY` with `Retry-After: 1`, `/health/*` is excluded, and metrics `riskforge_requests_shed_total` and `riskforge_http_in_flight`. On the host, with 128 to 512 clients: no `408`, and the p99 of accepted requests is below 1.5 seconds. |
| Security: the limiter let new keys through without limit when the table was full. One IPv6 network could fill it (review F-02). | A shared bucket for untracked keys. IPv6 is counted per /64. The table-full metric is counted per request (F-03). |
| Security: a trusted proxy could not be configured (review F-01). | `HTTP_PROXY_HEADER` and `HTTP_TRUSTED_PROXIES`. Start is refused if the header is set without a trusted proxy. |
| Security: NUL or invalid UTF-8 in `aggregate_id` became `500`. | `invalid_format` before the query. Unit test. |
| Contract: the duplicate `503` was documented on `getDecision`, not `evaluateDecision`. `409 APPROVAL_STATE_CONFLICT` on submit and the `+` encoding in `from`/`to` were not mentioned. | OpenAPI 0.20.3. The Postman collection was regenerated, and `--check` and `contract-check.sh` pass. |
| CI: checkout stored the job token (review F-12). | `persist-credentials: false`. |
| Security (SEC-11, High): 17 reachable vulnerabilities. ADR 0001 pins Go 1.25. | Go 1.26.11, `x/net` v0.63.0, OpenTelemetry v1.46.0 (ADR 0029). 3 remain in the OpenTelemetry log signal, which needs a Goravel release after v1.18.1 (SEC-15). The module path became `github.com/lathief/RiskForge`. |
| CI on GitHub: `tests` and `e2e` failed only on the runner (root without capability cannot create `storage/logs`; `go build` cannot read a `.git` owned by another user). | `cap_add: DAC_OVERRIDE`, `go build -buildvcs=false`. Run 45596210311 passed all jobs, then the Trivy job was made blocking. |
| Documentation: about 60 statements did not match the code (stale status, counts, limiter text, the vulnerability split 13 + 4, seed policy, role permissions, the cause of `503`). | Fixed. The README is available in Indonesian (`README.id.md`). |
Findings that are not fixed now are recorded in `docs/BACKLOG.md`: security (login limited only per address SEC-12, a metrics scraper needs ADMIN SEC-13, invalid UTF-8 in a body is stored as U+FFFD SEC-14); reliability (408 labeled `module="none"` REL-09, `lock_timeout` of 2 seconds out of a 3-second budget REL-10, audit index and paging REL-11); architecture (decision search through the audit manager ARC-07, one load shedding number for all routes ARC-08); tooling (stress and security tests are not CI gates TST-11; unused Goravel scaffold ARC-09). **Merge:** CI was green on the final code (run 45620740455 on the PR, run 45622572162 on `main`). It was merged into `main` through PR #10 (`fdd3354`). `CI passed` as a required check on `main` is a repository setting that was not yet active at merge.
---

## 18. Implementation Backlog

**Ticket rule:** one ticket = one measurable change with acceptance criteria and tests. The IDs `RF-001..RF-026` are kept. From M2, **every ticket that adds/changes/removes an HTTP endpoint must update OpenAPI, verify Swagger UI, and regenerate the Postman Collection in the same PR** (Section 5.6, DoD Section 16.2). An additional ticket **DX-001** establishes this tooling. There is no need to reopen RF-001..RF-004, which are already merged.

### M1 — Foundation

- [x] **RF-001 Bootstrap Goravel modular monolith + Fiber + agent container.** Scaffold full Goravel; install/enable the official Fiber HTTP driver; add `compose.yaml`, env bootstrap script, isolated project naming and runbook; routes `/health/live` and `/health/ready`; config validation; request ID middleware; verify via Compose HTTP test; the pure domain folder is not framework-specific.
- [x] **RF-002 Goravel PostgreSQL foundation.** Install the official `goravel/postgres` driver, configure `config/database.go`, Artisan migrations, repository adapters + transaction boundary, local reset/setup docs; test rollback & atomicity with PostgreSQL **in a separate Compose test project** and without a host DB port.
- [x] **RF-003 Goravel Identity + RBAC.** Demo users/roles, authentication integration, Goravel middleware guards, permission matrix, and negative authorization tests through the Fiber HTTP driver.
- [x] **RF-004 Product catalog.** CRUD for product code/name/status via a thin Goravel controller + application service + repository adapter; unique constraints; OpenAPI examples. **Merged PR #4**; OpenAPI 3.1 already contains the 8 M1 HTTP operations.

### M2 — Policy Configuration

- [x] **DX-001 Swagger UI + generated Postman Collection (cross-cutting prerequisite).** Use the **existing** `api/openapi/openapi.yaml`; serve `/swagger` and `/openapi.yaml` in Goravel/Fiber with docs only on local/test; create `scripts/generate-postman.sh`, a collection v2.1 baseline for exactly the 8 M1 operations, an environment template without secrets, parity/determinism verification, and documentation in `docs/DEVELOPMENT.md`. Do not create a third container/service; do not change the database schema.
- [x] **RF-005 Data dictionary.** Typed variables, required/null handling, unit, range; schema version. **Done on branch `feature/RF-005-data-dictionary`** (already merged into `main`): four `/api/v1/dictionary/variables` operations, an append-only migration, a demo seeder, OpenAPI + Postman regenerated, unit and feature tests. Detailed design in 8.1 and `docs/adr/0006-data-dictionary-versioning.md`.
- [x] **RF-006 Policy package/version model.** Create draft, clone, immutable snapshot on submit; cannot edit frozen versions. **Done on branch `feature/RF-006-policy-package-version-model`** (on top of RF-005, already merged into `main`): seven `/api/v1/policies` and `/api/v1/policy-versions` operations, a canonical snapshot with checksum, freeze triggers in PostgreSQL, a demo seeder, OpenAPI + Postman regenerated, unit and feature tests, `docs/COVERAGE.md`. Detailed design in 9.5 and `docs/adr/0007-policy-version-immutability.md`.
- [x] **RF-007 RAC management & validation.** Expressions, deterministic order, action, reason code, type/syntax check. **Done on branch `feature/RF-007-rac-management`** (on top of RF-006, already merged into `main`): `GET`/`PUT /api/v1/policy-versions/{version_id}/rac-rules`, the `ruleengine.Analyze` package (dependency `expr-lang/expr` v1.17.8), the table `policy.rac_rules` with a freeze trigger, a gate on submit, the snapshot contains the rules, a seeder for sample rules, OpenAPI + Postman regenerated. Detailed design in 9.6 and `docs/adr/0008-rac-rules-and-expression-language.md`.
- [x] **RF-008 Scorecard management.** Characteristics/bins/points, single-match checks, decimal score rules. **Done on branch `feature/RF-008-scorecard-management`** (on top of RF-007, already merged into `main`): `GET`/`PUT`/`DELETE /api/v1/policy-versions/{version_id}/scorecard`, `[min, max)` bin validation without gaps/overlap that covers the whole variable range, `NUMERIC(12,2)` points with exact summation, the tables `policy.scorecards`/`scorecard_characteristics`/`scorecard_bins` with freeze triggers, a gate on submit, the snapshot contains the scorecard, the scorecard seeder 20.2, OpenAPI + Postman regenerated. Detailed design in 9.7 and `docs/adr/0009-scorecard-bins-and-score-arithmetic.md`.
- [x] **RF-009 Decision matrix management.** Boundary validation, no gaps/overlap for supported score domain. **Done on branch `feature/RF-009-decision-matrix`** (on top of RF-008, already merged into `main`): `GET`/`PUT`/`DELETE /api/v1/policy-versions/{version_id}/decision-matrix`, ascending `[min_score, max_score)` rows without gaps/overlap that must cover the scorecard `score_range`, the table `policy.decision_matrix_rows` with a freeze trigger, a gate on submit (including a matrix that no longer covers the scorecard), the snapshot contains the matrix, the matrix seeder 20.3, OpenAPI + Postman regenerated. Detailed design in 9.8 and `docs/adr/0010-decision-matrix-coverage.md`.
- [x] **RF-010 Full policy validation.** Compile all expressions, verify references, run required golden tests. **Done on branch `feature/RF-010-full-policy-validation`** (on top of RF-009) and combined with RF-005..RF-009 in `feature/M2-policy-configuration` (already merged into `main`): test cases in `policy.test_cases` (`GET`/`PUT .../test-cases`), `POST .../validate` (a dry run report), and a submit that runs full validation: completeness (scorecard, matrix, at least one required test case), all expressions, the scorecard, matrix coverage, and test case references (variables, grade, reason code) and test case inputs checked against the data dictionary. Snapshot format 2 contains `test_cases`. **Execution of golden tests against the evaluator** (comparing decision, grade, and reason code) is reported as `pending_checks` `golden_test_execution` until the evaluator exists (RF-011..RF-013). This part of the ticket is deliberately deferred. A seeder with six golden cases. OpenAPI + Postman regenerated. Detailed design in 9.9 and `docs/adr/0011-full-policy-validation-and-test-cases.md`.

### M3 — Decision Engine

- [x] **RF-011 Feature builder.** DSR + disposable income, invalid input handling, deterministic decimal math. **Done on branch `feature/RF-011-feature-builder`** (from `main`, already merged into `main`): `domain.BuildFeatures` in `app/modules/dictionary/domain/feature.go` (a pure package, exact `big.Rat`, no float), two versioned formulas, input validation (`must_be_positive`, `must_not_be_negative`, `derived_not_allowed`), `ErrFeatureConfiguration` for a dictionary that cannot be computed. There is no new HTTP endpoint, so OpenAPI (30 operations) and Postman do not change. Section 8.2, ADR 0012, `docs/M3_NOTES.md`.
- [x] **RF-012 Pure RAC evaluator.** Hard reject, refer, reason codes, rule traces, unit tests. **Done on branch `feature/RF-012-rac-evaluator`** (on top of RF-011, already merged into `main`): `ruleengine.CompileRules` and `CompiledRules.Evaluate` with exact `big.Rat` arithmetic, `BuildFacts` and `RuleSet.EngineRules` as glue, `EvaluationError` and `CompileError` that are not `REJECT`. No new endpoint. OpenAPI (30 operations) and Postman do not change. Section 10.7, ADR 0013, `docs/M3_NOTES.md`.
- [x] **RF-013 Scorecard + matrix evaluator.** Bin matching, score aggregation, matrix lookup, precedence rules. **Done on branch `feature/RF-013-scorecard-matrix-evaluator`** (on top of RF-012, already merged into `main`): `policy/domain.CompilePolicy` and `CompiledPolicy.Evaluate` (RAC, scorecard, matrix, `Precedence`), `RunTestCases`, which executes golden tests on `POST .../validate` and submit, and `golden_tests` in the validate response. **Changes the API contract:** OpenAPI 0.11.0 (30 operations), Postman regenerated and `--check` passes, Redocly lint passes. Section 10.8, ADR 0014, `docs/M3_NOTES.md`.
- [x] **RF-014 Goravel/Fiber Decision API.** *(Done on branch `feature/RF-014-decision-api`, on top of RF-013, already merged into `main`: `POST /api/v1/decisions/evaluate`, the table `policy.active_policy_bindings`, active version resolution from a verified snapshot, error mapping, OpenAPI 0.12.0 with 31 operations, Postman regenerated, smoke 31/31. Section 10.9, ADR 0015, `docs/M3_NOTES.md`. Policy activation for development through `DemoActivePolicySeeder`; `decision_id` and idempotency in RF-015.)* Original ticket text: Goravel route/controller + official Fiber driver, API consumer auth, active version resolution, evaluate, error mapping, **OpenAPI 3.1 + Swagger UI + generated Postman request**; the domain is framework-free.
- [x] **RF-015 Decision persistence + idempotency.** Request hash, unique key, durable result/trace; duplicate concurrency tests. **Done on branch `feature/RF-015-decision-persistence`** (on top of RF-014, already merged into `main`): the `decision` schema (`requests`, `runs`, `rule_traces`, append-only), key claim with a unique index in one transaction shared with evaluation and storage, a required `Idempotency-Key`, replay without re-evaluation, `409 IDEMPOTENCY_CONFLICT`, `GET /decisions/{decision_id}`, duplicate concurrency tests. **Changes the API contract:** OpenAPI 0.13.0 (32 operations), Postman regenerated, smoke 32/32. Section 10.10, ADR 0016, `docs/M3_NOTES.md`.
- [x] **RF-016 Compiled policy cache.** Version-keyed, concurrency-safe, correct after publish, no Redis. **Done on branch `feature/RF-016-policy-cache`** (on top of RF-015, already merged into `main`): `ActiveReference` (a pointer without a snapshot) + an LRU cache keyed by `(version id, checksum)` with single-flight in `decision/infrastructure`, no invalidation, deterministic errors are cached too, and a publish is visible to the next decision. The HTTP contract does not change (OpenAPI 0.13.1: description only), Postman regenerated and `--check` passes. Section 10.11, ADR 0017, `docs/M3_NOTES.md`. With this, all M3 tickets (RF-011 to RF-016) are done.

### M4 — Governance

- [x] **RF-017 Policy simulator.** Evaluate draft, show rule trace, do not write production decision. **Done on branch `feature/RF-017-policy-simulator`** (from `main`, already merged into `main`): `POST /api/v1/policy-versions/{version_id}/simulate` evaluates one applicant against a draft or any version with the Decision API evaluation core, returns the full trace, and writes nothing (no run, trace, idempotency key, binding change, or cache). `422 POLICY_NOT_EVALUABLE` for an incomplete draft. The route body is withheld from `activity.log` (SEC-04). OpenAPI 0.14.0 with 33 operations, Postman regenerated and `--check` passes, smoke 33/33. Section 10.12, ADR 0018, `docs/M4_NOTES.md`.
- [x] **RF-018 Approval workflow config.** Versioned tiers, role/scope, quorum, default demo workflow. **Done on branch `feature/RF-018-approval-workflow-config`** (on top of RF-017, already merged into `main`): the `approval` schema (`workflow_definitions`, `workflow_versions`, `workflow_steps`, append-only with triggers), one workflow per product + policy scope with numbered versions containing sequential steps (approver role, scope `RISK_LEAD`/`HEAD_OF_RISK`, quorum 1..5), five endpoints (`workflow:manage` writes; `approval:read` or `workflow:manage` reads), `DemoWorkflowSeeder` for `KTA_DEMO` according to Section 11.1, concurrency tests for numbering and double creation. OpenAPI 0.15.0 with 38 operations, Postman regenerated and `--check` passes, smoke 38/38. Section 11.5, ADR 0019, `docs/M4_NOTES.md`.
- [x] **RF-019 Approval state machine.** Submission lock, action validation, self-approval prevention, unique votes. **Done on branch `feature/RF-019-approval-state-machine`** (on top of RF-018, already merged into `main`): submit freezes the draft and opens an approval request that pins the checksum and workflow version in one transaction; `approval/domain.Decide` (active step, self-approval, one action per person per request, role + scope server-side, quorum of distinct approvers, a reject requires a comment); an action locks the request row; the version becomes `APPROVED`/`REJECTED`; the tables `approval.requests`, `approval.actions`, `identity.user_approval_scopes` with guard triggers; concurrency tests for quorum, double action, and double submit. OpenAPI 0.16.0 with 41 operations, Postman regenerated and `--check` passes, smoke 41/41. Section 11.6, ADR 0020, `docs/M4_NOTES.md`.
- [x] **RF-020 Atomic publishing.** Use one Goravel DB transaction to switch the active binding, archive the old version, and audit; explicit locking + concurrency tests. **Done on branch `feature/RF-020-atomic-publishing`** (on top of RF-019, already merged into `main`): the last approval runs `PolicyService.Publish` in its action transaction (lock the version, package, and binding; check the checksum and compile; archive the old version; activate the new version; move the binding) and writes `audit.events` `POLICY_VERSION_PUBLISHED`; an older version is rejected with `409 POLICY_VERSION_SUPERSEDED`; rollback = cloning an old version through approval; concurrency tests for two simultaneous publishes and a decision during a publish. OpenAPI 0.17.0 (41 operations), Postman regenerated and `--check` passes, smoke 41/41. Section 11.7, ADR 0021, `docs/M4_NOTES.md`.
- [x] **RF-021 Policy diff & approval review.** Compare against active version; readable change summary and test results. **Done on branch `feature/RF-021-policy-diff-review`** (on top of RF-020): `policy/domain.CompareVersions` (RAC, scorecard down to bins and points, matrix, dictionary, test cases; `change_summary`), `PolicyService.Compare` with a validation report, golden test results, and the simulation impact on stored test cases; `GET /policy-versions/{version_id}/diff` and `GET /approval-requests/{request_id}/review`. OpenAPI 0.18.0 with 43 operations, Postman regenerated and `--check` passes. Section 11.8, ADR 0022.

### M5 — Portfolio Hardening

- [x] **RF-022 Audit endpoints.** Permissioned searches, result/approval histories, sanitized fields. **Done on branch `feature/RF-022-audit-endpoints`** (from `main`, merged into `main` through PR #10): `GET /audit/events` and `GET /audit/decisions` (`audit:read`), approval events (`APPROVAL_REQUEST_OPENED`, `APPROVAL_ACTION_RECORDED`, `APPROVAL_REQUEST_CLOSED`), the column `audit.events.seq`, OpenAPI 0.19.0 (45 operations). Section 11.9, `docs/adr/0023-audit-search.md`.
- [x] **RF-023 Observability and security.** Structured log, metrics, timeouts, rate limits, security checks. **Done on branch `feature/RF-023-observability-security`** (on top of RF-022, merged into `main` through PR #10): `GET /metrics` (`metrics:read`), rate limits on login, evaluate, and analysis with `429`, a `lock_timeout` of 2 seconds for idempotency duplicates, security headers, `409 APPROVAL_STATE_CONFLICT`, OpenAPI 0.20.0 (46 operations). Section 15.5, `docs/adr/0024-observability-and-rate-limits.md`.
- [x] **RF-024 Tests and benchmark.** Golden cases, DB integration, E2E, race test, documented performance baseline; tests run in disposable `rf-test-*` Compose projects and `down -v` only for that project. **Done on branch `feature/RF-024-tests-benchmark`** (on top of RF-023, merged into `main` through PR #10): ten golden cases over HTTP (`tests/feature/golden_test.go`), `scripts/e2e.sh` (130 checks, M1 to M5), `scripts/test.sh` (gofmt, vet, `-race`, repeated concurrency), `scripts/benchmark.sh` and `docs/BENCHMARK.md` (engine-only and end-to-end baselines). Section 16.3, `docs/adr/0025-tests-e2e-and-benchmark.md`.
- [x] **RF-025 CI/CD and local run.** GitHub Actions, Goravel/Fiber build + HTTP tests, Docker image build for release (if relevant), Compose agent test/runbook, Artisan migration check, **Redocly OpenAPI 3.1 lint + regenerate Postman + byte/diff parity + operationId coverage checks**; CI uses a unique project namespace and a disposable test DB. The first Swagger/Postman tooling is created in DX-001, **not** deferred to RF-025. **Done on branch `feature/RF-025-ci-cd-local-run`** (on top of RF-024, merged into `main` through PR #10): `.github/workflows/ci.yml` (parallel jobs, a unique Compose project per run), `scripts/ci.sh`, `docs-check.sh`, `contract-check.sh`, `migration-check.sh`, `image-check.sh`, `vuln-check.sh` with `scripts/vuln-baseline.txt`, Dependabot, the PR template, API documentation coverage tests, `app/preflight`, OpenAPI 0.20.1. Section 16.4, `docs/CI.md`, `docs/adr/0026-ci-pipeline-and-quality-gates.md`.
- [x] **RF-026 Developer experience & demo.** README, architecture diagrams, ADRs, synthetic fixtures, demo walkthrough and screenshots/API sample output. **Done on branch `feature/RF-026-developer-experience-demo`** (on top of RF-025, merged into `main` through PR #10): `scripts/demo.sh` (a twelve-step story on a new Compose project), synthetic fixtures in `scripts/demo/applications/` with their test, `docs/DEMO.md` with real output, an updated README and diagrams, no screenshots. Section 16.5, `docs/adr/0027-demo-and-developer-experience.md`.

**Milestone completion rule:** do not continue if the previous release gate has not passed, unless there is a reason recorded in an ADR/issue. **M1 to M5 and OPS-01 to OPS-06 are merged to `main`** (PR #1..#17, followed by REV-01 and doc alignment through PR #21). Do not recreate tickets that are already done. Every HTTP API ticket after that must meet the documentation parity in Section 5.6.

---

## 19. Prompt Templates for AI Coding Assistants

### 19.1 Project system/context prompt

```text
You are a Senior Backend Engineer helping build RiskForge,
a Credit Decision & Policy Management Engine for a portfolio.

Read SYSTEM_DESIGN.md as the source of truth.
The architecture MUST be a modular monolith based on Goravel (Go) with the official
Fiber HTTP driver (github.com/goravel/fiber), PostgreSQL through the official
Goravel Postgres driver (github.com/goravel/postgres), a REST API, OpenAPI 3.1 at api/openapi/openapi.yaml, Swagger UI, a generated
Postman Collection, and logically isolated domain modules.
Use the default Goravel scaffold and Artisan, not a standalone Fiber app
or a custom Go bootstrap.

Priorities: correctness, invariants, security, auditability, testing,
and maintainability. Do not build microservices, Redis, Kafka,
Kubernetes, a complex UI, or ML in the MVP.

To run code/tests/migrations, use Docker Compose as described in Section 5.5:
the init-dev-env.sh script, --env-file .env.dev, and an explicit -p project name.
Run unit and integration tests in rf-test-<ticket>-<agent>, NOT rf-dev.
Do not install Go/PostgreSQL on the host and do not mount the Docker socket.
Do not state that tests passed if the containers were not actually run.
If you add/change/remove an HTTP endpoint: you must update OpenAPI 3.1,
check the /swagger and /openapi.yaml pages, generate the Postman Collection via
scripts/generate-postman.sh, commit the generated JSON, and check that
method+path, parameters, and permissions match the implementation
(ContractParityTestSuite and ContractBehaviourTestSuite must pass).

Goravel facades/HTTP context only in the HTTP or infrastructure adapter;
the pure ruleengine/domain must not depend on Goravel/Fiber/SQL.
Use the Goravel DB/query builder with a single transaction boundary for
approval, publish, and decision persistence operations. Do not automatically use
pgx+sqlc or an ORM for all operations.

Do not start coding before you explain:
1) the ticket scope and acceptance criteria,
2) the modules/files that will be affected,
3) a short design, transactions, and edge cases,
4) the tests you will write,
5) risks and blocker questions that are truly material.

Implement one ticket only. Do not add extra features.
Do not hardcode credit policy into the source code.
All demo data is synthetic.
```

### 19.2 Prompt for a single ticket

```text
Implement RF-XXX: [ticket title] based on
SYSTEM_DESIGN.md. Keep the Goravel v1.18 + official
Fiber HTTP driver + Goravel PostgreSQL driver stack; do not replace the framework.

Current repository context: [summarize the codebase state or attach the tree].

Please:
1. Review the ticket's acceptance criteria and its dependencies.
2. Give a short change plan before modifying files.
3. Implement a minimal diff that follows the domain module boundaries.
   Run changes with Docker Compose; for tests use the project name
   rf-test-<ticket>-<agent> so the database is isolated from development.
4. Add unit/integration tests, including negative cases.
5. If the ticket touches the HTTP API: update OpenAPI 3.1, smoke test Swagger UI,
   regenerate the Postman Collection v2.1, check operationId/method/path parity,
   and commit the spec and the collection together. Update migrations/docs if relevant.
6. Run the available tests and report the actual results.
7. Explain how to verify manually and what is not yet finished.

Do not work on other tickets and do not add new infrastructure.
```

### 19.3 Prompt for reviewing AI output

```text
Review the RF-XXX implementation against SYSTEM_DESIGN.md.
Look specifically for: Goravel/Fiber API mismatches, direct Fiber dependency
in the domain, transactions outside the boundary, module boundary violations, race conditions,
transaction consistency, IDOR/RBAC bypass, SQL injection,
policy immutability, scorecard/matrix boundary bugs,
wrong decimal arithmetic, idempotency bugs, audit omissions,
and technical errors wrongly converted into REJECT.
For every HTTP endpoint, also review whether Swagger UI loads a
valid spec, and whether the generated Postman Collection has the same operations
(method+path), the right auth, safe examples, and does not store secrets.

Give findings by severity, include file/line if available,
the minimal fix, and a test that proves the bug.
Do not do a large refactor without a concrete reason.
```

### 19.4 Prompt for closing each milestone

```text
Audit RiskForge milestone M-X.
Based on the checklist and release gate in the system design,
list what is COMPLETE, PARTIAL, and MISSING, with evidence.
Run the available tests/CI and do not claim success
for processes that were not actually run.
Give a list of blockers before moving on to the next milestone.
```

---

## 20. Demo Policy Dataset (Synthetic)

Use example policies that are **only illustrations**, not the rules of a real financial institution.

### 20.1 RAC

| Code | Condition to pass | On fail | Reason |
|---|---|---|---|
| `RAC_MIN_AGE` | `age_years >= 21` | `REJECT` | `AGE_BELOW_MINIMUM` |
| `RAC_BLACKLIST` | `is_blacklisted == false` | `REJECT` | `BLACKLISTED` |
| `RAC_SLIK` | `slik_max_kol <= 2` | `REFER` | `SLIK_REVIEW_REQUIRED` |

### 20.2 Illustrative scorecard

- `base_score = 350.00`
- `age_group`: 25–45 years → `+85.00`; other valid age groups must also have non-overlapping bins.
- `dsr_band` (variable `dsr_ratio`): below 0.30 → `+150.00`; other valid DSR intervals must also be explicitly covered.
- `employment_tenure`: 24 months or more → `+100.00`; lower tenure has its own bin.

### 20.3 Illustrative matrix

For a demo-supported score domain of **0 to 900** (inclusive), choose interval boundaries that do not overlap. For example:

| Total score | Grade | Decision |
|---|---|---|
| `[0, 500)` | D | `REJECT` |
| `[500, 650)` | B | `REFER` |
| `[650, 901)` | A | `APPROVE` |

`901` is an exclusive upper bound so that a score of 900 is still included. If the score domain changes later, the matrix must be validated again. These numbers are **not a calibrated credit risk model**.

### 20.4 Example run

- Input: age 29, income Rp12 million, installment Rp2.5 million, tenure 36 months, `slik_max_kol=1`, blacklist=false.
- Derived DSR: 2,500,000 / 12,000,000 = 0.20833... (ratio).
- RAC: all rules pass.
- Score: 350 + 85 + 150 + 100 = 685.
- Matrix: grade A, `APPROVE`.
- Expected trace: all evaluated rules, selected bin for each characteristic, policy version, and score breakdown.

---

## 21. Future Roadmap

| Phase | Feature | Dependency |
|---|---|---|
| v1.1 | Policy comparison + historical/synthetic backtesting | Versioning, decision dataset, stable simulator. |
| v1.2 | Champion–challenger / staged rollout | Metrics, safe assignment, immutable policy lifecycle. |
| v1.3 | Mock/real external data adapters | Secure integration design, timeout/retry, consent and compliance. |
| v2.0 | Visual decision workflow editor | Mature workflow domain model and versioned execution. |
| v3.0 | ML scoring with model registry & monitoring | Model governance, validation data, explainability and monitoring. |

Expansion must be driven by need and evidence of a bottleneck, not by adding tools only to make the stack look busy.

---

## 22. Architectural Decision Records (ADR) to Maintain

This is the planned ADR list. The numbers in this list are design labels. The ADRs already written are in `docs/adr/0001..0030` and use their own numbering (one per technical decision, from the Go version in 0001, which 0029 supersedes, to open decisions after M5 in 0030). The topics below are written as new ADRs when the decision is made:

- **ADR-001:** Modular monolith over microservices.
- **ADR-002:** PostgreSQL as the sole primary database for MVP, via Goravel Postgres driver.
- **ADR-003:** Expr DSL with pre-publish validation and compiled runtime.
- **ADR-004:** Immutable policy versions and atomic publication.
- **ADR-005:** Version-keyed in-memory compiled policy cache.
- **ADR-006:** Decimal financial math and deterministic rounding.
- **ADR-007:** API idempotency and durable decision persistence.
- **ADR-008:** Single-institution scope and synthetic dataset only.
- **ADR-009:** Goravel full framework with official Fiber HTTP driver (no standalone Fiber bootstrap).
- **ADR-010:** Goravel DB/query builder & Artisan migrations over parallel pgx/sqlc baseline; transaction consistency requirements.
- **ADR-011:** Docker Compose agent isolation: two services, per-agent project namespace, no DB host port, ephemeral test DB, source bind mount, and explicit non-sandbox trust boundary.

Each ADR records **context, decision, alternatives, consequences, date**.

---

## 23. Open Questions (Do Not Block the Foundation)

1. Is a `policy scope` per product enough, or are segment/channel needed (MVP: per product only)?
2. Does the final approval publish automatically, or can it schedule activation (MVP: automatic and atomic)?
3. Should rate/limit be shown in the demo (MVP: optional static output field)?
4. Does login use a local demo auth or an OIDC provider (MVP: tested local auth; avoid building a full identity platform)?
5. Does audit data need different retention outside a demo deployment (not yet decided)?
6. What is the final load/performance target (measured after the engine is stable)?

**Status (DOC-003, [ADR 0030](docs/adr/0030-open-decisions-after-m5.md)):** questions 1 to 3 are closed by what is built (one scope per product; automatic, atomic publication; no rate output in the demo). Question 4: local authentication stays, completed by Task 9. Question 5: applicant input moves to a table that retention may delete from; retention of `audit.events` is decided in the Task 11 ADR. Question 6: no SLO until a real deployment exists.

**Default:** follow the written MVP decisions until a new ADR exists. Do not block RF-001 with questions about future scope.

---

## 24. References & Provenance

**Requirements basis that came from earlier discussion:**

- The user's document on a credit decision engine platform (31 pages): RAC → Scorecard → Matrix, rule management, versioning, simulator, audit, parameterized approval, and MVP roadmap.
- Follow-up conversation: choosing the name **RiskForge**, the **Backend Engineer portfolio** target, the **Go modular monolith** architecture, **PostgreSQL**, and the MVP feature priorities and future roadmap.
- Revision request: use **Goravel with the official Fiber HTTP driver**, while keeping the modular monolith and the MVP domain design.
- Additional request: **Docker Compose to create independent agent/test working environments** so the application and database do not have to run on the host.

**Design refinements added in this document** (not claims about IDX Partners features or internal structure): explicit module boundaries, active policy pointer, immutable publish snapshots, typed dictionary, decimal correctness, error taxonomy, idempotency, transaction design, concurrency tests, backlog/issues, and AI coding prompts.

**Official references (checked 16 November 2026):**

- Go releases: https://go.dev/dl/
- PostgreSQL versions: https://www.postgresql.org/support/versioning/
- PostgreSQL 18.7 release: https://www.postgresql.org/about/news/postgresql-187-1712-1616-1520-1425-and-19-rc-2-released-3442/
- Expr docs: https://expr-lang.org/docs/getting-started
- Goravel installation v1.18: https://www.goravel.dev/getting-started/installation
- Goravel project structure: https://www.goravel.dev/getting-started/directory-structure.html
- Goravel routing / Fiber driver: https://www.goravel.dev/the-basics/routing.html
- Goravel Fiber package: https://github.com/goravel/fiber
- Goravel PostgreSQL package: https://github.com/goravel/postgres
- Goravel database transactions: https://www.goravel.dev/database/getting-started.html
- Goravel migrations: https://www.goravel.dev/database/migrations.html
- Goravel app startup and key generation: https://www.goravel.dev/getting-started/installation
- Docker Compose project isolation: https://docs.docker.com/compose/how-tos/project-name/
- Docker Compose service health: https://docs.docker.com/compose/how-tos/startup-order/
- PostgreSQL Docker image v18 volume convention: https://hub.docker.com/_/postgres
- Swagger UI (OpenAPI 3.1 support): https://github.com/swagger-api/swagger-ui
- Postman OpenAPI converter (3.1, CLI): https://github.com/postmanlabs/openapi-to-postman
- Postman documentation for collection conversion: https://learning.postman.com/docs/developer/collection-conversion
- Redocly CLI lint & Docker: https://redocly.com/docs/cli/installation

---

## Final Checklist: Portfolio Is Ready When…
*(Checked at the M5 validation, 25 November 2026; evidence in `docs/M5_NOTES.md` and `docs/VERIFICATION.md`.)*

- [x] One demo product and an active policy are available from the synthetic seed.
- [x] A draft policy can be cloned, validated, simulated, and submitted.
- [x] Maker-checker and multi-level approval are tested, including quorum and concurrency.
- [x] Publish replaces the active version atomically, and the old policy is still archived.
- [x] The Decision API really runs RAC → Scorecard → Matrix through configuration.
- [x] Every decision result is successfully referenced to a policy version and an audit trace.
- [x] Invalid input and technical errors are not returned as a business REJECT.
- [x] An idempotent request does not duplicate the decision result.
- [x] `go test`, DB integration, E2E, race tests, migrations, and CI pass. *(Compose on Go 1.26.11: 881 tests with `-race`, 130 e2e, migrations up-down-up; GitHub: run 45620740455 on PR #10 and run 45622572162 on `main`, all jobs passed.)*
- [x] OpenAPI 3.1, **Swagger UI `/swagger`**, a generated Postman Collection v2.1 that covers all endpoints, Docker Compose, agent runbook, README, demo script, and architectural diagrams are available; Goravel + Fiber driver are proven through containerized HTTP tests and the `artisan` migration flow.
- [x] When an HTTP endpoint changes, `api/openapi/openapi.yaml` + the Postman JSON are updated in the same PR; lint, docs UI smoke, and `(METHOD,path)` parity pass; CI (`contract`, `docs`) rejects drift.
- [x] An agent can run the stack from the Compose `api + db`, test with an isolated `rf-test-*`, and clean up the test project without deleting the development volume.
- [x] There is no real personal data, keys, or credentials in the repo.

**Current status (updated 25 November 2026, M5 merged): M1 (RF-001 to RF-004), M1 hardening, LOG-001, DX-001, DOC-001, M2 (RF-005 to RF-010), and M3 (RF-011 to RF-016, PR #7 from `feature/M3-decision-engine`) are on `main`. M4 (RF-017 to RF-021) is done: each ticket is on its own branch (stacked: `feature/RF-017-policy-simulator` from `main`, then RF-018, RF-019, RF-020, `feature/RF-021-policy-diff-review`) and all are gathered in the branch `feature/M4-governance` (from `main`, merged with `--no-ff` per ticket), which was validated as a whole and contains the review fixes (Section 17.4, `docs/VERIFICATION.md`, the milestone audit in `docs/M4_NOTES.md`); that branch has been merged into `main` (PR #8 and #9). M5 (RF-022 to RF-026, Sections 11.9, 15.5, 16.3 to 16.5, and its validation, Section 17.5) is done: one branch per ticket, gathered in `feature/M5-hardening`, merged into `main` through PR #10 (`fdd3354`) after CI went green. All milestones M1 to M5 are on `main`. Next work is taken from `docs/BACKLOG.md` (findings from M3, M4, M5, and the post-M5 review, including feature proposals), one item per branch from `main`.** Continue one ticket at a time, verify real output, and keep `SYSTEM_DESIGN.md` as the source of truth.

