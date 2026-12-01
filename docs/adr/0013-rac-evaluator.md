# ADR 0013: Pure RAC evaluator with exact arithmetic
- Status: Accepted
- Date: 2026-11-26
- Ticket: RF-012 (`SYSTEM_DESIGN.md` sections 8, 10.2, 10.5, 12)

## Context
ADR 0008 (RF-007) restricts the expression language and checks it, but defers three decisions to RF-012: how decimal values are computed at runtime, what `nil` means, and how runtime failures are told apart from a failed rule. Section 10.2 asks that a hard fail stops evaluation after recording the trace so far, a soft fail sets `refer_flag` and continues, and a runtime error is a technical failure, not a rejection. Section 8 forbids rounding in the middle of a computation.

## Decision
1. **The evaluator is written by us on top of the allowlisted AST, not with the `expr` VM.** `CompileRules` runs `Analyze` (the RF-007 rules apply again at evaluation), parses the text again with `parser.Parse`, then turns the tree into closures over exact values. The `expr` VM uses `float64`, so `0.1 + 0.2 == 0.3` is false and comparison with a 0.30 limit depends on binary rounding.
2. **Numbers are `big.Rat`.** Decimal literals are read from the source text (`0.3` becomes 3/10), not from the `float64` produced by the parser. Literals in exponent form (`1e-1`) use the shortest representation that converts back to the same `float64`. `/` gives an exact fraction (`7 / 2 == 3.5`). `%` is only for integers and is signed like Go.
3. **`nil` only has meaning in `==`, `!=`, and `in`.** `nil` equals `nil` and does not equal any value. Using `nil` with `<`, `+`, `and`, etc. is an `EvaluationError`, not a silent `false`. `and`/`or` use short-circuit like `expr`, so `x == nil or x > 3` is safe. Comparing a number with a boolean is an error.
4. **`x == nil` on a `required` variable is still accepted.** The open decision in `M2_NOTES.md` is resolved by not rejecting it: its meaning is now clear (always `false` after input is validated), it is harmless, and rejecting it adds a new validation issue to the `PUT rac-rules` endpoint, which is already live.
5. **Typed facts, a missing fact is an error.** `Facts` maps a variable code to `*big.Rat`, `bool`, or `nil` (explicit null). All variables mentioned by rules are checked before rules run (present, type matches the dictionary, `INTEGER` is a whole number), including ones that short-circuit would skip, so the result does not depend on data that happens not to be read. A missing key differs from `nil`.
6. **Result semantics.** A rule passes when its expression is `true`. A failed `REJECT` rule stops the run. Later rules are recorded in `NotEvaluated`. A failed `REFER` rule sets `ReferFlag` and the run continues. `ReferFlag` stays `true` if a soft fail is later followed by a hard fail (needed for RF-013 precedence). `ReasonCodes` are the reason codes of failed rules in rule order, each once.
7. **Two kinds of failure, neither is `REJECT`.** A rule that cannot be compiled gives a `*CompileError` for which `errors.Is(ErrConfiguration)` holds (`POLICY_CONFIGURATION_ERROR`). A failure at run time gives an `*EvaluationError` (`EVALUATION_ERROR`) without a `RACResult`, with `Partial` containing the trace of rules already finished.
8. **Trace per rule.** Every `RuleResult` contains the order, rule and reason codes, action, expression, result, and the values of the variables used (`Inputs`, sorted by code, in exact text: `5/24`, `0.3`, `null`). Non-terminating fraction values are not rounded.
9. **Immutable and goroutine-safe.** `CompiledRules` does not change after creation. `Evaluate` does not modify `Facts`. RF-016 can keep it in a cache. There is no clock, randomness, I/O, or Goravel/HTTP/SQL import.
10. **Glue.** `dictionary/domain.BuildFacts` validates input, builds features (RF-011), and produces `Facts` (an absent optional variable becomes `nil`). `policy/domain.RuleSet.EngineRules` turns stored rules into `ruleengine.Rule`. The `ruleengine` package does not import other modules. Its own `Action` and `ValueType` types are mapped in the glue.

## Rejected alternatives
| Alternative | Reason rejected |
|---|---|
| Running the `expr` program with `float64` | Not deterministic with respect to binary rounding. Conflicts with Section 8 contract 6. |
| `expr` with `expr.Operator` and a custom decimal type | Adds a dependency on VM internals and still reads literals as `float64`. The language subset is small, so our own evaluator is simpler and fully testable. |
| `shopspring/decimal` | Division forces a precision. `big.Rat` is already used across the domain and is exact. |
| `nil` treated as `false` in comparisons | Hides missing data as a rejection or a pass. Section 10.2 asks for a technical failure. |
| Evaluating all rules even after a hard fail | Conflicts with Section 10.2 and `DECISION_ENGINE.md`: a hard fail stops evaluation. |

## Consequences
- Two parses per rule (one in `Analyze`, one in `CompileRules`) happen once per compilation, not per decision.
- The evaluator and the `expr` type checker can differ if `expr` accepts a construct that the evaluator does not handle. The evaluator rejects it as a `CompileError` or `EvaluationError` and does not guess. The test `TestCompileRejectsWhatTheCheckerRejects` and the `default` branch in `convert` protect this when `expr` is upgraded.
- Scorecard and matrix (RF-013) use the same `Facts` and `big.Rat` numbers, so the exact `dsr_ratio` is compared with bin boundaries without rounding.
- There is no new endpoint. OpenAPI and Postman do not change.
