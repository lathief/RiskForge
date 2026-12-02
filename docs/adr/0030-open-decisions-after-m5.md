# ADR 0030: Decisions that were open after M5 and OPS

- Status: Accepted
- Date: 2026-11-29
- Ticket: DOC-003, after the DOC-002 review of `main` (`b37ca47`). The owner accepted the recommended option for every question below.

## Context

After milestones 1 to 5 and OPS-01 to OPS-06, eleven questions were still open. Some were named as undecided in earlier ADRs and in `SYSTEM_DESIGN.md` section 23:

- ADR 0026 decision 7: "the registry, credentials, and tag policy are not decided yet".
- ADR 0028: the in-flight limit of 64 "is not a production calibration".
- ADR 0016 and ADR 0023: no retention for applicant input (SEC-01).
- ADR 0024: requiring `step` in approval actions (M4-REL-04) "needs a contract version decision".
- `SYSTEM_DESIGN.md` section 23: questions 1 to 6 (policy scope, scheduled activation, rate output in the demo, local login or OIDC, audit retention, load target).

The others came from the remaining tasks of the plan (Tasks 5b, 6, 10, 11, 13, 14) and from repository housekeeping. None of them blocks the next work, but several change how a task is built, so they are recorded together here instead of being decided again inside each ticket.

## Decision

1. **Hosting target: one VM with Docker Compose, as a reference, not a commitment.** Designs assume one application instance and one PostgreSQL 18 reachable over TLS. They must not depend on features of a specific platform (no Kubernetes objects, no managed-database extensions, no cloud IAM). Backups and the restore drill (Task 5b) use `pg_dump` and `pg_restore`; WAL archiving is documented as the production choice. A managed PostgreSQL or Kubernetes needs a new ADR.
2. **Regulatory review: none while the data is synthetic.** The ADRs of Task 11 (retention and erasure, UU No. 27/2022 on personal data protection) and Task 13 (applicant-facing decline reasons, OJK consumer protection rules) link the official sources they rely on and carry the line "Not reviewed by a compliance or legal reviewer. Required before any real personal data." This is not legal advice.
3. **Pilot: none planned.** The API contract may change in place until the first client outside this repository exists. The first such client, or the first use of real applicant data, ends this decision and triggers decisions 8 and 2 respectively.
4. **Browser tests for the approval review page (Task 14): HTTP tests now, Playwright later.** Go HTTP tests check the page, its headers, its Content-Security-Policy, and the API calls it makes. Playwright in a separate container is added only if the page becomes part of a regular workflow, with its own ADR (a new dependency and a slower CI job).
5. **Merged branches: delete them, and tag the milestone merges first.** Annotated tags on the merge commits of the milestone pull requests keep the history easy to find: `m1` on `5bf6748` (PR #5, M1 hardening, after RF-001 to RF-004 in PR #1 to #4), `m2` on `a3bd3fc` (PR #6), `m3` on `61e8b3d` (PR #7), `m4` on `ebb85b4` (PR #9, after PR #8), `m5` on `fdd3354` (PR #10), and `ops` on `caa6115` (PR #17); then the merged `feature/RF-*`, milestone, `docs/*`, `fix/*`, and `feature/OPS-*` branches are deleted locally and on `origin`. Pull requests keep their commits after the branch is gone. The owner runs the deletion, because it changes the shared remote.
6. **Dependabot.** The `alpine` 3.22 to 3.24 update may be merged after its CI passes; it does not remove the OpenSSL line of the `Dockerfile` (SEC-23), because 3.24 ships the same 3.5.9-r0. The `expr-lang/expr` 1.17.8 to 1.18.1 update is held until the fuzz targets of TST-12 exist and assert that `ruleengine.Analyze` accepting an expression implies `CompileRules` compiling it (ARC-12). Later `expr` updates follow the same rule.
7. **Erasure of applicant input (Task 11): a separate table.** Applicant input moves from `decision.runs.input_snapshot` and `decision.rule_traces.inputs` to a new table (for example `decision.run_inputs`) that a retention job may delete from. `decision.runs` and `audit.events` stay append-only and hold no personal data. Disabling triggers in a purge function was rejected: it puts a bypass of the append-only rule into the schema.
8. **Contract changes: in place until the first external client, then a new version.** Breaking changes planned so far (a required `step` in approval actions, M4-REL-04; the short response for API consumers, SEC-20; decline reasons, FEAT-02) change `/api/v1` directly and bump `info.version` of `openapi.yaml`. After decision 3 ends, a breaking change needs `/api/v2` next to `/api/v1`, with a deprecation date for the old one.
9. **Login: local authentication stays (`SYSTEM_DESIGN.md` 23, question 4).** JWT issued by the API, completed by Task 9 (logout, password change, per-account throttle, token revocation through `tokens_valid_after`). OIDC is a future option and is not built.
10. **Performance target: no SLO yet (`SYSTEM_DESIGN.md` 23, question 6).** `docs/BENCHMARK.md` remains a baseline for comparison, not a target. A target (for example p95 of `evaluate`) is set only together with a real hosting decision (decision 1) and real traffic.
11. **Registry and tags: GitHub Container Registry, when a release workflow is written (ARC-11).** Images are published as `ghcr.io/lathief/riskforge`, tagged with the semantic version of a Git tag `vX.Y.Z` and referenced by digest in deployments, with an SBOM, build provenance, and a keyless signature. `VERSION` and `COMMIT` are passed as build arguments (OPS-05). No `latest` tag. Until that workflow exists, nothing is published (ADR 0026 decision 7 stays true).

Questions 1 to 3 of `SYSTEM_DESIGN.md` section 23 are closed by what is built: one policy scope per product is enough for the MVP; the final approval publishes at once and atomically (ADR 0021; scheduled activation stays M4-ARC-05); rate and limit output is not part of the demo. Question 5 (audit retention outside a demo) is answered for applicant input by decision 7; retention of `audit.events` itself stays open and is decided in the Task 11 ADR.

## Rejected alternatives

| Alternative | Reason rejected |
|---|---|
| Decide each question inside the ticket that needs it | The same question (hosting, contract versioning) affects several tickets; deciding it once avoids contradicting answers. |
| Managed PostgreSQL or Kubernetes as the target now | No deployment exists yet; it would shape Task 6 and Task 5b around a platform nobody chose. |
| A purge function that disables the append-only triggers | It is a bypass of the rule the triggers exist for, owned by a role that must then be guarded too. |
| `/api/v2` for every breaking change from now on | There is no client to protect yet; two versions double the contract, tests, and Postman collection. |
| Keep every merged branch | 44 branches with no unmerged commit make the branch list hard to read; tags and pull requests keep the history. |
| Merge the `expr` update now | The rule engine's safety depends on the node types of that library, and there is no test yet that would catch a new construct being accepted. |

## Consequences

- Task 6 creates the runtime role in a migration with `DB_APP_PASSWORD` (decided earlier in the plan) and assumes a plain PostgreSQL that allows `CREATE ROLE`.
- Task 11 is a schema change (a new table and a data migration), not only a function. Its ADR also decides the retention of `audit.events`.
- Tasks 8, 10, and 13 may break the current contract; each one bumps `info.version`, regenerates Postman, and lists the change in its pull request.
- The two Task 11 and 13 ADRs are marked as not legally reviewed. Using real personal data requires that review first.
- Decision 5 is carried out by the owner; this repository only records the commands in `docs/DEVELOPMENT.md`.
- Each decision ends with the event named in it (a deployment, a first client, real data); then a new ADR supersedes the part that changes.
