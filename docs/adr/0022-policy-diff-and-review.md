# ADR 0022: Policy diff and approval review

- Status: Accepted
- Date: 2026-11-23
- Ticket: RF-021 (`SYSTEM_DESIGN.md` section 11.4, 11.8)

## Context

Section 11.4 asks that an approver sees the changes compared with the active version: RAC rules that are added, changed, or removed. Changes to scorecard characteristics, bins, and points. Changes to matrix thresholds, grades, and decisions. Changes to dictionary inputs and derived formulas. The results of regression tests and a summary of the simulation impact. The planning table in Section 13.1 puts the diff in `GET /approval-requests/{id}`.

## Decision

1. **The diff lives in the policy domain and is pure.** `CompareVersions(base, target)` works on the existing `Content` and dictionary (draft content tables, or frozen versions that triggers lock), with no database. Items are identified by stable keys: `rule_code`, characteristic code, the order of bins and matrix rows, variable code, test case code. Values are text exactly as stored, so the reviewer reads the same values that are evaluated.
2. **Test case inputs are compared in canonical form** (sorted keys), so JSON key order is not a change.
3. **Derived formulas are not diff items.** Formulas are in code and change only together with the evaluator version (Section 8.2). The snapshot contains `evaluator_version`, which is rejected at evaluation if it is not supported.
4. **The default base is the active version.** If the target is the active version or there is no active version, the base is the version it was cloned from. With neither, there is no base. An explicit base must come from the same package.
5. **Test results and impact use the same evaluation core.** The validation report of the target (`ValidatePolicy`, including golden tests) and the impact: the test cases of the target are run with the base and the target (`CompilePolicy`, `RunTestCases`), and then the decisions, grades, and reason codes are compared as sets.
6. **Review is its own operation.** `GET /approval-requests/{request_id}/review` returns the request and the comparison. `GET /approval-requests/{id}` and the list stay light because they do not compile two policies per row. `GET /policy-versions/{version_id}/diff` serves the analyst before submit.
7. **The base is computed at read time, not stored.** The review shows the comparison with the active version at the time of the call, which is the version that will be replaced if the last approval publishes.

## Rejected alternatives

| Alternative | Reason rejected |
|---|---|
| The diff inside `GET /approval-requests/{id}` | Every request read and every list item would load and compile two versions. |
| A generic JSON snapshot diff (JSON Patch) | A non-technical reviewer cannot read it, and it depends on the snapshot layout. |
| Store the diff at submit | The active version can change before the review, so a stored diff can mislead. |
| Match matrix rows by score range | A shifted range would look like a delete plus an add. Order is easier to read. |

## Consequences

- One review compiles up to three policies (the target for validation and for impact, the base once) and runs the test cases up to three times. The cost is about three times `validate` and is not cached (`BACKLOG.md` M4-SEC-04).
- A matrix row inserted in the middle appears as several `MODIFIED` rows and one `ADDED`.
- Impact covers only stored test cases. Historical backtesting is v1.1.
