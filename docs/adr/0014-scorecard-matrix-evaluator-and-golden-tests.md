# ADR 0014: Scorecard and matrix evaluator, precedence, and golden test execution
- Status: Accepted
- Date: 2026-11-26
- Ticket: RF-013 (`SYSTEM_DESIGN.md` sections 9.3, 9.9, 10.3, 10.4, 12)

## Context
RF-012 evaluates RAC rules. Sections 10.1 to 10.4 ask the pipeline to continue with the scorecard (one bin per characteristic, total score), the matrix lookup, and the final precedence. Section 9.9 promises that RF-013 replaces the pending check `golden_test_execution` with real execution, and that submit rejects required test cases that fail. The functions `SelectBin`, `TotalScore`, and `Lookup` have existed in the policy domain since RF-008 and RF-009 and are commented as functions that the evaluator will use.

## Decision
1. **The decision evaluator lives in `policy/domain`** (`CompilePolicy`, `CompiledPolicy.Evaluate`), not in `ruleengine`. Scorecard and matrix are validated policy domain types. Moving them to `ruleengine` would duplicate the types and the interval rules. `ruleengine` stays the expression language package (RF-007, RF-012) and is called from `CompilePolicy`. `SelectBin`, `TotalScore`, and `Lookup` are used as they are, so validation and evaluation share one `[min, max)` definition.
2. **No parallel pipeline.** The simulator (RF-017), the Decision API (RF-014), and golden tests call the same `CompiledPolicy.Evaluate` (Section 12). `CompiledPolicy` is immutable and goroutine-safe, ready to be cached (RF-016).
3. **A hard RAC `REJECT` stops the pipeline before the scorecard.** The result is `REJECT` without score and without grade (Section 10.1: "Build Rejected Result").
4. **Precedence is a pure function** `Precedence(racRejected, matrix, referFlag)`: hard RAC `REJECT` > matrix `REJECT` > soft RAC `REFER` > matrix `APPROVE`/`REFER`. It is tested as a full table, and the `Result` keeps the matrix decision before precedence (`MatrixDecision`).
5. **Exact score.** Total = `base_score` + bin points, summed with `big.Rat` and formatted to two decimals only at output. Facts are the same `*big.Rat` that RAC rules read, so the exact `dsr_ratio` is compared with bin boundaries without rounding.
6. **Missing data.** A `nil` fact uses `missing_points` if present. If it is absent, it is a `POLICY_CONFIGURATION_ERROR`, not a silent zero (Section 10.3). A key that is absent in `Facts`, or a fact that is not a number, is a `ScoringError` (`EVALUATION_ERROR`).
7. **No default values.** A value that no bin contains, or a score that no matrix row contains, wraps `ErrPolicyConfiguration`. Never a default `APPROVE` (Section 10.4). `CompilePolicy` checks again that the scorecard and matrix exist, their variables are numeric, and the matrix covers `score_range`.
8. **The matrix has no reason code.** A matrix result of `REJECT` or `REFER` has empty `ReasonCodes`. The explanation is the grade, score, and matrix row in the trace. Adding a reason code column to the matrix changes the API contract and is left for RF-014.
9. **Golden tests are executed by `ValidatePolicy`** through the port `InputPreparer` (input validation + feature builder from the dictionary module, provided by an infrastructure adapter), because the policy domain does not import the dictionary domain. One validation function is the single source for `POST .../validate` and submit.
10. **Comparison.** `DECISION`: the decision must be equal. Reason codes are compared as a set, and an empty list means "none" (stricter, so a regression that adds reasons is visible). Grade is compared only when stated (grade is optional in the RF-010 contract). `INPUT_VALIDATION_ERROR`: the input must be rejected. A technical failure never passes.
11. **Only required test cases block.** Optional cases are run and reported in `golden_tests` but do not become issues. Section 9.9 says "required cases".
12. **Execute only when the static checks are clean.** An invalid policy cannot be compiled. Static issues are more informative than hundreds of derived mismatches. When it is skipped, `pending_checks` lists `golden_test_execution` with a reason, so "not run" is never read as "passed". When everything runs, the list is empty.
13. **Input checks when saving a test case use the feature builder.** `CheckInput` now calls `BuildFeatures`, so a `DECISION` case with zero `monthly_income` is rejected at `PUT` with the same issue as when executed, and an `INPUT_VALIDATION_ERROR` case that only violates a formula precondition can be saved. A dictionary that cannot be computed falls back to the plain `ValidateInput`. Its configuration error appears when the golden tests run.

## API contract changes
`POST /policy-versions/{id}/validate` adds `golden_tests` (`executed`, `passed`, `failed`, `results[]` with `actual` and `mismatches`), and `pending_checks` is now empty when all checks run. Submit can answer `422 POLICY_VALIDATION_FAILED` with new issues (`decision_mismatch`, `grade_mismatch`, `reason_codes_mismatch`, `input_rejected`, `validation_error_not_raised`, `evaluation_failed`). OpenAPI goes to 0.11.0, and Postman is regenerated. The old response shape remains valid (fields are added, none removed).

## Rejected alternatives
| Alternative | Reason rejected |
|---|---|
| Putting the scorecard and matrix evaluator in `ruleengine` | Duplicates the types and interval rules, or makes `ruleengine` import the policy domain. |
| Running golden tests only at submit | `validate` is a submit dry run (ADR 0011). Analysts must see failures before submit. |
| All cases block | Section 9.9 and `required` in the RF-010 contract distinguish them. Optional cases are information. |
| An empty reason code list means "not checked" | A regression that adds reasons would pass unnoticed. An analyst who does not care makes the case optional. |
| Rounding the score before the matrix lookup | Points already have at most two decimals, so the sum is exact. Nothing needs rounding. |

## Consequences
- Changing rules, scorecard, or matrix so that the result of a required case changes now holds back submit until the case is updated. That is the purpose of this feature, but tests that create a complete draft must compute their expectations from the policy (`complete()` in tests).
- A version that was frozen before RF-013 and does not pass execution will show `valid: false` on `validate`. Nothing is rewritten. The snapshot does not change.
- `validate` for a large version runs up to 100 cases. Each case is cheap (sub-millisecond).
