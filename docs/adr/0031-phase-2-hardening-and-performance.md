# ADR 0031 — Phase 2 production hardening, database tuning, and supply-chain provenance

- **Status:** Accepted
- **Date:** 2026-12-11
- **Context:** Multi-role production readiness audit (Phase 2: Items 5–8)

## Decision

1. **Decoupled `Evaluate` transaction & fewer SQL round trips (`app/modules/decision/application/evaluation_service.go`, `app/modules/policy/infrastructure/policy_repository.go`, `app/modules/decision/infrastructure/decision_repository.go`):**
   - `EvaluationService.Evaluate` performs a lock-free `FindByKey` replay check and resolves/compiles the active policy **outside** `WithinTransaction`, then opens a single short transaction only to `Claim`, evaluate in memory (~25–60 µs), and `Save`. Replays skip transactions and policy resolution entirely; cold-cache bursts never hold DB connections or idempotency row locks while compiling.
   - `PolicyRepository.FindActiveReference` checks product existence, active status, and active policy binding in a single `LEFT JOIN` query (eliminating the separate `catalog.products` lookup).
   - `DecisionRepository.Save` inserts `decision.runs` and `decision.rule_traces` in one writable CTE.
2. **N+1 elimination, composite indexes, keyset pagination & monthly range partitioning readiness:**
   - `PolicyRepository.ListPackages` uses `LEFT JOIN LATERAL` without reading `v.snapshot::text`; `ListVersions` omits `v.snapshot::text`.
   - `WorkflowRepository.ListDefinitions` and `RequestRepository.assemble` batch-fetch workflow versions, steps, and actions using `= ANY($1::uuid[])`.
   - Migration `20261211000001_add_performance_indexes_and_partition_helpers` adds composite indexes on `decision.runs` (`(product_code, created_at DESC)`, `(final_decision, created_at DESC)`, `(created_at DESC, id DESC)`) and `audit.events` (`(action, occurred_at DESC)`, `(occurred_at DESC, seq DESC)`), plus `audit.ensure_monthly_partition(regclass, date)` and append-only monthly range-partitioned archive tables (`audit.events_archive`, `decision.runs_archive`).
   - `GET /api/v1/audit/events` and `GET /api/v1/audit/decisions` add backward-compatible `?cursor=` keyset seek (`start` or opaque base64url token), skipping `COUNT(*)` and `OFFSET` for O(1) deep-page reads.
3. **Runtime & concurrency optimizations:**
   - `ruleengine.CompileRules` shares the single parsed `*parser.Tree` from `analyze`, removing the duplicate AST parse.
   - `middleware.Gate` (`InFlight`) uses lock-free `atomic.Int64` CAS loops instead of a global `sync.Mutex`.
   - `platform/metrics` reads heap allocation via `runtime/metrics.Read` (zero STW pause) and exports `sql.DBStats` pool gauges/counters (`riskforge_db_pool_*`).
   - `platform/ratelimit.Limiter` uses 64 FNV-1a shards with a bounded atomic `MaxKeys` cap and O(1) sampled eviction (`128` entries per sweep) instead of a full-map scan under a single global mutex.
4. **Security, graceful DB shutdown & container hardening:**
   - `lifecycle.DBShutdownRunner` (priority `+50`, strictly after HTTP server `0`) closes `*sql.DB` cleanly during shutdown.
   - `middleware.ResolveClientIP` parses `X-Forwarded-For` right-to-left stripping `HTTP_TRUSTED_PROXIES` hops (and rejects comma-separated chains in single-value headers like `X-Real-IP`), preventing client-prepended XFF spoofing in both rate limits and activity logs.
   - `config/cors.go` closes CORS by default (no `*` wildcards); `support.ValidateConfig` rejects wildcard `*` outside `local`/`testing` and rejects malformed origins.
   - Role `METRICS_SCRAPER` (migration `20261211000002_add_metrics_scraper_role`) grants only `metrics:read` so Prometheus scrapers do not require `ADMIN`.
   - `config/logging.go` routes Goravel framework logs to `stdout` JSON when `LOG_FILES=false`, eliminating disk writes in containers.
   - `Dockerfile` migrates runtime to `gcr.io/distroless/static-debian12:nonroot` (`USER 65532:65532`, no shell, no package manager, 0 OS CVEs); `compose.yaml` drops `CAP_DAC_OVERRIDE` and runs as `${UID:-1000}:${GID:-1000}`.
5. **CI/CD & release provenance:**
   - `.github/workflows/ci.yml` pins all base images by `@sha256:` digest, enables BuildKit + Go caches, adds `golangci-lint` (`.golangci.yml` with `gosec`), `scripts/coverage.sh --min-coverage 85`, and `scripts/security-check.sh`.
   - `.github/workflows/release.yml` publishes tagged distroless images to GHCR with BuildKit provenance, SPDX SBOM (`anchore/sbom-action`), and keyless Cosign signing + SBOM attestation (`sigstore/cosign-installer`).

## Consequences

- Deep audit queries and cold-cache evaluation bursts no longer stall database locks or scan growing offsets.
- Release containers have zero shell and zero OS packages, so `scripts/image-check.sh` verifies container contents via `docker export` and `docker diff` rather than `docker exec sh`.
- `compose.yaml` relies on `UID`/`GID` written by `scripts/init-dev-env.sh` into `.env.dev` so Linux hosts and CI runners write `storage/logs` without `CAP_DAC_OVERRIDE`.
