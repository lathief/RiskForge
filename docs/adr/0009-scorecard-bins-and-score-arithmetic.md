# ADR 0009: Scorecard with half-open bins that cover the variable range, and exact score arithmetic

- Status: Accepted
- Date: 2026-11-23
- Ticket: RF-008 (`SYSTEM_DESIGN.md` sections 7.1, 7.2, 9.7, 10.3, 20.2)

## Context

Section 10.3 says every characteristic contributes exactly one bin, bins must not overlap, interval semantics are consistent (`[min, max)` is suggested), zero or multiple matching bins is a `POLICY_CONFIGURATION_ERROR` that validation should prevent before publish, and points are decimals with deterministic rounding. Section 7.1 chooses `NUMERIC(12,2)` for points. The scorecard determines the credit decision, so configuration mistakes must be rejected when saved, not discovered when an application is scored.

## Decision

1. **Interval `[min, max)`.** `min_value` is included and `max_value` is not, so adjacent bins share one boundary and every value falls into exactly one bin. An empty bound means unbounded on that side. This is also the matrix semantics in Section 20.3, so one rule applies to both.
2. **Bins must cover the whole valid range of the variable.** Bins are written in ascending order. Each one starts exactly where the previous bin ends. The first bin starts at or below the dictionary lower bound (or is unbounded). The last bin ends above the dictionary upper bound (or is unbounded), because `max_value` is exclusive. Dictionary input validation (ADR 0006) already rejects values outside the range, so every value that reaches the scorecard selects one bin. A `POLICY_CONFIGURATION_ERROR` because no bin was found therefore cannot occur on a validated version, and `SelectBin` is only a safeguard.
3. **Ascending order, not sorted automatically.** Bins that are not ascending are reported as `overlap` at the wrong position. Sorting silently would hide typos. A report with a path tells the analyst which bin is wrong.
4. **`math/big.Rat` arithmetic, no `float64`.** Points and base score have at most two digits after the decimal point, so sums are exact at two digits and nothing is rounded at all. The "deterministic rounding" of Section 10.3 is satisfied because nothing is rounded. If division or weights are ever added, the rounding rule must be set in a new ADR. Bin boundaries are compared exactly with the decimal input value.
5. **Representation.** Points are `NUMERIC(12,2)` and returned with exactly two digits. Bounds are `NUMERIC(26,8)` (same as the dictionary) and returned in the shortest decimal form (`domain.CanonicalDecimal`). The repository reads them back in the same form, so the stored scorecard is exactly the one that was validated, `GET` equals the `PUT` response, and a `PUT` with the same values writes nothing.
6. **Missing data is explicit.** `missing_points` is the points when the variable is absent or `null`, only for optional input variables. Required variables and derived variables are never missing after input validation, so `missing_points` for them is rejected so that the configuration does not suggest a path that is never used.
7. **Three tables.** `policy.scorecards` (one row per version, `base_score`), `policy.scorecard_characteristics`, and `policy.scorecard_bins`. Section 7 mentions only the last two tables. The base score gets its own table so that "no scorecard" (no row) differs from "scorecard with base 0". A bin carries `(policy_version_id, characteristic_code)` with a composite foreign key to its characteristic, so the uniqueness of `(policy_version_id, characteristic_code, bin_order)` from Section 7.2 applies exactly. Triggers on all three reject writes when the parent version is not `DRAFT`.
8. **Replace everything, and DELETE.** `PUT` replaces the scorecard in one transaction with a lock on the version row, the same pattern as RAC (ADR 0008). `DELETE` is added because a draft produced by clone inherits the scorecard of its source.
9. **Derived `score_range`.** The response includes the lowest and highest possible total score. This value is not stored and not part of the snapshot. RF-009 uses it to check that the decision matrix covers the whole score range.
10. **Combined submit gate.** Submit revalidates the RAC rules and the scorecard against the draft dictionary and reports all problems together. Scorecard paths start with `scorecard.`.

## Alternatives

- **`(min, max]` or closed intervals:** `[min, max)` is suggested by Section 10.3 and used in Section 20.3. Closed intervals make a shared boundary ambiguous.
- **Reject only overlaps, allow gaps:** a value in a gap would become a `POLICY_CONFIGURATION_ERROR` at runtime, which is exactly what must be prevented.
- **`float64` points:** 0.1 + 0.2 is not 0.3. This is not acceptable for credit scores.
- **Bins as JSONB in the policy version:** loses relational constraints (Section 7.1) and the uniqueness of Section 7.2.

## Consequences

- RF-013 uses `Characteristic.SelectBin` and `Scorecard.TotalScore`, converts input values to `big.Rat` from decimal strings or JSON integers, and uses `missing_points` when an optional variable is absent. If an optional variable is absent without `missing_points`, RF-013 must decide the result (probably `POLICY_CONFIGURATION_ERROR`, or validation in RF-010 that rejects that configuration).
- RF-009 checks the matrix against `score_range`.
- Changing a variable range in the dictionary can make a scorecard stop covering the range. Submit will reject it, because validation uses the dictionary version pinned by the draft.
- Migration rollback deletes all scorecards (`docs/DEVELOPMENT.md`).
