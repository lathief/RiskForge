# ADR 0021: Atomic publishing

- Status: Accepted
- Date: 2026-11-23
- Ticket: RF-020 (`SYSTEM_DESIGN.md` section 6.3, 9.2, 9.3, 9.4, 11.7)

## Context

Since RF-019, the last approval only changes the version to `APPROVED`. There is no production path to `ACTIVE`, and the active binding is filled only by the development seeder. Section 9.2 says the last approval and the publication are one business operation in one transaction, with no "approved but untracked partial publish". Section 9.4 details the steps: lock the request and the binding, verify, store the action, update the request and the binding, archive the old version, activate the new version, write the audit event, then commit or roll back everything. Section 9.3 forbids two active versions per product and scope.

## Decision

1. **Publish inside the transaction of the last action.** `RequestService.Act` calls `PolicyGateway.ApproveAndPublish` (adapter: `PolicyService.ConcludeReview` then `PolicyService.Publish`) and `AuditTrail.Record` after storing the action and before closing the request. All of them use the same transaction (a nested `tx.Manager` joins). `APPROVED` is never visible outside the transaction.
2. **The policy module owns publish.** `PolicyService.Publish(versionID, checksum, actor)` is the only code that moves the binding. The development seeder also uses it. Approval does not write policy tables.
3. **Explicit locks.** The version (`FOR UPDATE`), the package row (`FOR UPDATE`, which serializes publishes within one package, including the first publish when no binding row exists yet), and the binding row. The lock order is fixed: request, package, version, binding, the same as `Clone`, which locks the package and then reads the source version. *(M4 review: the original version-first order could deadlock with clone. This is fixed, and the database now also enforces one `ACTIVE` version per package with a partial unique index.)*
4. **Verify before activation.** The version must be `APPROVED` with the approved checksum. The snapshot is verified against the checksum, parsed, and compiled. A compile failure is `ErrNotPublishable` (409), not an activation.
5. **Older versions are rejected.** If the active version has a higher number, the result is `ErrVersionSuperseded` (409). Publishing an old version over a new one is a rollback without governance. A legitimate rollback is a clone of the old version into a new draft that goes through approval (Section 6.3).
6. **A failed publish cancels the action.** The last action is not recorded and the request stays open, so the approver can reject it (old version) or an administrator can fix the cause. There is no `APPROVED` request with a version that is not active.
7. **The audit event is in the same transaction.** The append-only `audit.events` table is created now (RF-022 adds search). One `POLICY_VERSION_PUBLISHED` event per publish, with the actor and identifiers only.
8. **No cache invalidation.** A decision reads the pointer every time, and the cache key is `(version id, checksum)` (ADR 0017). A publish is visible to the next decision.

## Rejected alternatives

| Alternative | Reason rejected |
|---|---|
| A separate publish endpoint after approval | It opens an "approved but not yet active" state that Section 9.2 forbids, and needs retry/recovery. It is kept for future scheduled activation. |
| Lock only the binding row | The first publish has no binding row to lock, so two simultaneous first publishes would overwrite each other. |
| Allow an old version to be published over a new one | A silent rollback. Section 6.3 requires rollback through a new version. |
| Write the audit event after commit (outbox) | The event could be lost or recorded without the change. Section 9.4 requires the audit in the same transaction. |
| Approval writes policy status and binding directly | It violates data ownership per module (Section 5.1). |

## Consequences

- The last approval takes slightly longer (one snapshot parse and compile). It is measured in RF-024.
- A request for a version that has been overtaken stays open until an approver rejects it.
- The development seeder does not write audit events and does not create approval requests. It remains the Section 17 shortcut without an endpoint.
