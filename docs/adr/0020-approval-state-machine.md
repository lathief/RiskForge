# ADR 0020: Approval state machine

- Status: Accepted
- Date: 2026-11-23
- Ticket: RF-019 (`SYSTEM_DESIGN.md` section 7.2, 9.3, 11.2, 11.3, 11.6, 14.1)
- Note: decision 10 and the limitations "`APPROVED` versions are not evaluated yet" and "Approval does not write audit events yet" are superseded by [ADR 0021](0021-atomic-publishing.md): the last approval publishes the version in the same transaction and writes `POLICY_VERSION_PUBLISHED` to `audit.events`.

## Context

Up to RF-018, submit only froze a draft into `PENDING_APPROVAL`, and there was no path to `APPROVED` or `REJECTED` other than the development seeder. Section 11.3 sets the invariants. The submitter never acts. Role and scope are checked from the server-side identity. There is one valid approval per actor per step, and unique approvers count toward the quorum. Only the active step accepts actions. A request uses the snapshot of the workflow version. Concurrent actions produce the quorum and the transition exactly once. Section 5.2 says `approval` depends on `policy`, not the other way around.

## Decision

1. **The approval module serves submit.** The route `POST /policy-versions/{version_id}/submit` stays, but its use case is `approval/application.RequestService.Submit`. In one transaction it calls `PolicyService.Submit` (full validation and freeze) through the `PolicyGateway` port, finds the current workflow version, and creates the request. The policy module does not import approval, so there is no circular dependency. The response is still the frozen version plus `approval_request` (an additive change). A product + scope without a workflow is rejected with `409 APPROVAL_WORKFLOW_NOT_CONFIGURED` and the draft stays `DRAFT`.
2. **The request pins the content.** The request row stores `policy_version_id`, `policy_checksum`, the version number, the product, the scope, and `workflow_version_id`. Product data and the number are copied so that reading a request does not need to read the tables of the policy module. The final result is applied only if the version is still `PENDING_APPROVAL` with the same checksum (`PolicyService.ConcludeReview`).
3. **A pure state machine.** `approval/domain.Decide(request, actor, action)` has no database. The order of checks is: the request is open, the submitted step matches, the actor is not the submitter, the actor has not acted before, and role and scope match. The result is a transition (next step, `APPROVED`, or `REJECTED`).
4. **One action per person per request.** This is stricter than "one per step". The same person cannot fill two tiers, so multi-level always means different people. A unique `(request_id, actor_id)` enforces it in the database. The unique `(request, step, actor)` of Section 7.2 is implied by it.
5. **Lock the request row.** `Act` reads the request `FOR UPDATE`, decides, stores the action, updates the status, and if the request is closed, updates the policy version, all in one transaction. Concurrent actions queue on that lock. An action that arrives after the request is closed gets `409`.
6. **Approver scope in identity.** The table `identity.user_approval_scopes` and `Principal.ApprovalScopes` are read together with the role on every request by the authentication middleware. The action body accepts only `action`, `comment`, and `step`. A role cannot be claimed.
7. **REJECT requires a comment**, so the maker knows what to revise. A revision is a clone into a new draft. The rejected request stays on record.
8. **`step` is optional in the body** and protects against decisions made on a stale screen. If it differs from the active step, the response is `409 APPROVAL_STEP_NOT_ACTIVE`.
9. **Defense in depth in the database.** Triggers reject a request for a version that is not `PENDING_APPROVAL` with that checksum, a change to the request identity, a backward step, a change to a closed request, `DELETE`, an action by the submitter, an action on a step other than the active step, and any change or deletion of actions.
10. **The last approval does not publish yet.** The version becomes `APPROVED` and the request `APPROVED`. RF-020 adds the binding switch, the archiving of the old version, and the audit event to the same transaction.

## Rejected alternatives

| Alternative | Reason rejected |
|---|---|
| The policy module creates the request on submit | It makes `policy` depend on `approval`, which is circular with the dependencies of Section 5.2. |
| A separate submit endpoint under `/approval-requests` | Clients and Postman already use policy submit. Two paths to `PENDING_APPROVAL` would open a frozen version without a request. |
| One action per person per step | One person could approve two tiers if they hold two scopes. |
| Optimistic concurrency (version column) | It needs retry in the client. A row lock is simple and its duration is short. |
| Role/scope from the JWT token | A role change is not visible until the token expires. Section 11.3 requires the server-side identity. |
| One open request per policy package | The design does not ask for it, and it blocks submitting the next version. The RF-020 publish handles a version that is approved later. |

## Consequences

- Every submitted product needs a workflow. Tests and the seeder create the demo workflow `KTA_DEMO`.
- `DemoActivePolicySeeder` stays a development shortcut that uses `PolicyService.Submit` without a request (Section 17). No endpoint bypasses approval.
- `APPROVED` versions are not evaluated until RF-020.
- Approval does not write audit events yet (RF-022). The actions and the request are its history.
