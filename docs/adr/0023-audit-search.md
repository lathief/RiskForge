# ADR 0023: Audit search and approval history

- Status: Accepted
- Date: 2026-11-24
- Ticket: RF-022 (`SYSTEM_DESIGN.md` section 7.4, 11.9, 13.1)

## Context

The append-only `audit.events` table has existed since RF-020 and is only written to. Ticket RF-022 asks for search with permissions, a history of results and approvals, and sanitized fields. Scenario 9 of Section 4: an auditor looks up an evaluation result together with the policy version and trace. In M4 only publish and workflow configuration are events. Submit, intermediate approvals, and rejections exist only in `approval.actions` (M4-ARC-01). The order of events within one transaction is not fixed, because `occurred_at` uses `now()` (the start of the transaction) and the id is a random UUID (M4-REL-03).

## Decision

1. **Two read operations, one permission.** `GET /audit/events` and `GET /audit/decisions`, both `audit:read` (`AUDITOR` only). There is no write operation. Searching the audit log is not an audit event.
2. **Approval history is events owned by the aggregate, not a third endpoint.** Submit writes `APPROVAL_REQUEST_OPENED`, each action writes `APPROVAL_ACTION_RECORDED`, and closing writes `APPROVAL_REQUEST_CLOSED`, all for the aggregate `APPROVAL_REQUEST` in the same transaction as the change. The history of one request is `aggregate_type=APPROVAL_REQUEST&aggregate_id=<id>&order=asc`. The publish history of a version is the `POLICY_VERSION_PUBLISHED` event for `POLICY_VERSION`. One search mechanism serves all entities.
3. **Events contain only codes and identifiers.** The approver comment (free text) stays in `approval.actions`. Applicant data never enters (Section 7.4). A failure to write the event cancels its change, the same as publish.
4. **Two layers of sanitization.** The writer sends only identifiers. When read, `data` still passes through the same redaction as logs (`logging.RedactMap`), so values under keys such as `password` or `api_key` never leave even if a writer makes a mistake. The actor is shown as id and username.
5. **The decision list does not carry input and trace.** `GET /audit/decisions` returns the result, grade, score, reason codes, and the policy version with its checksum. The applicant input and the trace of one decision still go through `GET /decisions/{decision_id}` (an auditor may read all of them, RF-015). The query does not read the columns `input_snapshot`, `outcome`, or `rule_traces`. The body of this route is not written to `activity.log`, like the decision routes.
6. **Decision search lives in the decision module.** The audit module does not read the `decision.*` tables. `HistoryService` and `DecisionRepository.Search` belong to the decision module, and the audit controller calls them.
7. **Exact order through a `seq` column.** A migration adds `audit.events.seq` (identity). The search order is `occurred_at, seq`. Adding a column is not an `UPDATE`, so the append-only trigger does not fire.
8. **Fixed parameterized filters.** Each filter is a nullable parameter in one SQL statement. No SQL is built from input. Pagination uses `page`/`per_page` (maximum 10000 and 100) like other lists. `from` is inclusive, `to` is exclusive, RFC 3339.

## Rejected alternatives

| Alternative | Reason rejected |
|---|---|
| A separate `GET /audit/approval-requests/{id}/history` | It duplicates event search. One aggregate filter already answers it. |
| Merge `approval.actions` into the history at read time | Two sources for one fact. Events in the same transaction are enough and also cover submit and closing. |
| Show applicant input in the decision list | It widens exposure of financial data without retention or masking (SEC-01). The detail of one decision is already available. |
| Order by `occurred_at, id` | The id is random, so events of one transaction can be reversed. |
| Write an event for every evaluate and every decision read | It adds one write to the hot path and to every read. Deferred (SEC-07, RF-023/RF-024 measure the impact). |

## Consequences

- Requests opened before RF-022 have no `APPROVAL_REQUEST_OPENED`, and their old actions have no events. `approval.actions` remains their record. There is no backfill (the table is append-only, and the original time cannot be proven as an event).
- A search with only the `action` filter scans `audit.events`. The indexes `(aggregate_type, aggregate_id, occurred_at)`, `(occurred_at DESC)`, and `(actor_id, occurred_at DESC)` serve the common cases. Size and extra indexes will be decided after measurement (RF-024).
- A decision search without filters orders `decision.runs` by `created_at`. There is no single index for that until the volume is measured.
- The `COUNT(*)` of each page scans the matching rows. This is enough for the demo, not for millions of events.
- Evaluate and decision reads are not audit events yet (SEC-07).
