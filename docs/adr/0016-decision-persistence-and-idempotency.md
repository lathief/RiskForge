# ADR 0016: Decision persistence and idempotency
- Status: Accepted
- Date: 2026-11-27
- Ticket: RF-015 (`SYSTEM_DESIGN.md` section 7, 10.1, 13.1, 13.5)

## Context
RF-014 evaluates without storing anything. Section 10.1 requires "Persist Run + Trace Atomically" before the response, and Section 13.5 sets the idempotency rules. The key is per `(api_client_id, idempotency_key)` with a payload hash. The same key and the same payload return the same decision without a new evaluation. The same key with a different payload returns `409 IDEMPOTENCY_CONFLICT`. A duplicate that arrives while the first request is still running waits or gets a retryable conflict, and never produces two runs. The success response is sent after commit. Section 7.2 requires `decision.runs` to reference `policy_version_id`, `policy_checksum`, and the normalized input snapshot.

## Decision
1. **Three append-only tables** in the `decision` schema: `requests` (key, hash), `runs` (the stored decision), and `rule_traces` (one row per evaluated RAC rule). Triggers reject `UPDATE` and `DELETE` on all three. `runs` stores the policy version and checksum, the normalized input (JSONB), summary columns for queries (`final_decision`, `risk_grade`, `total_score`, `reason_codes`), and `outcome` (JSONB, the full result and trace), so a decision can be shown again without recomputing it. An insert trigger checks that `policy_checksum` equals the checksum of the named version and that the version is `ACTIVE` or `ARCHIVED`.
2. **One transaction per request**: claim the key, resolve the policy, evaluate, and store the run with its traces. The response is sent after commit. A failure anywhere rolls back everything, including the key claim.
3. **Claim with a unique key.** `INSERT ... ON CONFLICT (client_id, idempotency_key) DO NOTHING RETURNING id`. PostgreSQL makes the second insert wait until the first transaction finishes. If the first commits, the second insert returns no row and loads the existing row. If the first rolls back, the second insert wins and becomes the owner. This is the "bounded waiting" of Section 13.5. The bound is the 3 second request timeout (the context is cancelled and the driver sends 408). There is no application lock and no extra in-flight table.
4. **Only completed decisions are stored.** Invalid input, an unknown product, no active policy, or a technical failure leaves no row and does not consume the key, so a corrected retry with the same key is evaluated. The `RECEIVED` and `FAILED` statuses of Section 10.5 are not stored. `RECEIVED` lives only for the duration of the transaction, and a `FAILED` row would lock one key to an error answer permanently. `runs.status` is restricted to `COMPLETED`.
5. **Request hash.** SHA-256 of the canonical form of `{application_id, product_code, applicant}` (object keys sorted). JSON key order and whitespace do not change it. Numbers are parsed as `float64` before hashing. Two JSON numbers that are equal after parsing count as the same request.
6. **Replay does not consult the policy.** When the claim is not owned and the hash matches, the stored decision is returned as is (`decision_id`, `created_at`, trace), with the header `Idempotent-Replayed: true`. A replay still succeeds when the active policy has changed or been revoked.
7. **Client identity.** `api_clients` does not exist yet, so `api_client_id` is the id of the authenticated user (the principal). The key applies per user. This is a documented deviation from Section 7.2 until `api_clients` exists.
8. **The key is required.** `Idempotency-Key` is required (`422`, field `Idempotency-Key`, `required` or `invalid_format`: 1 to 128 characters of letters, digits, `.` `_` `:` `-`, starting with a letter or digit). The RF-014 contract, which did not use it, changes. No consumer uses the endpoint yet.
9. **Read back.** `GET /decisions/{decision_id}` (permission `decision:read`) returns the same content as the evaluation response. An API consumer reads only decisions from its own requests. An auditor (`audit:read`) reads all of them. A decision that belongs to another client, an unknown id, and an id that is not a UUID all return `404 DECISION_NOT_FOUND`, so the existence of other decisions does not leak.
10. **Status code 200 for both new evaluations and replays.** The response shape and content are identical. Only the `Idempotent-Replayed` header differs.

## Rejected alternatives
| Alternative | Reason rejected |
|---|---|
| Store a `RECEIVED` row, then update it to `COMPLETED` | It needs `UPDATE` on a table that must be append-only, and it leaves a dangling row if the process dies. A single transaction gives the same atomicity. |
| Store the error result (`FAILED`) under the key | One bad request or one temporary outage locks that key forever. |
| Advisory lock or an "in flight" table for duplicates | The unique index already makes duplicates wait correctly and releases them automatically on rollback or crash. |
| Recompute the response from the tables on replay | Two sources of truth and a risk of drift. The stored `outcome` guarantees the same bytes. |
| Immediate retryable `409` for a running duplicate | Clients would have to write retry logic. Waiting for the result is simpler and bounded by the timeout. |

## Consequences
- `migrate:reset` deletes all decisions (the same runbook rule as for other tables). Tests that truncate the policy tables must include the `decision.*` tables in one `TRUNCATE`.
- Each new evaluation writes one `requests` row, one `runs` row, and one `rule_traces` row per rule. There is no retention or partitioning yet (Section 7.3). No performance claim is made because nothing has been measured.
- A request that waits for a duplicate holds one connection until the owner finishes. The bound is the 3 second timeout. Behavior below that timeout is not tested.
- Audit events (`audit.events`) remain RF-022. The `decision` tables already record who (user), when, the version, and the result.
- RF-016 can keep `ResolvedPolicy` in a cache without changing storage.

## Amendment (Phase 2 & Phase 4E — Archive & Retention)
- **Phase 2 (`20261211000001_add_performance_indexes_and_partition_helpers`)** added the monthly range-partitioned append-only archive table `decision.runs_archive` (and `audit.events_archive`) together with `audit.ensure_monthly_partition(regclass, date)`.
- **Phase 4E (`app/console/commands/archive.go`)** added `./artisan riskforge:archive --before=YYYY-MM-DD [--dry-run]`, executed under the table-owner (`riskforge_migrator`) role. Within one transaction it provisions monthly partitions, copies rows strictly older than the UTC cutoff into `audit.events_archive` and `decision.runs_archive`, temporarily disables the append-only triggers to purge the archived hot-table rows in FK-safe order (`decision.rule_traces` → `decision.runs` → orphaned `decision.requests`, plus `audit.events`), and re-enables all triggers before commit. Because `ALTER TABLE` requires table ownership, the least-privilege runtime role (`riskforge_app`) cannot invoke or bypass the append-only triggers.
