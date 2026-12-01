# ADR 0015: Decision API and active policy resolution
- Status: Accepted
- Date: 2026-11-27
- Ticket: RF-014 (`SYSTEM_DESIGN.md` sections 7.2, 9.2, 9.3, 10, 13)

## Context
RF-011 to RF-013 produced a pure evaluation core. RF-014 exposes that core over HTTP for API consumers: `POST /api/v1/decisions/evaluate`. Three things do not exist yet: the table that points to the active policy (`active_policy_bindings`, Section 7.2), the way a version becomes `ACTIVE` (the approval workflow and atomic publish are M4, RF-018 to RF-020), and result storage and idempotency (RF-015).

## Decision
1. **One endpoint, no persistence.** `POST /decisions/evaluate` returns the decision and the full trace, but stores nothing and does not yet have `decision_id`, `GET /decisions/{id}`, or `Idempotency-Key` (all RF-015). That header is not read, and OpenAPI says so. Because evaluation is pure, the same request gives the same response while the active version is the same. That is not an idempotency guarantee.
2. **A separate `decision` module** (`application` with the ports `PolicyResolver`/`ResolvedPolicy`, `infrastructure` as the adapter to the policy and dictionary modules). The use case does not import other modules. Its result types (`Outcome`, rule and score trace) belong to the decision module. The controller only maps errors to HTTP.
3. **Table `policy.active_policy_bindings`** (`package_id` as primary key, `policy_version_id` unique). A trigger rejects a pointer to a version that is not `ACTIVE` and to a version of another package (Section 7.2: the pointer never points to a draft). One row per package means one active version per product and scope. The migration is also added to the test `TRUNCATE` list.
4. **Resolve once at the start.** `PolicyService.ActiveVersion` reads one row (join of package, binding, version), checks the product (`404` if absent, `409 POLICY_NOT_ACTIVE` if inactive or without a binding), and verifies the snapshot checksum. A corrupt snapshot or one that is not `ACTIVE` is a server error, not "no policy". Evaluation uses only that frozen snapshot and does not read the content tables again, so a publish while the request is running does not affect it (Sections 9.3, 10.6).
5. **`ParseSnapshot` (the inverse of `BuildSnapshot`)** reads the dictionary, rules, scorecard, and matrix from the snapshot. An unknown format or evaluator version is `ErrUnsupportedSnapshot` (configuration), not a guess. Test cases are not read. Compilation happens per request until the RF-016 cache.
6. **Activation only through the development seeder.** `DemoActivePolicySeeder` (only `APP_ENV` local/testing, run through `db:seed`) submits the demo draft through `PolicyService.Submit` (full validation and golden tests must pass), then in one transaction moves `PENDING_APPROVAL -> APPROVED -> ACTIVE` and binds it. This is a shortcut that Section 17 allows for demos before the approval workflow exists. It is not part of the API. No production endpoint or use case bypasses approval. The seeder does not change a package that already has an active version and only logs a warning if the demo draft is incomplete.
7. **Input contract.** Body: `application_id`, `product_code`, `applicant`. Unknown top-level keys are rejected (`not_allowed`). Inside `applicant`: keys that are not dictionary variables are rejected (`unknown_variable`, so a typo does not silently become `null`), derived values are rejected (`derived_not_allowed`), and money as a JSON number is rejected (`invalid_type`). All problems are reported at once with the path `applicant.<variable>`, status 422 `INPUT_VALIDATION_ERROR`. Invalid data never becomes `REJECT`.
8. **Error mapping** (Sections 10.5, 13.4): 401, 403 (permission `decision:evaluate`), 404 `PRODUCT_NOT_FOUND`, 409 `POLICY_NOT_ACTIVE`, 422 input, 500 `POLICY_CONFIGURATION_ERROR` and `EVALUATION_ERROR` for technical failures. The cause is logged in `error.log` and not returned. An error response never contains a decision.
9. **Response shape** follows Section 13.3 with documented deviations: `policy_version` is an object (`id`, `number`, `checksum`) because the policy version is an integer, not "1.0". `bin` is a label (nullable) with `bin_order`. Added are `derived_features` (exact value and formula version, Section 8 contract 5), `refer_flag`, `base_score`, `rac_not_evaluated`, `matrix`, and the inputs used by each rule. `execution_ms` is deliberately absent: a value that changes on every call breaks a repeatable response for idempotency (RF-015), and it is not a benchmark result.
10. **Authorization.** The permission `decision:evaluate` belongs only to `API_CONSUMER`. Per-product restriction ("authorized products", Section 4) needs `api_clients`, which does not exist yet. For now all consumers can evaluate all products.

## Rejected alternatives
| Alternative | Reason rejected |
|---|---|
| Creating a temporary `decision_id` without persistence | An id that cannot be read back misleads clients. It is added together with storage in RF-015. |
| Evaluating the latest `PENDING_APPROVAL` version when none is active | Bypasses approval. A policy that has not been approved must not decide. |
| An activation endpoint or use case | An approval bypass, which is forbidden. The workflow is M4. |
| Reading content from the tables instead of the snapshot | Two sources of truth. The snapshot and checksum are what was approved. |
| Ignoring unknown applicant keys | A typo on an optional variable becomes `null` and changes the score without being seen. |

## Consequences
- Every request parses and compiles the snapshot. The RF-016 cache removes that cost. There is no measurement yet, so there is no performance claim.
- A long-lived `rf-dev` does not get an active policy (version 1 is an empty draft), so `evaluate` answers 409 there until the database is reset. The test stack and a fresh stack get it from `db:seed`.
- RF-015 adds `decision.*`, `decision_id`, and idempotency on top of the same endpoint. Response fields only grow.
- RF-020 moves the pointer in the publish transaction. The trigger ensures only an `ACTIVE` version can be pointed to.
