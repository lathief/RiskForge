# ADR 0010: Decision matrix as score intervals that cover the scorecard range

- Status: Accepted
- Date: 2026-11-24
- Ticket: RF-009 (`SYSTEM_DESIGN.md` sections 9.8, 10.4, 20.3)

## Context

Section 10.4 says the decision matrix maps the total score to a grade and a decision, must be complete for the *supported score domain*, must not overlap, uses explicit interval semantics, and that a score without a row is a configuration error, never a default `APPROVE`. Section 20.3 gives an example domain of 0..900 with `[650, 901)` so that 900 is included. The design does not say where the "supported score domain" comes from.

## Decision

1. **Same intervals as bins.** A row is `[min_score, max_score)`, ascending, contiguous with no gaps and no overlaps, with open bounds only at the ends (ADR 0009). One rule applies to scorecard and matrix, and its validation is written with the same issue codes (`gap`, `overlap`, `min_not_less_than_max`).
2. **Score domain = `score_range` of the scorecard of the same version.** That range is computed exactly from the scorecard (base score + lowest/highest points of each characteristic). The matrix must cover it (`does_not_cover_score_range`). There is no separate domain configuration that can get out of sync with the scorecard. If the scorecard changes, the domain changes with it. The 0..900 domain of Section 20.3 remains valid as a matrix because it covers the demo scorecard (420.00..685.00).
3. **Checked at PUT and at submit.** `PUT` of the matrix checks coverage against the scorecard stored at that moment. `PUT` of the scorecard does not check the matrix, so analysts are free to choose the editing order. `GET` of the matrix shows `covers_score_range` so a mismatch is visible, and submit checks again and rejects (`POLICY_VALIDATION_FAILED`, path `decision_matrix.`).
4. **No default.** Every row must state one of the three decisions, in the domain and with a CHECK constraint in the database. `Lookup` returns an error for zero or multiple rows, never a decision.
5. **Score `NUMERIC(12,2)`.** Bounds use the same representation as points, so the comparison with the exact total score and the stored form are the same as what was validated.
6. **One table.** `policy.decision_matrix_rows` as in Section 7. There is no header table: a matrix without rows has no meaning, and "no matrix" = no rows. Unique `(policy_version_id, row_order)`. A trigger rejects writes when the parent version is not `DRAFT`.
7. **Replace everything, and DELETE**, like RAC and scorecard (ADR 0008, 0009).
8. **Additional output is deferred.** The "optional demonstrative output fields" (Section 10.4) are not built yet, only `label`. The shape of the decision response is set in RF-014, and adding output columns before there is a consumer would guess the contract.

## Alternatives

- **A separately configured domain (for example 0..900 in the policy):** it can get out of sync with the scorecard, and a valid score could fall outside the domain.
- **A fixed domain from a constant:** does not suit a scorecard with negative scores or scores above 900.
- **Sorting rows automatically:** hides typos (ADR 0009 item 3).
- **Checking the matrix on PUT of the scorecard:** forces an editing order and makes a scorecard change fail because of another section.

## Consequences

- RF-010 adds completeness: a submitted version must have a scorecard and a matrix, so matrix coverage is always checked against a real scorecard. For now, a matrix without a scorecard is only checked for continuity.
- RF-013 uses `DecisionMatrix.Lookup` and applies the precedence of Section 10.4.
- Migration rollback deletes all matrices (`docs/DEVELOPMENT.md`).
