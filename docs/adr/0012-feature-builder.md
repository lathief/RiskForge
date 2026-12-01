# ADR 0012: Feature builder for derived variables
- Status: Accepted
- Date: 2026-11-26
- Ticket: RF-011 (`SYSTEM_DESIGN.md` sections 8, 8.2, 10.1)

## Context
Section 8 asks for `DERIVED` variables (`dsr_ratio`, `net_disposable_income`) to be computed by a testable feature builder, with deterministic decimal math, handling of invalid input that does not become `REJECT`, and formula/version definitions that can be recorded in the trace. RF-005 only defines the type, unit, and scale of derived variables. The questions to answer: where the formulas are stored, how numbers are computed and rounded, and how failures are separated into bad input and bad configuration.

## Decision
1. **Formulas live in code** (`app/modules/dictionary/domain/feature.go`), in a small registry `Formula{Code, Version, Expression, Inputs}` with a typed compute function. Changing a formula means raising `Version`. The `dictionary.feature_definitions` table mentioned in Section 7 is not created.
2. **Arithmetic uses `math/big.Rat`**, no `float64`. Results are exact (`Exact()`, for example `5/24`). Rounding happens only in `Display()` to the dictionary `scale`, half away from zero (the behavior of `Rat.FloatString`). The evaluator compares exact values.
3. **Pure package.** `BuildFeatures(dictionary, input)` does not import Goravel, HTTP, or SQL, and does not read the clock. It lives in `dictionary/domain` because it uses `Variable` and `ValidateInput` and must not duplicate the type/range rules (`docs/DEVELOPMENT.md`).
4. **Two kinds of failure, two error types.** Problems with the applicant input produce `*InputError` (a sorted list of `FieldError`). A dictionary that cannot be computed produces an error that wraps `ErrFeatureConfiguration`, checked before the input. Neither is `REJECT`.
5. **Formula preconditions are enforced by the builder**, not only by dictionary ranges: `monthly_income > 0` (the divisor) and `existing_installment >= 0`. Dictionary ranges can be changed by an analyst. Division by zero must not depend on that configuration.
6. **Derived values must not be sent.** A key of a `DERIVED` variable in the input is rejected (`derived_not_allowed`), consistent with the RF-010 test cases, so callers cannot choose their own ratio.

## Rejected alternatives
| Alternative | Reason rejected |
|---|---|
| A `feature_definitions` table with formula expressions evaluated at runtime | No reader/writer in M3, and free expressions conflict with Section 8 contract 4. Formulas editable through data would also make replay depend on table contents. |
| Formulas written as the same `expr` expressions as RAC | Adds a decimal evaluator to the DSL before RF-012 decides decimal semantics (ADR 0008). Two arithmetic paths produce rounding differences. |
| `shopspring/decimal` | Adds a dependency. Decimal division forces a certain precision in the middle of a computation, which conflicts with "rounding only at output". `big.Rat` is already used in the dictionary, scorecard, and matrix. |
| Rounding `dsr_ratio` to 6 digits before comparing it with bins | A `[min, max)` bin could select the wrong bin near a boundary. Section 8 contract 6 forbids it. |
| Ignoring (overwriting) derived keys sent by the caller | Hides client mistakes and makes the same request mean something different from what was sent. Rejecting is safer and consistent with RF-010. |

## Consequences
- Ratios and differences are exact and deterministic. The same input gives the same result (tested repeatedly).
- A new `DERIVED` variable with a `code` other than these two formulas can be created through the dictionary API, but `BuildFeatures` will return `ErrFeatureConfiguration` for that dictionary. Rejection at `POST /dictionary/variables` is deferred (see `docs/M3_NOTES.md`), because it changes the API contract and needs a product owner decision.
- Adding a formula means changing code, adding tests, and raising the version. It is not a policy change.
- The formula version is not yet in the policy snapshot. Consequence: two policy snapshots made before and after a formula change give the same checksum. RF-015 must store `FormulaVersion` in the trace/run, and before the first formula is raised to version 2 the snapshot needs to record the formula version.
- Configuration failures will be mapped to `POLICY_CONFIGURATION_ERROR` by the Decision API (RF-014), and input failures to `INPUT_VALIDATION_ERROR`.
