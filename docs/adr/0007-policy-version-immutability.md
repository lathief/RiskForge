# ADR 0007: Frozen policy versions through a canonical snapshot, checksum, and triggers

- Status: Accepted
- Date: 2026-11-21
- Ticket: RF-006 (`SYSTEM_DESIGN.md` sections 6.3, 9, 9.5)

## Context

Section 6.3 requires that a submitted policy is frozen and cannot be edited, and section 9.3 asks that an approval is valid only against the same checksum as at submit time. A credit decision must be replayable against the policy content and data definitions in effect at the time. In RF-006 there is no policy content yet (RAC, scorecard, and matrix come in RF-007 to RF-009), but the snapshot shape, version numbering, and immutability guarantees must already be correct so that later tickets only add content.

## Decision

1. **Package and version are separate.** `policy.policy_packages` is unique per `(product_id, scope)` and never changes. `policy.policy_versions` is numbered per package (unique `(package_id, version_number)`) and never deleted. A product and scope has only one package. A new draft comes from a clone, not from a new package.
2. **A draft is pinned to a dictionary version.** Every draft stores `dictionary_schema_version` (ADR 0006), filled with the current version when it is created or cloned. It can be changed while the draft is still `DRAFT` (0 up to the current version).
3. **Submit builds a canonical snapshot.** The snapshot contains the format, evaluator version, product and scope, version number, the **full dictionary definitions at the pinned version**, and the sections `rac_rules`, `scorecard`, `decision_matrix`, which exist but are empty until the content tickets. Canonical form: sorted keys, no whitespace, numbers as they are (`json.Number`). Checksum = SHA-256 of that form. The change note is not part of the checksum because it is not policy content. The dictionary is copied into the snapshot so a frozen version no longer depends on the dictionary tables.
4. **JSONB does not preserve key order.** The snapshot is stored as JSONB (Section 7.1), but the checksum is always computed and verified over the canonical form rebuilt from it (`Canonicalize`), and the API returns that canonical form. Verification does not depend on the order or whitespace that PostgreSQL returns.
5. **Numbering through the package lock.** Create and clone lock the package row (`SELECT ... FOR UPDATE`) and then insert `MAX(version_number) + 1` in a single statement. Parallel clones get unique numbers without gaps, and the unique constraint is the last safeguard.
6. **Submit and edit use the version row lock.** Both read the version with `FOR UPDATE`, check `DRAFT`, then write. `UPDATE ... WHERE status = 'DRAFT'` is the second safeguard. Parallel submits: exactly one succeeds. Submit and edit at the same time: either order produces a snapshot that matches its checksum.
7. **Immutability is enforced by the database.** The trigger `policy_versions_guard` rejects `DELETE`, identity changes, status moves outside the Section 9.2 table, and content changes on non-`DRAFT` versions. CHECK constraints: a draft has no snapshot, and a frozen version must have a snapshot, a checksum (64 hexadecimal characters), and `submitted_at`. `policy_packages` is append-only. `TRUNCATE` does not fire row triggers and is used to reset the test database.
8. **The policy module does not read tables of other modules.** Products are looked up through the catalog `ProductService`, and the dictionary is read through `VariableService.Snapshot` and `CurrentSchemaVersion`, via the ports `ProductLookup` and `DictionaryReader`. Cross-schema foreign keys (`product_id`, `created_by`, `submitted_by`) are only for data integrity.
9. **Only `analyst` writes.** The permissions already exist in the matrix: `policy:write` and `policy:submit` are only for `RISK_ANALYST`. `ADMIN` has no `policy:read`. There is no matrix change.
10. **Seed without bypass.** `DemoPolicySeeder` only creates the package `KTA_DEMO` with an empty draft, only in `local`/`testing`, and never submits or activates.

## Alternatives

- **Store only the dictionary version number in the snapshot:** smaller, but replay depends on the dictionary tables staying intact. Copying the definitions makes the snapshot self-contained. Its size is small for a few dozen variables.
- **Checksum over the JSONB text from the database:** unstable, because PostgreSQL decides the JSONB key order.
- **Store the snapshot as TEXT:** keeps the exact bytes but loses JSON validation and JSONB operators. A rebuildable canonical form gives the same guarantee.
- **Numbering through a sequence:** leaves gaps when a transaction fails. Version numbers should have no gaps and be easy for analysts to read.
- **Validation only in the service:** does not protect immutability if some code path bypasses the service. The trigger closes that gap.

## Consequences

- RF-007 to RF-009 add content to `snapshotDocument`, raise `SnapshotFormat` when the meaning changes, extend clone to copy their rows in the same transaction, and ensure draft content can only be written while the version is still `DRAFT`.
- RF-010 adds a content gate to `PolicyService.Submit` (valid expressions, unambiguous bins and matrix, golden tests pass) before the snapshot is built.
- M4 uses the transitions the trigger already allows (`PENDING_APPROVAL` to `REJECTED` or `APPROVED`, to `ACTIVE`, to `ARCHIVED`) and adds `active_policy_bindings` (RF-020). Until then, a submitted version stays `PENDING_APPROVAL`. To revise it, clone it.
- Migration rollback deletes all policy data, like any other table (`docs/DEVELOPMENT.md`).
