# ADR 0002: JWT authentication and permission-based RBAC

- Status: Accepted
- Date: 2026-11-17
- Ticket: RF-003

## Context

RF-003 needs demo user login, a Goravel guard, a permission matrix, and negative authorization tests through the Fiber driver. `SYSTEM_DESIGN.md` section 15.1 asks for tokens with a limited lifetime, hashed passwords, and RBAC verified on the server for every endpoint.

## Decision

1. **Token:** the built-in Goravel JWT guard (HS256, `JWT_SECRET` at least 32 characters, TTL `JWT_TTL` in minutes, default 60). The token contains only the user ID.
2. **Roles are read from the database on every request**, not stored in the token. Revoking a role or deactivating a user takes effect immediately, without waiting for the token to expire. The cost is two small queries per authenticated request.
3. **Authorization is based on permissions, not role names.** The role-to-permission matrix lives in one place, `app/modules/identity/domain/permission.go`. Routes use `RequirePermission(<permission>)`. The prohibitions from section 4 of the design (admin cannot approve, maker cannot approve, approver cannot edit drafts, auditor is read-only) are tested as unit tests and HTTP tests.
4. **Fail closed:** `RequirePermission` without `Authenticate` in front of it returns 401.
5. **Login does not leak information:** an unknown user, a wrong password, and an inactive account produce an identical 401 response. An unknown user still runs one bcrypt comparison so the response time is similar.
6. **Password:** bcrypt through `facades.Hash()`, cost at least 10 (validated at startup), at most 72 bytes.
7. **API consumer** for the MVP is a user with the role `API_CONSUMER` (`demo_loan_application`). A separate `api_clients` table and API tokens are deferred until RF-014/RF-015 need them for per-client idempotency.

## Rejected alternatives

- **Roles inside the JWT claims:** no query per request, but revoking access only takes effect when the token expires.
- **Checking role names in routes:** authorization rules would be spread across many files.
- **`session` guard:** needs cookies and server state, which does not suit API consumers.

## Consequences

- Logout and token revocation do not exist yet. The Goravel JWT guard needs a cache for the token blacklist. This is deferred until it is needed. To revoke access, deactivate the user.
- There is no per-client/IP login rate limit yet (RF-023). Since the M1 hardening, login CPU load is limited by a bcrypt semaphore. See `docs/adr/0003-bounded-password-hashing.md`.
- `JWT_TTL` is validated at startup (1 to 1440 minutes). The Goravel guard turns the value `0` into a 100-year token, so that value is rejected.
- The context passed to use cases must be `ctx.Context()`, not `http.Context`. The Fiber driver returns `http.Context` to a pool after the handler finishes, while `database/sql` still watches it from another goroutine. The race detector caught this during RF-003.
