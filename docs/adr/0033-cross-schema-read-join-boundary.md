# ADR 0033 — Cross-Schema Read-Join and Foreign-Key Boundary

- **Status:** Accepted
- **Date:** 2026-12-16
- **Related:** ADR 0002 (Logical Schema Boundaries), ADR 0016 (Decision Persistence and Idempotency), ADR 0023 (Audit Search)

## Context

RiskForge is structured as a modular monolith with seven PostgreSQL schemas (`identity`, `catalog`, `dictionary`, `policy`, `decision`, `approval`, `audit`). Early architecture summaries described each module as owning its schema exclusively. During the forensic audit, three read-only cross-schema SQL joins and foreign-key constraints were highlighted:

1. `decision.requests` and `decision.runs` hold foreign keys to `identity.users` and `policy.policy_versions`, and `DecisionRepository` joins `policy.policy_versions` / `policy.policy_packages` / `catalog.products` when reading decision summaries (`app/modules/decision/infrastructure/decision_repository.go`).
2. `audit.EventSearch` left-joins `identity.users` to resolve `actor.username` in one query (`app/modules/audit/infrastructure/event_search.go`).
3. `policy.policy_packages` holds a foreign key to `catalog.products`, and `approval.requests` holds foreign keys to `policy.policy_versions` and `identity.users`.

## Decision

1. **Write ownership remains strictly single-schema per module.** No module repository may `INSERT`, `UPDATE`, or `DELETE` rows in another module's PostgreSQL schema. Cross-module mutations always go through Go application ports (for example, `approval` calls `policy` through `PolicyGateway`, and modules emit audit events through `audit.Recorder`).
2. **Read-only cross-schema JOINs and referential foreign keys are explicitly permitted inside `infrastructure/` adapters** when they eliminate N+1 queries or enforce database-level referential integrity (such as guaranteeing a decision run references a real immutable policy version and checksum).
3. **Domain and application layers remain completely unaware of SQL schemas.** Neither `domain/` nor `application/` may import SQL drivers, Goravel facades, or another module's `infrastructure/` package.

## Consequences

- **Positive:** Single-query audit/decision projections stay fast (no cross-module N+1 loops) while database-level foreign keys protect referential integrity even if a code path bypasses the application layer.
- **Trade-off:** Splitting a module into an independent microservice later would require replacing those read joins with denormalized snapshots (`version_number`, `scope`, `actor_username`) or read replicas. Because RiskForge is deliberately a modular monolith (ADR 0001), this trade-off is accepted and documented.
