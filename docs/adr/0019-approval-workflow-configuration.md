# ADR 0019: Approval workflow configuration

- Status: Accepted
- Date: 2026-11-23
- Ticket: RF-018 (`SYSTEM_DESIGN.md` section 7, 11, 11.5)

## Context

Section 11 defines tiered approval that does not hardcode the number of tiers. A master workflow has 1..N sequential steps, each with its own role, scope, and approver quorum. An approval request must use a snapshot of the workflow version, so a workflow change does not affect running requests (11.3). Configuring it needs a restricted admin permission. Section 7 names the tables `workflow_definitions`, `workflow_versions`, and `workflow_steps`. Identity has no concept of approval scope yet.

## Decision

1. **One workflow per product and policy scope**, unique on `(product_id, policy_scope)`, the same as the policy package. Submit (RF-019) picks the workflow from the product and the scope of the submitted package, with no extra mapping table.
2. **Append-only versions, no draft.** Every change is a new numbered version. The current version is the highest number. The workflow has no draft/active status. Approval of the workflow configuration itself is an enhancement (11.3), and without it a draft only adds states. A version whose steps are exactly the same as the current version is not stored.
3. **The database enforces immutability.** Triggers reject `UPDATE`/`DELETE` on all three tables. Steps can only be added in the transaction that creates their version (`created_at = now()`). A deferred constraint trigger rejects a version without steps at commit. A request that pins `workflow_version_id` therefore reads the same tiers forever, with no need to copy a JSON snapshot.
4. **Roles are limited to approver roles.** `required_role` must be a role with `approval:act` according to the identity matrix (`ApproverRoles`). Configuration cannot make a maker or an admin an approver. The permission matrix stays the only place that decides who may approve.
5. **Scope as a fixed vocabulary in identity.** `RISK_LEAD` and `HEAD_OF_RISK` (`identitydomain.ApprovalScope`), like roles. A step may have no scope. Assigning scopes to users, and checking them at action time, belongs to RF-019, because that is the first consumer.
6. **Quorum** is the number of distinct approvers per step, 1..5 (default 1), with 1..10 steps. The limits keep the configuration reviewable. They are not machine limits.
7. **Permissions.** Write: `workflow:manage` (`ADMIN` only). Read: `approval:read` (approver, auditor) or `workflow:manage`, through the new middleware `RequireAnyPermission`. OpenAPI states this with `x-required-permission: approval:read` and `x-alternative-permissions: [workflow:manage]`, and `ContractBehaviourTestSuite` checks 401/403 against both permissions for every demo role.
8. **The demo seeder** creates workflow `KTA_DEMO`/`DEFAULT` version 1 exactly as in Section 11.1.

## Rejected alternatives

| Alternative | Reason rejected |
|---|---|
| One global workflow for all products | Section 11 speaks of master workflows that can differ. A workflow per product stays simple and leaves room for high-risk products. |
| A JSON snapshot of the workflow in the approval request | The version is already immutable in the database. Copying it only duplicates the source of truth. |
| `UPDATE` steps in place with an audit history | Running requests would see the change, which violates 11.3. |
| Free scope (any string) | A typo creates a step that can never be fulfilled. A fixed vocabulary is rejected in validation. |
| Reject two steps with the same role and scope | The design does not forbid it. Whether one person may approve two tiers is decided by the state machine (RF-019). |
| Give `ADMIN` the `approval:read` permission | That permission would also open approval requests. An admin only needs to read the configuration they manage. |

## Consequences

- RF-019 calls `WorkflowService.CurrentVersion(product, scope)` on submit and stores its version id. A product without a workflow cannot be submitted for approval.
- *(Changed in the M4 review.)* Workflow changes are written as the audit events `APPROVAL_WORKFLOW_CREATED` and `APPROVAL_WORKFLOW_VERSION_CREATED` in the same transaction (Section 11.3). Audit search is RF-022.
- Adding a new approver role to the identity matrix automatically makes it usable in steps.
