# ADR 0018: Policy simulator

- Status: Accepted
- Date: 2026-11-23
- Ticket: RF-017 (`SYSTEM_DESIGN.md` section 12, 10.12)

## Context

Section 12 asks for a simulator that uses the **same evaluation core** as the Decision API, works on a draft or a specific version, does not replace the active binding, does not create a production decision, and returns rule details, score breakdown, grade, final decision, and reason codes. A draft has no frozen snapshot or checksum, so the Decision API path (active pointer, cache `(version id, checksum)`, `LoadActiveSnapshot`) cannot be used as it is. Section 5.2 defines a `simulation` module that depends on `policy`, `dictionary`, and `ruleengine`.

## Decision

1. **One evaluation core.** Building an evaluable policy (compile the content against the dictionary, convert the dictionary, build the set of known variables, then `Evaluate`, which validates input, builds features, and runs RAC, scorecard, matrix, and precedence) moves to `decision/infrastructure.NewEvaluablePolicy(ref, content, dictionary)`. The Decision API resolver uses it for frozen snapshots. The simulator uses it for draft content. There is no second evaluator.
2. **A `simulation` module without tables.** `simulation/application.Service` depends on the `Source` port. The adapter `simulation/infrastructure.PolicySource` reads the version through `PolicyService.LoadForSimulation` (read only, no `FOR UPDATE`, no write transaction) and calls `NewEvaluablePolicy`. The module has no PostgreSQL schema because nothing is stored.
3. **No cache.** Draft content can change at any time and has no immutable key, so every simulation compiles the content it reads. The Decision API cache is neither read nor filled, so a simulation cannot change production behavior. The cost is one compilation per request (hundreds of microseconds for the demo policy, Section 10.11).
4. **No idempotency and no storage.** A simulation has no side effects, so repeating a request is safe and `Idempotency-Key` is not needed. The response contains no `decision_id`, `created_at`, or `application_id`, and carries `status: SIMULATED`, `stored: false`.
5. **Any version.** Draft, `PENDING_APPROVAL`, `ACTIVE`, and `ARCHIVED` versions can be simulated. For a frozen version the content is read from the content tables (which triggers lock, so they equal the snapshot), not from the snapshot, so one read path serves every status.
6. **`422 POLICY_NOT_EVALUABLE` for a version that cannot be evaluated yet.** Compilation failures and configuration or evaluation failures at run time (`ErrPolicyConfiguration`, `ErrEvaluation`) on a version chosen by the analyst are content problems the caller can fix, so the response is 422 with the cause in `message`. In the Decision API the same failure is a 500, because a broken active policy is a server error. Invalid applicant data stays `422 INPUT_VALIDATION_ERROR`, the same as for decisions.
7. **Permission `policy:simulate`.** This permission already exists in the role matrix and only `RISK_ANALYST` has it. Approvers and auditors cannot simulate (they are not in the matrix). If the approval review needs it, the matrix is changed in that ticket.
8. **Bodies are not logged.** Request and response bodies contain the applicant's financial data, so `logging.BodyWithheld` withholds every path `/api/v1/policy-versions/.../simulate`, including paths with an empty id that match no route, because their body is still applicant data.

## Rejected alternatives

| Alternative | Reason rejected |
|---|---|
| Write a second evaluation in the `simulation` module | Section 12 asks for the same core. Two copies will drift apart. |
| Freeze a temporary snapshot for the draft, then use the Decision API cache | It writes to the database or to the production cache for an operation that must have no side effects. A key without a checksum is not immutable. |
| Store simulations (table `simulation.runs`) | Nothing consumes them in M4, and Section 12 forbids affecting production metrics. It can be added if backtesting (v1.1) needs it. |
| Map an incomplete draft to 500 like decisions | An incomplete draft is a normal state while editing, not a server error. A 500 also hides the cause the analyst needs. |
| Move `resolvedPolicy` to `policy/domain` | `Evaluate` produces `decision/application.Outcome`. Moving it would make `policy` depend on `decision`. The shared function stays in the `decision/infrastructure` adapter, which already bridges both. |

## Consequences

- A simulation and a decision for the same content and applicant give exactly the same trace (tested in `tests/feature/simulation_test.go` and `database/seeders/demo_simulation_test.go`).
- `simulation/infrastructure` depends on `decision/infrastructure`. If the evaluation core is later moved to a shared package, both adapters move together.
- Simulations do not appear in the audit log until RF-022.
