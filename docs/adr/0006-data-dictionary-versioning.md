# ADR 0006: Append-only data dictionary versions with a global schema version

- Status: Accepted
- Date: 2026-11-20
- Ticket: RF-005 (`SYSTEM_DESIGN.md` sections 7, 8, 8.1)

## Context

The data dictionary is the contract between the Loan Application and the decision engine. Section 8 asks for input definitions to be "versioned together with the policy or referenced immutably so decisions can be replayed", and section 6.3 forbids rewriting history from ordinary application paths. RF-006 will freeze the policy snapshot. That snapshot needs one number that points to the dictionary definitions in effect at the time.

## Decision

1. **Identity and version are separate.** `dictionary.variables` stores the identity that does not change (`code`, `origin`, `value_type`). `dictionary.variable_versions` stores the definition (`description`, `unit`, `required`, `nullable`, `scale`, `min_value`, `max_value`), one row per version, with a per-variable `version` starting at 1 and `created_by`.
2. **Global schema version.** `dictionary.schema_state` has one row (`id = 1`) with `current_version`. Every variable version carries a unique `schema_version`. The dictionary at version *N* is the latest version of each variable with `schema_version <= N`. The result never changes for the same *N*, so one number is enough to replay inputs.
3. **Writers are serialized on the `schema_state` row.** Create and update call `LockSchema` (`SELECT ... FOR UPDATE`) before reading or writing, then `AdvanceSchema`. As a result, schema versions follow commit order with no gaps (a failed create, for example a duplicate code, rolls back too), and all writers lock in the same order, so there are no deadlocks. Cost: dictionary changes run one at a time. The dictionary changes rarely and is small, so this cost is acceptable.
4. **Append-only is enforced by the database.** A `BEFORE UPDATE OR DELETE` trigger on both tables raises `integrity_constraint_violation`. `TRUNCATE` is not affected and is used to reset the test database.
5. **Rules live in two places.** The Go domain validates and normalizes (`min_value` is always shown with `scale` fraction digits). The migration repeats the rules as CHECK and foreign key constraints. Type-dependent rules (scale only for `DECIMAL`, no range for `BOOLEAN`, `DERIVED` is not `required`) can be CHECKs because `origin` and `value_type` are repeated in the version row and tied to the variable row through the composite foreign key `(variable_id, origin, value_type)`.
6. **A change with no effect is not a version.** A `PATCH` that only sends values already in effect returns the current version and does not raise the schema version. `code`, `origin`, and `type` cannot be changed, because policies refer to them.
7. **Numbers and ranges as decimal strings.** Bounds are stored as `NUMERIC(26,8)` and computed with `math/big.Rat`. There is no `float64` on the bounds path. At most 18 integer digits, scale 0..8. `DECIMAL` input values are also strings (section 13.2).
8. **Ranges are not policy.** Dictionary ranges are only a data sanity check. Eligibility limits (minimum age, etc.) stay in the RAC so that a violation becomes a `REJECT` decision. A dictionary violation is always `INPUT_VALIDATION_ERROR`.
9. **Derived formulas do not exist yet.** A `DERIVED` variable only defines type, unit, and scale. The formula comes in RF-011 (`feature_definitions`), which refers to the variables here.

## Alternatives

- **One table with a `version` column and in-place UPDATE:** loses history and cannot replay decisions.
- **PostgreSQL sequence for the schema version:** the number is taken at insert, but commits can happen out of order, so a reader can see version 6 before version 5. A locked row gives the exact commit order.
- **Per-variable versions only, snapshot in the policy:** RF-006 would have to copy or reference many rows, and there would be no single number to compare across policies.
- **JSONB for definitions:** loses database constraints (section 7.1).

## Consequences

- RF-006 stores the dictionary `schema_version` on the frozen policy version, and RF-011/RF-014 read the dictionary at that version (`?schema_version=N` is already available in the API).
- `created_by` refers to `identity.users`. This cross-schema foreign key is only for data integrity. The dictionary module does not read identity tables.
- There is no inactive status for variables yet. If a policy later needs to stop using a variable, add a status column as a new version through an ADR.
- The `audit.events` table (RF-022) does not exist yet. `created_by` and `created_at` on each version are a temporary trail.
- Migration rollback (`migrate:rollback`) deletes all dictionary contents, like any other table.
