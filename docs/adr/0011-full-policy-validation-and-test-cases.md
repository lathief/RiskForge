# ADR 0011: Full policy validation and golden test cases

- Status: Accepted
- Date: 2026-11-25
- Ticket: RF-010 (`SYSTEM_DESIGN.md` sections 9.1, 9.3, 9.9, 12)

## Context

Section 9.3 says a policy can only be submitted if all expressions are valid, every rule has a reason code, bins and matrix are unambiguous, and the required test cases pass. Section 9.1 makes *regression test cases with expected results* part of the package, and Section 12 asks for golden tests (example 20.4, age limits, blacklist, invalid input, `monthly_income` 0). RF-007..RF-009 already check expressions, scorecard, and matrix at submit, each through its own function, but a version can still be submitted without a scorecard or matrix, and test cases have no place yet.

The main problem: "required test cases must pass" means running the input through the policy and comparing decision, grade, and reason codes. The evaluator (feature builder RF-011, RAC RF-012, scorecard and matrix RF-013) does not exist yet.

## Decision

1. **One validation function.** `domain.ValidatePolicy(content, dictionary, checkInput)` runs all checks on the stored content and returns a report. Submit and `POST .../validate` call the same function, so the *dry run* and submit cannot disagree. Issue paths follow the editing endpoints, starting with `scorecard.` and `decision_matrix.`.
2. **Completeness.** Submit needs a scorecard, a decision matrix, and at least one `required` test case (`missing_section`, `no_required_test_cases`). RAC rules are optional: a policy that uses only the score is still meaningful, while a policy without a score or without a matrix cannot produce a decision.
3. **Test cases as relational data with JSONB input.** `policy.test_cases` has one row per case. `input` is JSONB (Section 7.1 allows JSONB for *test input*). Expected results are in columns (`expected_outcome`, `expected_decision`, `expected_grade`, `expected_reason_codes`) with CHECK constraints. A trigger freezes the table when the parent version is not `DRAFT`. Replace everything through `PUT`, like RAC, scorecard, and matrix (ADR 0008..0010).
4. **Two kinds of result.** `DECISION` (with a decision, optionally grade and reason codes) or `INPUT_VALIDATION_ERROR`. The second is needed because Sections 8 and 12 test that invalid input becomes an error, not `REJECT`.
5. **What can be checked now is checked now.** References (dictionary input variables, grades in the matrix, reason codes in the RAC) and the input itself: the input is run through the dictionary `ValidateInput` (RF-005), so a `DECISION` case with input that the dictionary rejects, or an `INPUT_VALIDATION_ERROR` case with input that is accepted, fails right then. The policy domain does not import the dictionary domain. The call goes through the port `DictionaryReader.CheckInput`, implemented by an infrastructure adapter.
6. **What cannot be checked yet is reported as pending.** Executing golden tests against the evaluator is listed in `pending_checks` (`golden_test_execution`) in every report. It is never reported as passed. RF-013 replaces it with real execution, and submit then rejects required cases that fail.
7. **`validate` uses the `policy:submit` permission.** It is a submit dry run. An analyst who may submit needs to see the rejection reasons before trying. It applies to any status. A frozen version is checked again against the dictionary it pinned.
8. **Snapshot format 2.** The snapshot contains `test_cases`, which are part of the checksum. Existing format 1 snapshots are not rewritten, because the checksum covers them. Readers tell them apart by `format`.

## Alternatives

- **Postpone RF-010 until the evaluator exists:** submit would still accept a policy without a scorecard or matrix, and test cases could not be written until M3. Checking what can be checked now and marking the rest is more honest and more useful.
- **A simple evaluator in RF-010:** it would duplicate RF-011..RF-013 and give a "pass" result that can differ from the real evaluator.
- **Reporting golden tests as passed or silently skipping them:** misleading. `valid: true` would be read as "the policy is proven correct".
- **All test cases in one JSONB column per version:** no `case_code` uniqueness or consistency CHECKs in the database.
- **Endpoint per test case:** the replace-everything pattern is already used in all other sections and is enough for at most 100 cases.
- **`validate` with `policy:read`:** auditors and approvers can read the content, but validation is an analyst step. This permission can be opened later without breaking the contract.

## Consequences

- All new content sections (for example the feature definitions of RF-011) enter through `domain.Content`, `loadContent`, and `ValidatePolicy`.
- Tests that only want to submit must complete the version first (the `submit` helper in tests).
- RF-013 removes `golden_test_execution` from `pending_checks` only after real execution and its tests exist.
- Migration rollback deletes all test cases (`docs/DEVELOPMENT.md`).
