# ADR 0032: Phase 3 — User & Session Lifecycle, Scoped API Clients, Adverse Action Reasons & Historical Backtesting

- **Status:** Accepted
- **Date:** 2026-12-12
- **Related:** `FEAT-01`, `FEAT-02`, `SEC-03`, `SEC-17`, `SEC-18`, [ADR 0002](0002-authentication-and-rbac.md), [ADR 0014](0014-scorecard-matrix-evaluator-and-golden-tests.md), [ADR 0018](0018-policy-simulator.md), [ADR 0023](0023-audit-search.md)

## Context

After completing Phase 1 (quick wins & portfolio polish) and Phase 2 (production hardening & performance tuning, [ADR 0031](0031-phase-2-hardening-and-performance.md)), three high-impact industry capabilities remained open in the audit roadmap:

1. **User/Role/Approval-Scope Administration & Session Lifecycle (`FEAT-01`, `SEC-18`, `SEC-17`):** Users, roles, and approval scopes were managed via seeders/SQL, bearer tokens could not be revoked before expiry, refresh tokens (`JWT_REFRESH_TTL`) were unused, per-account login lockout was absent, and `audit.events` only captured workflow/approval/publication actions.
2. **Scoped API Clients & Per-Product Isolation (`SEC-03`):** Machine callers authenticated with shared JWT user credentials and could evaluate any active product without per-product isolation or zero-downtime key rotation.
3. **Adverse Action Reason Codes & Historical Backtesting (`FEAT-02`):** Scorecard/matrix-driven `REJECT`/`REFER` decisions returned empty `reason_codes: []` when RAC rules passed, and analysts could only simulate one applicant at a time without measuring portfolio approval-rate impact over historical `decision.runs`.

## Decisions

### 1. User Administration, Segregation of Duties & Session Revocation (Item 9)
- **Migration `20261212000001_add_identity_lifecycle_and_sessions`:**
  - Extends `identity.users` with `token_version BIGINT NOT NULL DEFAULT 1`, `tokens_valid_after TIMESTAMPTZ`, `failed_login_attempts INTEGER NOT NULL DEFAULT 0`, and `locked_until TIMESTAMPTZ`.
  - Adds `identity.revoked_tokens (token_id PRIMARY KEY, user_id, expires_at, revoked_at)` and `identity.refresh_tokens (id, user_id, token_hash UNIQUE, expires_at, revoked_at, created_at)`.
- **Single-query auth check preserved (`REL-08`):** `UserRepository.FindForToken` loads user, roles, approval scopes, `token_version`, and `EXISTS(... FROM identity.revoked_tokens WHERE token_id = $2 AND expires_at > now())` in a single SQL statement. Access JWTs carry `jti` (unique random ID) and `ver` (`token_version`), eliminating same-second logout/re-login clock-skew races across replicas.
- **Refresh rotation with reuse detection:** `POST /api/v1/auth/refresh` rotates opaque 32-byte SHA-256-hashed refresh tokens (`JWT_REFRESH_TTL`). Replaying an already-rotated/revoked refresh token immediately increments `token_version`, revokes all refresh tokens for that user, records `AUTH_REFRESH_REUSE_DETECTED`, and returns `401 UNAUTHENTICATED`.
- **Anti-enumeration per-account lockout:** After `AUTH_LOCKOUT_THRESHOLD` (default `5`) consecutive password failures, logins are rejected with exponential backoff (`AUTH_LOCKOUT_BASE_SECONDS` default `30s` doubling up to `AUTH_LOCKOUT_MAX_SECONDS` default `900s`), still performing a dummy hash check and returning indistinguishable `401 INVALID_CREDENTIALS` while recording `AUTH_ACCOUNT_LOCKED` to `audit.events`.
- **ADMIN User API (`/api/v1/users*`):** Protected by `user:manage` (`ADMIN`). Enforces Segregation of Duties (`RISK_ANALYST` vs `RISK_APPROVER`, `ADMIN` vs `RISK_ANALYST`/`RISK_APPROVER`, `AUDITOR` read-only independence, approval scopes restricted to approvers) plus self-deactivation/self-demotion and last-active-ADMIN guards.
- **Expanded append-only audit trail (`SEC-17`):** Records authentication events (`AUTH_LOGIN_SUCCEEDED`, `AUTH_LOGIN_FAILED`, `AUTH_ACCOUNT_LOCKED`, `AUTH_TOKEN_REFRESHED`, `AUTH_REFRESH_REUSE_DETECTED`, `AUTH_LOGOUT`), `403` denials (`ACCESS_DENIED`), user lifecycle changes (`USER_*`), catalog product mutations (`PRODUCT_*`), dictionary changes (`DICTIONARY_VARIABLE_*`), and policy draft edits (`POLICY_DRAFT_*`, keeping `POLICY_VERSION` focused on publication history).

### 2. Scoped API Clients & Per-Product Isolation (Item 10)
- **Migration `20261212000002_create_api_clients_tables`:** Adds `identity.api_clients` (backed by a dedicated non-login `API_CONSUMER` row in `identity.users` so `decision.requests.client_id` and `decision.runs.client_id` preserve referential integrity and per-client isolation) and `identity.api_client_products`.
- **O(1) prefix lookup & zero-downtime dual-key rotation:** Keys (`rfk_<64 hex chars>`) store only a 12-char indexed lookup prefix and SHA-256 hex digest compared in constant time (`subtle.ConstantTimeCompare`). `POST /api/v1/api-clients/{client_id}/rotate-key` promotes the new primary key and retains the previous primary as `secondary_key_*` for a configurable `grace_period_seconds` (default 24h, max 7d; `0` invalidates immediately).
- **Per-product authorization & rate limiting:** `Authenticate` accepts `X-API-Key` alongside `Authorization: Bearer <jwt>`. `DecisionController.Evaluate` and `GET /api/v1/decisions` enforce `principal.CanAccessProduct(product_code)` (`403 FORBIDDEN` + `ACCESS_DENIED` audit event on mismatch), scope `decision.runs` strictly to the caller's `client_id` and permitted products, and apply per-`(client_id, product_code)` token-bucket rate limits (honoring optional per-client `rate_limit_per_min`/`rate_limit_burst`).

### 3. Adverse Action Reason Codes & Historical Backtesting Simulator (Item 11)
- **Deterministic adverse action reason codes:** When a scored decision lands in a matrix `REJECT` or `REFER` band, `CompiledPolicy.Evaluate` computes exact `*big.Rat` point shortfall (`max_bin_points - awarded_points`) per scorecard characteristic. Characteristics with positive shortfall (`shortfall > 0`) are deterministically ranked by largest shortfall descending, then lowest awarded points ascending, then evaluation order, capped at `MaxAdverseActionReasons = 4` (ECOA Regulation B practice), formatted as `SCORE_FACTOR_<UPPER_CHARACTERISTIC_CODE>`, and appended after any RAC reason codes.
- **Portfolio backtesting (`POST /api/v1/policy-versions/{version_id}/backtest`):** Replays up to `sample_limit` (default `500`, max `2000`) historical `decision.runs` read-only through a candidate policy version using a bounded worker pool (`min(GOMAXPROCS, 8)`) and a bounded LRU compiled-policy cache for frozen versions (drafts always compile fresh). Returns baseline vs. candidate counts, approval rates, approval-rate delta, skipped incompatible count, and a 3×3 decision transition confusion matrix (`APPROVE`, `REFER`, `REJECT`) without mutating production tables.

## Consequences
- OpenAPI 3.1 contract grows from 46 to **62 operations** (100% Redocly lint clean, deterministic Postman parity verified).
- Database migrations grow from 20 to **22 reversible migrations** (verified `up -> down -> up` with exact schema fingerprint equality).
- Combined Go statement coverage stands at **87.4%** (`6976 / 7981` statements, passing the `>= 85%` CI gate) with 0 `golangci-lint`/`gosec` issues and `124/124` black-box security probe checks passing.
