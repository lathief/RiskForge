# ADR 0008: RAC rules, a restricted expression language, and checks before saving

- Status: Accepted
- Date: 2026-11-22
- Ticket: RF-007 (`SYSTEM_DESIGN.md` sections 3, 9.6, 10.2, 15)

## Context

Section 10.2 defines the shape of a RAC rule (rule code, reason code, expression, action on failure, order) and says expressions are compiled and type-checked before they become active. Section 3 chose `expr-lang/expr` as the language, and Section 15 requires that an expression may only access allowed variables and functions. An expression is written by an analyst and later run against applicant data, so whatever can be written must already be restricted when it is saved.

## Decision

1. **One table, explicit order.** `policy.rac_rules` stores rules per policy version with `rule_order`. Unique `(policy_version_id, rule_code)` (Section 7.2) and unique `(policy_version_id, rule_order)`, so the evaluation order is always total and the same on every read. The order is the position in the `PUT` array. Clients do not send an order number.
2. **Replace the whole list.** `PUT .../rac-rules` replaces the list in one transaction with a lock on the version row. A per-rule alternative (POST/PATCH/DELETE) forces client and server to maintain order and uniqueness across many calls and opens half-finished states. A single list can be validated as a whole and compared with what is stored, so an identical request writes nothing.
3. **The language is restricted by an AST allowlist, not only by `expr` options.** The text is parsed (`parser.Parse`), the tree is walked, and only these nodes pass: identifiers, number and boolean literals, `nil`, lists, and unary and binary operators from a fixed list. Functions, built-ins, strings, member access, slicing, ternary, maps, closures, declarations, and operators such as `??`, `**`, `matches` are rejected with `unsupported_syntax`. Type compilation then uses `DisableAllBuiltins`. This way, new features that appear in later `expr` versions do not automatically become part of our language: an unknown node falls into the `default` branch and is rejected.
4. **Three stages, stop at the first one that fails.** Syntax, then subset and variable names, then type and boolean result. The message stays about the real error (a misspelled variable is reported as `unknown_variable`, not as the type error that follows from it). Stable issue codes: `syntax_error`, `unsupported_syntax`, `unknown_variable`, `type_error`. `message` explains in words.
5. **Types come from the dictionary.** `INTEGER`, `DECIMAL`, and `BOOLEAN` at the dictionary version pinned by the draft (ADR 0006, 0007). The type checker models `DECIMAL` with `float64` only to check types. This is not a decision about how to compute. How decimal values are computed exactly at runtime (a separate ADR in RF-012) is not bound by this choice, because the check only makes sure the operator applies to numeric types.
6. **Pure package.** The checks live in `app/modules/ruleengine` and do not import Goravel, HTTP, or SQL. The policy module uses it through `domain.ValidateRules`.
7. **All problems at once, with paths.** `ValidateRules` collects all problems of the list (`rules[2].expression`) and stores nothing if there is even one. `details[].message` is added to the shared error shape (optional, only filled when needed).
8. **Reason code is required and may be shared.** Use case 3 (Section 4) requires every rule to have a reason code. Reason codes are not unique, because two rules can reasonably explain the same outcome. Clients match on `reason_code` and do not depend on `rule_code`.
9. **Rechecked at submit.** Clone copies rules without validation, and `PATCH` can point a draft to another dictionary version, so rules may no longer match. Submit checks everything again and answers `422 POLICY_VALIDATION_FAILED` (the draft stays `DRAFT`). Rules that pass go into the snapshot in order and into the checksum.
10. **Frozen in the database.** A trigger on `policy.rac_rules` checks the status of the parent version on every insert, update, and delete and rejects anything except `DRAFT`. The RF-006 freeze thus covers rules even if the service is bypassed.
11. **Eligibility rules live here, not in the dictionary.** The minimum age of 21 is the rule `RAC_MIN_AGE`, which produces `REJECT`. The `age_years` range in the dictionary stays a data sanity limit (ADR 0006).

## Alternatives

- **Rely only on `expr.DisableAllBuiltins` and `expr.Env`:** still allows member access, strings, and other operators, and opens the language every time the library adds a feature. The AST allowlist is stricter and testable.
- **A custom language or JSON tree for conditions:** more controlled, but adds a parser and a format to maintain. Section 3 already chose `expr`.
- **Endpoint per rule:** see item 2.
- **Check only at evaluation time:** the analyst learns only after publication. Section 10.2 requires checking before activation.

## Consequences

- New dependency: `github.com/expr-lang/expr` v1.17.8, used only by `ruleengine`. After raising its version, run the `ruleengine` tests. `TestUnsupportedSyntaxIsRefused` and the `default` branch in `Visit` keep new constructs from passing.
- RF-012 adds evaluation in the same package, uses the checked AST, and decides the decimal representation and the behavior of `nil` on `nullable` variables. The current check does not reject `x == nil` on a `required` variable.
- RF-008 and RF-009 add their snapshot sections and submit gates with the same pattern. RF-010 unifies all gates.
- Short list of differences from the design: there is no endpoint per rule. `PUT` replaces the whole list.
- Migration rollback deletes all RAC rules, like any other table (`docs/DEVELOPMENT.md`).
