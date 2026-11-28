# Verification log

What was actually run to accept each ticket, and the observed result. Every run used a disposable Compose project (`rf-test-*`, deleted afterwards) with a real PostgreSQL 18, and `go test -race`. This log records evidence; it is not a substitute for CI (`.github/workflows/ci.yml`, [CI.md](CI.md)). One exception is recorded where it happened: part of the M5 validation ran on the host while Docker had lost its volumes and the network was down; every gate was then run again in Compose.

## RF-001 Bootstrap (Goravel + Fiber + Compose)

- `go vet` and `go test -race` pass, including `/health/ready` against PostgreSQL and `503` when the dependency fails.
- `./artisan migrate` succeeds and is idempotent.
- `docker build .` succeeds; the image contains no `.env`, runs from environment variables, and `/health/ready` returns 200. Without `APP_KEY` the process refuses to start.

## RF-002 PostgreSQL foundation

- Transaction tests: commit across two repositories, rollback on error, on a `UNIQUE` violation, and on panic, nested transactions, and uncommitted writes invisible to other connections.
- `migrate`, `migrate:rollback`, `migrate` again succeed; repeated `migrate` reports "Nothing to migrate".
- The seven logical schemas exist; no database port is published to the host.

## RF-003 Identity and RBAC

- Passed three consecutive `-race` runs.
- Every combination of 6 demo users × 15 permissions checked over HTTP (200 or 403); anonymous access, tampered, unsigned (`alg=none`), and expired tokens all get 401; failed logins are byte-identical.
- Disabling a user or removing a role takes effect immediately for already-issued tokens.
- A data race (pooled Fiber `http.Context` passed into database calls) was found by `-race` and fixed.

## RF-004 Product catalog

- Product suite repeated three times without failures or races.
- Authorization per role, field validation, unknown fields, attempts to change `code`, pagination, status filter, 404, 409.
- 10 concurrent creates of one code give exactly one product; concurrent updates to different fields are both kept (`SELECT ... FOR UPDATE`).
- Database constraints reject invalid rows even when the service layer is bypassed.

## M1 hardening (first review)

- Feature suites repeated three times (156 subtests), no failures or races.
- Panics no longer write passwords or tokens to logs; NUL bytes give 401/422 instead of 500; login under hashing saturation gives 503 with `Retry-After`; `page` above 10000 gives 422; unknown routes give a JSON 404.
- Release image run with `APP_ENV=production`: a 70 KB body gets 413; errors appear in `docker logs` without tokens; the process runs as the non-root `app` user.
- OpenAPI 0.4.1 passes `redocly lint` with no warnings.

## LOG-001 Structured logs

- Feature suites repeated three times (177 subtests), no failures or races.
- One `activity.log` entry per request (200, 401, 404, 500) with gateway headers; passwords and `access_token` redacted in request and response bodies; `Authorization` redacted; verified `userID`; panics in `error.log` with stack trace; per-module `query.log` with duration, argument count, and transaction outcome.
- `docker compose up` then `stop` writes `starting`, `signal_received` (`terminated`), and `stopped` to `lifetime.log`; graceful stop in 1.5 s.

## DX-001 Swagger UI and Postman

- Routes, OpenAPI, and the Postman collection describe the same 8 `(METHOD, path)` operations; a mutation test (one path changed in the collection) makes the parity test fail with a clear diff.
- The generator produced byte-identical output in three consecutive runs; `--check` passes.
- `/swagger`, its three assets, and `/openapi.yaml` return 200 with correct content types; anything outside the whitelist, including path traversal, returns 404; API routes still require auth.
- The release image contains neither `public/swagger` nor `api/`; `DOCS_ENABLED=true` with `APP_ENV=production` is refused at startup.
- Docs pages and the spec contain no demo password, `JWT_SECRET`, `APP_KEY`, or JWT.

## DOC-001 Developer guides

- All seven Mermaid diagrams in `docs/` rendered without errors with `mermaid-cli`.
- Every relative link in `README.md`, `AGENT_RUNBOOK.md`, `docs/*.md`, and `docs/adr/*.md` resolves.
- Every request and response in [API_EXAMPLES.md](API_EXAMPLES.md) was captured from a running, seeded container rather than written by hand.
- Before the pull request, an independent audit compared every factual claim in the documentation with the code (endpoints, permissions, limits, env vars, file paths, test names, versions). Its findings were fixed; see the commit "docs: align documentation with the code".

## Second review (hardening + LOG-001 + DX-001)

- `go vet` and `go test -race` pass in two consecutive runs, including the new suites:
  - `ContractBehaviourTestSuite`: every secured operation answers 401 to anonymous callers in the running code, and every demo role gets 403 exactly when the permission matrix denies `x-required-permission`.
  - Parameter parity between spec and collection; `x-required-permission` values are known permissions.
  - A handler that outlives the 3 s timeout is logged as 408; a panic after the deadline reaches `error.log`.
  - Bodies off (`LOG_HTTP_BODIES=false`) keeps request and response headers; `Referer` query strings are dropped everywhere.
- `curl http://127.0.0.1:<port>/%zz` on a real server: `404 ROUTE_NOT_FOUND` (previously 500), nothing in `error.log`.
- `./scripts/smoke-postman.sh`: Newman ran the committed collection against a seeded stack, 8/8 requests as expected.
- `./scripts/update-swagger-ui.sh` re-downloaded Swagger UI 5.35.0, the sha512 matched the recorded value, and the vendored files were byte-identical to the committed ones.
- `./scripts/generate-postman.sh --check` passes with the lockfile-based, offline converter.
- Found during verification: `./artisan migrate:fresh` does not work with per-module schemas; the runbook and [SCRIPTS.md](SCRIPTS.md) now document `migrate:reset && migrate` instead.
- Release image rebuilt after the repository cleanup (scaffold `resources/` removed): `/health/ready` 200, no structured log files in `storage/logs`, every entry on stdout, `requestBody` null.

## Third review (pre-publication)

A review of the branch as published found, and this round fixed:

- `artisan` had been deleted by mistake in the cleanup commit, which broke every `./artisan` command in the docs; restored (mode 755).
- Three scripts were committed without the executable bit; fixed (`100755`).
- `smoke-postman.sh` passed the demo password as `-e NAME=value` on the `docker` command line; it now exports the variable and passes `-e NAME` only.
- Redaction now also covers `pwd`, `pass`, `passphrase`, `auth_code`, `cvv`/`cvc`, card and account numbers, `pan`, and `nik` (exact-match for short names), and strips `user:password@` from logged URLs; unit tests cover false positives (`passenger`, `nickname`, `company`).
- Transaction outcomes: business rollbacks are `warn`, while failed `BEGIN`/`COMMIT`, database deadlines, and panics are `error` (unit tested).
- README claims tightened (redaction scope, what "immediate" revocation means).
- Dockerfile base images pinned by digest.

## RF-005 Data dictionary
Run on branch `feature/RF-005-data-dictionary` in the disposable project `rf-test-rf005` (PostgreSQL 18), plus the `rf-dev` stack for the live checks.
- `gofmt` and `go vet ./...` clean. `go test -race -count=1 ./...` passes for every package, including the contract suites at 12 operations.
- `DictionaryTestSuite` repeated three times (`-race -count=3`) without failures or races. It covers authorization per role (anonymous 401, approver/auditor 403 on writes, loan application 403 on everything), every validation issue code, 404/409, versioning and history by `schema_version`, no-op updates, immutable identity, and the seeder.
- Concurrency: 10 creates of one code give exactly one variable and leave the schema version at 1 (the nine losers rolled back); 8 creates plus 8 updates at once produce schema versions 1..17 with no gap or duplicate; concurrent updates of different fields of one variable are both kept over ten rounds.
- Database: invalid rows (bad code, scale on an integer, bound with a fraction, min above max, range on a boolean, required derived variable, required and nullable, duplicate version or schema version, type differing from the variable) are rejected when inserted directly. `UPDATE` and `DELETE` on both tables are rejected by the append-only triggers.
- `./artisan migrate`, `migrate:reset`, `migrate` again succeed; `Down()` drops the dictionary tables and function.
- `redocly lint` reports the spec valid. `./scripts/generate-postman.sh` produced 12 requests, and `--check` reported the committed collection up to date.
- Live on `rf-dev` after `migrate` and `db:seed`: `/swagger` returns 200 and `/openapi.yaml` contains the dictionary paths; `./scripts/smoke-postman.sh` reported 12/12 requests as expected. The curl responses in `docs/API_EXAMPLES.md` were captured from this stack.
- Not covered: the smoke script uses the read-only auditor, so Postman has no end-to-end run of the dictionary write requests. The write paths are covered by the Go suites.

## RF-006 Policy package and version model
Run on branch `feature/RF-006-policy-package-version-model` (on top of the RF-005 branch) in the disposable project `rf-test-rf006` (PostgreSQL 18), plus the `rf-dev` stack for the live checks.
- `gofmt` and `go vet ./...` clean. `go test -race -count=1 ./...` passes for every package, including the contract suites at 19 operations.
- `PolicyTestSuite` repeated three times (`-race -count=3`) without failures or races: authorization per role (the admin gets 403 even on reads; approvers and auditors cannot write), create, clone and patch validation, 404 and 409, pagination, a snapshot whose checksum verifies, frozen versions refuse edits and a second submit, and the snapshot is unchanged after the dictionary is edited.
- Concurrency: 10 clones of one policy get version numbers 2..11 with no gap; 10 creates of one product and scope leave one package and one draft; 8 submits of one draft freeze it once; submit raced against an edit for five rounds always leaves a snapshot that matches its checksum.
- Database with the service bypassed: rewriting description, snapshot, checksum, dictionary version, or number of a submitted version, moving it back to `DRAFT`, skipping to `ACTIVE`, and `DELETE` are all rejected; the legal path `PENDING_APPROVAL` to `APPROVED` to `ACTIVE` to `ARCHIVED` is accepted and `ARCHIVED` is final. Invalid rows (unknown status, long description, snapshot on a draft, bad checksum, frozen without snapshot, duplicate or zero version number, bad scope, missing product) are rejected. `migrate:reset` followed by `migrate` succeeds.
- `redocly lint` reports the spec valid. `./scripts/generate-postman.sh` produced 19 requests, and `--check` reported the committed collection up to date.
- Live on `rf-dev` after `migrate` and `db:seed`: `./scripts/smoke-postman.sh` reported 19/19 requests as expected. The curl responses in `docs/API_EXAMPLES.md` were captured from this stack; they include a clone, an edit, and a submit of version 2 of the demo policy, which leaves a frozen version 2 in the `rf-dev` data.
- Coverage was measured with `./scripts/coverage.sh` and is recorded in [COVERAGE.md](COVERAGE.md): 48.7% of statements with unit tests alone, 89.1% with the integration suites.
- Not covered: the Postman smoke run only exercises reads and 403 writes (it uses the auditor), so the policy write requests have no end-to-end Postman run. They are covered by the Go suites. The content gates of `SYSTEM_DESIGN.md` 9.3 and every transition out of `PENDING_APPROVAL` do not exist yet (RF-010 and M4).

## RF-007 RAC management and validation
Run on branch `feature/RF-007-rac-management` (on top of the RF-006 branch) in the disposable project `rf-test-rf007` (PostgreSQL 18), plus the `rf-dev` stack for the live checks. This ticket adds the dependency `github.com/expr-lang/expr` v1.17.8.
- `gofmt` and `go vet ./...` clean. `go test -race -count=1 ./...` passes for every package, including the contract suites at 21 operations.
- `PolicyTestSuite`, now including the RAC tests, repeated three times (`-race -count=3`) without failures or races. It covers authorization per role on `GET` and `PUT rac-rules`, the order taken from the array position, reorder, clear, and a no-op `PUT`, a table of 19 invalid bodies checked against their exact `rules[i].field:issue` pairs, checking against the dictionary version the draft is pinned to, frozen versions refusing changes while still listing their rules, rules in the snapshot with a verifying checksum, the submit gate (`POLICY_VALIDATION_FAILED`, draft stays a draft), and clone copying rules independently.
- `ruleengine` unit tests: valid forms accepted; 19 constructs outside the allowed subset refused (strings, function calls, builtins, member access, slices, ternary, `??`, `**`, ranges, `matches`, `contains`, maps, closures, declarations, pipes, `$env`); syntax, unknown-variable, and type errors reported with the right code.
- Concurrency: 8 concurrent replaces of one draft's rules always leave one whole list, never a mixture; submit raced against a replace for six rounds always leaves the frozen snapshot and the stored rules identical.
- Database with the service bypassed: insert, update, and delete of rules of a submitted version are rejected by the trigger; a draft accepts them; constraints reject a duplicate order or rule code, order 0, bad code formats, an unknown action, a blank, multi-line, or over-long expression, and a rule for a version that does not exist. `migrate:reset` followed by `migrate` succeeds.
- `redocly lint` reports the spec valid. `./scripts/generate-postman.sh` produced 21 requests, and `--check` reported the committed collection up to date.
- Live on `rf-dev` after `migrate` and `db:seed`: `./scripts/smoke-postman.sh` reported 21/21 requests as expected. The curl responses in `docs/API_EXAMPLES.md` were captured from this stack. They include a clone of the demo policy, a `PUT` of three rules, a rejected `PUT` with five problems, a submit, and a stale clone refused at submit, which leaves two extra versions (one frozen with rules, one draft) in the `rf-dev` data. The demo seeder did not add rules there, because the latest version of that policy was already version 2 or later.
- Coverage was measured with `./scripts/coverage.sh` and is recorded in [COVERAGE.md](COVERAGE.md): 51.0% of statements with unit tests alone, 89.3% with the integration suites. `ruleengine` is at 95.1%.
- Not covered: rules are checked, never run (evaluation is RF-012), so the meaning of `nil` against a `required` variable and the exact decimal arithmetic are not tested. The Postman smoke run uses the auditor, so it exercises `GET rac-rules` and the 403 on `PUT` only; the write path is covered by the Go suites.

## RF-008 Scorecard management
Run on branch `feature/RF-008-scorecard-management` (on top of the RF-007 branch) in the disposable project `rf-test-rf008` (PostgreSQL 18), plus the `rf-dev` stack for the live checks.
- `gofmt` and `go vet ./...` clean. `go test -race -count=1 ./...` passes for every package, including the contract suites at 24 operations.
- `PolicyTestSuite`, now including the scorecard tests, repeated three times (`-race -count=3`) without failures or races. The scorecard tests cover authorization per role on `GET`, `PUT`, and `DELETE`, the round trip (`GET` equals the `PUT` response), a no-op `PUT` for equal values written differently, a table of 21 invalid bodies checked against their exact `field:issue` pairs, the pinned dictionary deciding which variables exist, missing points for an optional variable, frozen versions refusing changes, the scorecard in a snapshot whose checksum verifies, a null section without a scorecard, clone copying independently, and the submit gate reporting RAC and scorecard problems together.
- Domain: the scorecard of `SYSTEM_DESIGN.md` 20.2 validates, and the example applicant of 20.4 (age 29, DSR 2.5/12, tenure 36) selects the 85, 150, and 100 point bins and scores exactly 685.00. A property test checks that every value in and around each variable's range selects exactly one bin, including boundaries (0.30 lands in `[0.30, 0.50)`). Exact sums: 0.10 + 0.20 = 0.30.
- Concurrency: 8 concurrent scorecard replaces always leave rows from a single writer; submit raced against a replace for five rounds always leaves the frozen snapshot and the tables in agreement.
- Database with the service bypassed: update and delete of the base score, bins, and characteristics of a submitted version, and inserting a bin into it, are rejected by the triggers. Constraints reject a duplicate bin order or characteristic code or order, order 0, a bin whose code does not match its characteristic, an empty or inverted interval, points beyond `NUMERIC(12,2)`, a second scorecard for a version, and a scorecard for a version that does not exist. `NUMERIC(12,2)` rounds a value with three decimals instead of rejecting it, so that rule is enforced by the domain only (`exceeds_scale`), which the API tests cover. `migrate:reset` followed by `migrate` succeeds.
- `redocly lint` reports the spec valid. `./scripts/generate-postman.sh` produced 24 requests, and `--check` reported the committed collection up to date.
- Live on `rf-dev` after `migrate` and `db:seed`: `./scripts/smoke-postman.sh` reported 24/24 requests as expected. The curl responses in `docs/API_EXAMPLES.md` were captured from this stack; they include a clone of the demo policy, a `PUT` of the design scorecard, a rejected `PUT` with eight problems, and a submit, which leaves one more frozen version in the `rf-dev` data.
- Coverage was measured with `./scripts/coverage.sh` and is recorded in [COVERAGE.md](COVERAGE.md): 53.2% of statements with unit tests alone, 89.9% with the integration suites. `policy/domain` is at 97.0% from unit tests.
- Found and fixed: `.gitignore` had a `coverage.*` pattern, so `docs/COVERAGE.md` and `scripts/coverage.sh`, added in RF-006, were never committed on the RF-006 and RF-007 branches. Both are committed here, with negation rules in `.gitignore`.
- Not covered: nothing is scored at decision time yet (RF-013), so `missing_points` and bin selection are exercised only by unit tests of `SelectBin` and `TotalScore`. The Postman smoke run uses the auditor, so it exercises `GET scorecard` and the 403 on `PUT` and `DELETE` only.

## RF-009 Decision matrix management
Run on branch `feature/RF-009-decision-matrix` (on top of the RF-008 branch) in the disposable project `rf-test-rf009` (PostgreSQL 18), plus the `rf-dev` stack for the live checks.
- `gofmt` and `go vet ./...` clean. `go test -race -count=1 ./...` passes for every package, including the contract suites at 27 operations.
- `PolicyTestSuite`, now including the decision matrix tests, repeated three times (`-race -count=3`) without failures or races. The matrix tests cover authorization per role on `GET`, `PUT`, and `DELETE`, the round trip, a no-op `PUT`, `score_range` and `covers_score_range` (which turns false when the scorecard grows past the matrix), coverage enforced on `PUT`, a table of 14 invalid bodies checked against their exact `field:issue` pairs, frozen versions refusing changes, a complete policy (RAC, scorecard, matrix) freezing with a verifying checksum, submit refusing a matrix that no longer covers the scorecard, clone copying independently, and the seeded demo policy passing submit.
- Domain: the matrix of `SYSTEM_DESIGN.md` 20.3 validates; lookup follows its boundaries (499.99 is D, 500 is B, 650 and 900.99 are A, 901 and -0.01 have no row), and the example applicant's 685 is grade A, APPROVE. A score outside the rows or in two rows is an error, never a default decision.
- Concurrency: 8 concurrent matrix replaces leave rows from a single writer; submit raced against a replace for five rounds always leaves the frozen rows and the table in agreement.
- Database with the service bypassed: update, delete, and insert of rows of a submitted version are rejected by the trigger. Constraints reject a duplicate or zero row order, an empty or inverted interval, a bad grade, any decision other than the three (including an empty one), and a row for a version that does not exist. `migrate:reset` followed by `migrate` succeeds.
- `redocly lint` reports the spec valid. `./scripts/generate-postman.sh` produced 27 requests, and `--check` reported the committed collection up to date.
- Live on `rf-dev` after `migrate` and `db:seed`: `./scripts/smoke-postman.sh` reported 27/27 requests as expected. The curl responses in `docs/API_EXAMPLES.md` were captured from this stack; they include a clone of the demo policy with a scorecard and a matrix, two rejected `PUT`s, a scorecard raised past the matrix and refused at submit, and a submit after fixing the matrix, which leaves one more frozen version in the `rf-dev` data.
- Coverage was measured with `./scripts/coverage.sh` and is recorded in [COVERAGE.md](COVERAGE.md): 55.0% of statements with unit tests alone, 90.1% with the integration suites. `policy/domain` is at 97.7% from unit tests.
- Found during this ticket: the first full run failed three `LoggingTestSuite` tests with "invalid JSON line in query.log". The 14 broken lines all date from 05:02 to 05:03, during RF-008, when the coverage script and the `rf-dev` stack were running at the same time and both appending to the shared `storage/logs/query.log` through the Windows bind mount. The file was moved aside to `storage/logs/query.log.torn-2026-11-18` (not deleted), and the suite passed on the rerun. No code change; `AGENT_RUNBOOK.md` now says not to run two stacks at once.
- Not covered: nothing is looked up at decision time yet (RF-013), and a version may still be submitted without a scorecard or a matrix; completeness is RF-010. The Postman smoke run uses the auditor, so it exercises `GET decision-matrix` and the 403 on `PUT` and `DELETE` only.

## RF-010 Full policy validation
Run on branch `feature/RF-010-full-policy-validation` (on top of the RF-009 branch) in the disposable project `rf-test-rf010` (PostgreSQL 18), plus `rf-dev` and a fresh disposable stack for the live checks.
- `gofmt` and `go vet ./...` clean. `go test -race -count=1 ./...` passes for every package, including the contract suites at 30 operations.
- `PolicyTestSuite`, now including the test case and validation tests, repeated three times (`-race -count=3`) without failures or races. The new tests cover authorization per role on `GET`/`PUT test-cases` and `POST validate`, the round trip, a table of invalid bodies with exact `field:issue` pairs (including inputs checked by the real data dictionary), frozen versions, database constraints and the freeze trigger with the service bypassed, clone, an incomplete draft, validate and submit agreeing on both a complete and a broken policy, and `TestM2EndToEnd`, which builds a policy through every M2 editing endpoint, validates, submits, clones, and submits the revision.
- Every earlier submit test now goes through a complete version (`submit` helper); the scorecard and matrix tests that submitted a version without those sections now assert that submit refuses it.
- `migrate:reset` followed by `migrate` succeeds with the new `policy.test_cases` migration.
- `redocly lint` reports the spec valid with no warnings. `./scripts/generate-postman.sh` produced 30 requests, and `--check` reported the committed collection up to date.
- Live on `rf-dev` after `migrate` and `db:seed`: `./scripts/smoke-postman.sh` reported 30/30 requests as expected. The `rf-dev` data is older than the seeder's current behavior (its `KTA_DEMO` version 1 is an empty draft and later versions exist), so the seeder correctly left it alone.
- On a fresh disposable stack (`rf-test-examples`, removed afterwards): `migrate`, `db:seed`, `/swagger` 200, the seeded `KTA_DEMO` draft has six test cases and `POST validate` reports `valid: true` with the pending `golden_test_execution` check. The curl responses in `docs/API_EXAMPLES.md` were captured there: a rejected `PUT test-cases` with six issues, an accepted one, a validate after removing the matrix, the matching submit refusal, and a 403 for the auditor on validate.
- Coverage was measured with `./scripts/coverage.sh` and is recorded in [COVERAGE.md](COVERAGE.md): 55.7% of statements with unit tests alone, 90.1% with the integration suites. `policy/domain` is at 97.6% from unit tests.
- Not covered: the golden test cases are not executed against the policy; that needs the evaluator (RF-011 to RF-013) and is reported as a pending check, never as a pass. The Postman smoke run uses the auditor, so it exercises `GET test-cases` and the 403 on `PUT test-cases` and `POST validate` only.
## M2 integration (RF-005 to RF-010)
Run on branch `feature/M2-policy-configuration`, created from the tip of the RF-010 branch. Every ticket branch is an ancestor of it (checked with `git merge-base --is-ancestor`), so it contains RF-005 to RF-010 and the coverage fixes below, with no conflicts.
- Coverage files on the old branches: the RF-006 and RF-007 commits linked to `docs/COVERAGE.md`, which `.gitignore` had kept out. Each branch got a follow-up commit with the `.gitignore` exceptions, `scripts/coverage.sh` (executable), and a `docs/COVERAGE.md` re-measured on that branch's code in a git worktree. The re-measurement reproduced the recorded numbers exactly (RF-006 48.7% / 89.1%, RF-007 51.0% / 89.3%). The fixes were merged forward (RF-006 into RF-007, then into RF-008, RF-009, and RF-010); each later branch kept its own `COVERAGE.md`, and the merges left their trees unchanged.
- Fresh disposable project `rf-test-m2`: `gofmt` reports no files, `go vet ./...` clean, `go test -race -count=1 ./...` passes for every package (feature suites 244 s), and `migrate:reset` followed by `migrate` succeeds. Coverage on this branch: 55.7% unit, 90.1% unit + integration, the same as RF-010.
- `redocly lint` reports the spec valid; `./scripts/generate-postman.sh --check` reports the committed collection (30 requests) up to date.
- Live on `rf-dev`: `migrate`, `db:seed`, `./scripts/smoke-postman.sh` 30/30 as expected, `/swagger` 200.
- Docs were checked against the code: operation counts (30), the stale "planned in RF-010" statements, removed identifiers (`contentIssues`), the seeder description (the demo draft is now complete), and the snapshot format. Known limits and open decisions of M2 are collected in [M2_NOTES.md](M2_NOTES.md).
## M3: RF-011 to RF-013 (feature builder, RAC evaluator, scorecard and matrix evaluator)
Run on branch `feature/RF-013-scorecard-matrix-evaluator` (RF-011 and RF-012 below it), unit tests also on the host, integration tests in the disposable project `rf-test-rf013` (PostgreSQL 18), plus `rf-dev` for the Postman run.
- `go vet ./...` clean. `go test -race -count=1 ./...` passes for every package, including `tests/feature` (the whole HTTP and database suite, with the contract suites at 30 operations). RF-011 and RF-012 added no endpoint; their unit tests (feature builder, RAC evaluator with exact decimals and 50 concurrent goroutines under `-race`) passed on the host and again in the container run above.
- `redocly lint` reports the OpenAPI 0.11.0 spec valid. `./scripts/generate-postman.sh` regenerated the collection (30 requests; only the `validate` description and example changed) and `--check` reports it up to date.
- Live on `rf-dev` after `migrate` and `db:seed`: `./scripts/smoke-postman.sh` reported 30/30 requests as expected (reads 200, writes 403 for the auditor, including `POST validate`).
- The real `POST validate` response of the seeded demo draft was captured from a disposable stack: `valid: true`, `pending_checks: []`, `golden_tests` 6 executed, 6 passed. The happy-path case gave `APPROVE`, grade `A`, `685.00`; the age and blacklist cases `REJECT` with no grade and no score; the SLIK case `REFER` with `685.00`; the two invalid-input cases `INPUT_VALIDATION_ERROR`. On `rf-dev` the stale versions show the skip path (`pending_checks` with the reason "the policy has other validation issues").
- Two existing feature tests needed a change because submit now executes the cases: `TestSubmitRefusesAMatrixThatNoLongerCoversTheScorecard` (the filler case written before the matrix was fixed is now refreshed by `complete()`) and `TestSubmitRacingWithAReplace...` (the replacing rule keeps the reason code and action of the old one). Both were failures of the test fixtures, not of the product, and both pass.
- Not covered: the Decision API does not exist yet (RF-014), so nothing evaluates an application over HTTP; the evaluator is exercised through `validate`, submit, and unit tests. Not run for this ticket: repeated `-count=3` runs and `migrate:reset` (no migration changed).

## M3: RF-014 (Decision API)
Run on branch `feature/RF-014-decision-api` (RF-011 to RF-013 below it), in the disposable project `rf-test-rf014` (PostgreSQL 18), plus `rf-dev` for the Postman run.
- `go vet ./...` clean; `go test -race -count=1 ./...` passes for every package, including `tests/feature` with the contract suites at 31 operations and the new decision tests (authorization per role, the full example trace, the other worked runs, input errors, malformed envelopes, 409 and 404 cases, repeatability, binding constraints). The new `migrate` step (`active_policy_bindings`) ran on a fresh database.
- Unit tests of the resolver and the whole evaluation path run in `database/seeders` against the real demo policy frozen into a snapshot (`demo_decision_test.go`), including 30 concurrent goroutines under `-race`.
- `redocly lint` reports OpenAPI 0.12.0 valid. `./scripts/generate-postman.sh` produced 31 requests and `--check` reports the committed collection up to date.
- Live on `rf-dev` after `migrate` and `db:seed`: `./scripts/smoke-postman.sh` reported 31/31 requests as expected (the evaluate request answers 403 for the read-only auditor). A real `evaluate` call as `demo_loan_application` on `rf-dev` answered `409 POLICY_NOT_ACTIVE`, as expected there (its version 1 is an empty draft, so the activation seeder skipped it with a warning).
- Real responses of `evaluate` (`APPROVE` 685.00, `REFER`, hard `REJECT`, and the 422 envelope) were captured from a disposable stack and are in `docs/API_EXAMPLES.md`.
- Not covered: persistence and idempotency (RF-015); the policy cache and any latency or throughput figure (RF-016, RF-024: nothing was measured); per-product authorization of API consumers; repeated `-count=3` runs and `migrate:reset` of the new migration were not run.

## M3: RF-015 (decision persistence and idempotency)
Run on branch `feature/RF-015-decision-persistence` (RF-011 to RF-014 below it), in the disposable project `rf-test-rf015` (PostgreSQL 18), plus `rf-dev` for the Postman run.
- `go vet ./...` clean; `go test -race -count=1 ./...` passes for every package, including `tests/feature` at 32 operations. The new migration (`decision` tables and triggers) ran on a fresh database.
- The concurrency tests (12 goroutines: one key and one request, one key with two payloads, distinct keys, and an abandoned first request) were repeated 8 times with `-race` without a failure.
- `redocly lint` reports OpenAPI 0.13.0 valid. `./scripts/generate-postman.sh` produced 32 requests and `--check` reports the committed collection up to date (the `Idempotency-Key` header and the new `GET` request are in it).
- Live on `rf-dev` after `migrate` and `db:seed`: `./scripts/smoke-postman.sh` reported 32/32 requests as expected (evaluate answers 403 for the auditor; `GET /decisions/{id}` with a placeholder id answers 404). `rf-dev` still has no active policy (older data), so a live `evaluate` there answers `409`; the stored-decision paths were checked on the disposable stack, where the real responses in `docs/API_EXAMPLES.md` come from.
- Not covered: behaviour of a waiting duplicate when the 3 second request limit cancels the context (the limit is the only bound); another consumer's `404` over HTTP (one consumer user exists; the rule is unit tested); retention and volume; any latency figure (nothing measured). `migrate:reset` of the new migration was not run.

## M3: RF-016 (compiled policy cache) and the M3 close-out
Run on branch `feature/RF-016-policy-cache` (RF-011 to RF-015 below it) in the disposable projects `rf-test-rf016*` (PostgreSQL 18), a live stack `rf-live016` for the evidence below, and `rf-dev` for the Postman run. All projects were removed afterwards, except `rf-dev`, which was stopped without `-v`.
- `go vet ./...` clean. `go test -race -count=1 -v ./...` on a fresh database: **661 tests passed, 0 failed, 0 skipped** across all 17 packages with tests, including `tests/feature` (every RF-005 to RF-015 suite, the RF-015 idempotency and concurrency tests, and the OpenAPI and Postman parity tests at 32 operations). Backward compatibility with RF-015 is covered by those suites, unchanged apart from the new `ActiveReference` fixtures.
- Repeated runs: the cache unit tests 20 times and the cache and concurrency feature tests 6 times with `-race`, without a failure or a race.
- `redocly lint` reports OpenAPI 0.13.1 valid. `./scripts/generate-postman.sh --check` reports the committed collection (32 requests) up to date; only descriptions changed. `./scripts/smoke-postman.sh` on `rf-dev`: 32/32 as expected.
- **Happy flow on a live stack** (fresh `migrate` and `db:seed`): the example applicant gave `APPROVE`, `685.00`, grade A, with a `decision_id`; the same key and request returned the same decision with `Idempotent-Replayed: true`; a new key gave a new decision; `slik_max_kol` 3 gave `REFER`; `age_years` 19 gave `REJECT`; `GET /decisions/{id}` returned the stored decision to the consumer and to the auditor.
- **Unhappy flow on the same stack:** no token 401; analyst 403; no `Idempotency-Key` 422; the same key with another request 409 `IDEMPOTENCY_CONFLICT`; `monthly_income` 0.00 422 `below_min_value`; money as a JSON number 422 `invalid_type`; unknown applicant key 422 `unknown_variable`; unknown product 404; a body that is not an object 422; unknown decision id 404 `DECISION_NOT_FOUND`; the analyst reading a decision 403.
- **Cache evidence from the query log** (`storage/logs/query.log`, per request id): the first decision ran 9 statements, including the one that reads `policy_versions` with its snapshot; the next decision ran 8 and did not. The three rule traces were written by a single `INSERT` statement.
- Informal benchmark (`BenchmarkResolveAndEvaluate`, one laptop CPU, no database latency): about 133 µs per decision with a warm cache against about 571 µs when compiled each time. It is not a baseline.
- Not covered: a duplicate request waiting at the 3 second limit; any measurement with real database latency or load (RF-024); `migrate:reset` of the decision migration; the cache after a process restart is empty by construction and was not tested separately.

## M3 milestone validation and review (`feature/M3-decision-engine`)

`feature/M3-decision-engine` collects RF-011 to RF-016 (one `--no-ff` merge per ticket, from `main` at a3bd3fc; before the review fixes its tree was identical to `feature/RF-016-policy-cache`). It was validated as one unit in the isolated project `rf-test-m3`, then reviewed again for code, architecture, and security (`docs/M3_NOTES.md`, "Milestone 3 validation and review"; `SYSTEM_DESIGN.md` 17.3).

- **Baseline before any change:** `./artisan migrate` ran every migration on an empty database; `go vet ./...` clean; `go test -race -count=1 ./...` passed for every package (`tests/feature` 442 s).
- **After the review fixes:** `go vet ./...` clean. `go test -race -count=1 -v ./...` on a fresh database: **666 tests passed, 0 failed, 0 skipped**, 18 packages `ok` (the 661 of RF-016 plus five new tests), `tests/feature` 536 s. The new tests are `TestBodiesOfTheDecisionRoutesAreWithheld`, `TestADecimalWithAnAbsurdlyLongFractionIsAnInvalidType`, `TestAnotherConsumerCannotReadAnyDecisionOfThisOne`, `TestIdempotencyKeysBelongToTheCaller`, and `TestTheActivityLogNeverContainsTheApplicantOrTheDecision`. `gofmt` on the LF content of the edited files reports nothing; `gofmt -l` on the Windows working tree lists almost every file because of the CRLF checkout (backlog TST-02).
- **Contract:** OpenAPI 0.13.2 (descriptions only: decimal length, decision bodies not logged), 32 operations. `redocly lint` (redocly/cli 2.79.0): valid. `./scripts/generate-postman.sh` regenerated the collection (32 requests, one description changed) and `--check` reports it up to date. `./scripts/smoke-postman.sh rf-test-m3`: **32/32 requests as expected** (evaluate 403 and `GET /decisions/{id}` 404 for the read-only auditor, as designed).
- **Happy flow on a live stack** (fresh database, `migrate`, `db:seed`, API at `127.0.0.1:3000`, consumer `demo_loan_application`): the example applicant gave `200` `APPROVE`; the same key and body returned the same `decision_id` with `Idempotent-Replayed: true`; `age_years` 19 gave `REJECT`; `slik_max_kol` 3 gave `REFER`; `GET /decisions/{id}` returned the stored decision to the consumer (200) and to the auditor (200).
- **Unhappy flow on the same stack:** no token 401; analyst and auditor evaluating 403; analyst reading a decision 403; no token reading a decision 401; no `Idempotency-Key` 422; key with a space 422 `invalid_format`; same key with another body 409 `IDEMPOTENCY_CONFLICT`; `monthly_income` `0.00` 422 `below_min_value`; money as a JSON number 422 `invalid_type`; `foo` and `dsr_ratio` in `applicant` 422 `unknown_variable` and `derived_not_allowed`; unknown product 404 `PRODUCT_NOT_FOUND`; extra top-level key 422; `applicant` as an array 422 `must_be_object`; malformed JSON 422; non-UUID decision id 404; 70 000 byte body 413; a 5 000 digit fraction 422 `invalid_type`. None of the errors carries a decision.
- **Log check (the security fix):** after the happy and unhappy runs on the fresh stack, `storage/logs/activity.log` held 24 entries for `/api/v1/decisions...`, each with `"requestBody":{"_omitted":"sensitive_route"}` and the same for `responseBody`, and no occurrence of `12000000`. In the first live run, before the fix, the log held the full applicant and decision bodies.
- Not covered: the concurrent-duplicate timeout boundary, a load or latency baseline (RF-024), and the dependency scan (below). Direct SQL inspection of the live database was not repeated (the `psql` call hung); persistence is shown by the replay and `GET` answers and by the integration tests that count rows (`TestADecisionIsStoredWithItsTraceAndTheVersionThatMadeIt`).

## M4: RF-017 (policy simulator)

Run on branch `feature/RF-017-policy-simulator` (from `main` at 61e8b3d, which contains M3) on 23 November 2026, in the disposable project `rf-test-rf017` (PostgreSQL 18) and a live stack `rf-live017` (fresh `migrate` and `db:seed`). Both projects were removed with `down -v` afterwards.

- `go vet ./...` clean; the changed and new Go files are `gofmt` clean. `go test -race -count=1 -v ./...` on a fresh database: **700 tests passed, 0 failed, 0 skipped**, 19 packages `ok` (the new one is `app/modules/simulation/application`).
- `redocly lint` reports OpenAPI 0.14.0 valid. `./scripts/generate-postman.sh --check` reports the committed collection (33 requests) up to date. `./scripts/smoke-postman.sh rf-live017`: 33/33 as expected (simulate answers 403 for the read-only auditor). `/swagger` answers 200 and `/openapi.yaml` contains `simulatePolicyVersion`. `ContractParityTestSuite` passes with 33 operations.
- **Happy flow on the live stack:** simulating the active version with the example applicant gave `APPROVE`, `685.00`, grade A, `status: SIMULATED`, `stored: false`, and the version's checksum. A clone with `age_years >= 30` gave `REJECT` with `AGE_BELOW_MINIMUM`, `checksum: null`, `rac_not_evaluated: [RAC_BLACKLIST, RAC_SLIK]`. `decision.runs` and `decision.requests` stayed at 0 rows.
- **Unhappy flow on the same stack:** auditor 403; unknown version 404 `POLICY_VERSION_NOT_FOUND`; a wrongly typed applicant 422 `INPUT_VALIDATION_ERROR` with every issue; a draft after `DELETE .../scorecard` 422 `POLICY_NOT_EVALUABLE` (also when the applicant was invalid too, because the version is compiled first). `activity.log` showed `module: simulation` and the withheld body for the simulate route.
- Found and fixed during the live run: a request to `/api/v1/policy-versions//simulate` (empty id, no route) logged the applicant body, because the first rule only matched a non-empty id. `BodyWithheld` now withholds every path of that shape (`withheld_test.go`).
- Found while running the full suite: `LoggingTestSuite` failed because the shared `storage/logs/activity.log` (90 MB, written by earlier projects) contained a torn line, as described in `AGENT_RUNBOOK.md`. The old `activity.log`, `error.log`, and `query.log` were moved to `*.log.pre-rf017` (not deleted) and the suite passed.
- Not covered: simulating an `ARCHIVED` version on a live stack (no publish exists yet; the unit test reads a frozen `ACTIVE` version), any latency figure for compiling per simulation (RF-024).

## M4: RF-018 (approval workflow configuration)

Run on branch `feature/RF-018-approval-workflow-config` (on top of RF-017) on 23 November 2026, in the disposable project `rf-test-rf018` (PostgreSQL 18) and a live stack `rf-live018` (fresh `migrate` and `db:seed`). Both were removed with `down -v` afterwards.

- `go vet ./...` clean. `go test -race -count=1 -v ./...` on a fresh database: **733 tests passed, 0 failed, 0 skipped**, 22 packages `ok` (new: `app/modules/approval/{domain,application,infrastructure}`). `ApprovalWorkflowTestSuite` covers RBAC for all six demo users, validation, conflict, versioning, the seeder, the append-only triggers, and two concurrency cases (8 concurrent versions get numbers 1 to 9 without gaps; 6 concurrent creates give one workflow and five `409`).
- `redocly lint` reports OpenAPI 0.15.0 valid. `./scripts/generate-postman.sh --check` reports 38 requests up to date. `./scripts/smoke-postman.sh rf-live018`: 38/38 (auditor: workflow reads 200, writes 403). `/openapi.yaml` served by the stack lists the five new operations. `ContractBehaviourTestSuite` confirms `x-required-permission` plus `x-alternative-permissions` against the running code for every role.
- **Live stack:** the seeded `KTA_DEMO` workflow had version 1 with `Risk Lead Review`/`RISK_LEAD` and `Head of Risk Review`/`HEAD_OF_RISK`, one approver each, `total_approvals` 2. The admin added version 2 (head of risk quorum 2) with `201`, `total_approvals` 3; the same steps again gave `200` and no version; `version_count` was 2.
- **Unhappy flow on the same stack:** a step requiring `RISK_ANALYST` with `min_approvers` 9 gave `422` with `not_an_approver_role` and `out_of_range`; the analyst writing gave `403`; a second workflow for `KTA_DEMO`/`DEFAULT` gave `409 APPROVAL_WORKFLOW_CONFLICT`.
- Not covered: `migrate:rollback` of the new migration; a workflow for a product other than `KTA_DEMO` on the live stack (covered by the `PAYROLL` scope in tests).

## M4: RF-019 (approval state machine)

Run on branch `feature/RF-019-approval-state-machine` (on top of RF-018) on 23 November 2026, in the disposable project `rf-test-rf019` (PostgreSQL 18) and a live stack `rf-live019` (fresh `migrate` and `db:seed`). Both were removed with `down -v` afterwards.

- `go vet ./...` clean; changed and new Go files `gofmt` clean. `go test -race -count=1 -v ./...` on a fresh database: **765 tests passed, 0 failed, 0 skipped**, 22 packages `ok`. The approval and submit feature tests were also run three times in a row with `-race` (`-count=3`) without a failure.
- Concurrency evidence: four approvers acting at once on a quorum-2 step gave exactly two actions, an `APPROVED` request, an `APPROVED` version, and two `APPROVAL_REQUEST_CLOSED`; six identical actions of one approver at once gave one action; six concurrent submits of one draft opened one request.
- `redocly lint` reports OpenAPI 0.16.0 valid. `./scripts/generate-postman.sh --check` reports 41 requests up to date, three times in a row (a `status` query enum without an example first made the generator pick a random value; an `example` fixed it). `./scripts/smoke-postman.sh rf-live019`: 41/41. `/openapi.yaml` served by the stack contains the three new operations.
- **Live stack, happy flow:** `/auth/me` of `demo_approver_1` showed `approval_scopes: ["RISK_LEAD"]`. A clone of the demo policy submitted by the analyst opened a request at step 1 pinned to workflow version 1 and the version checksum. The risk lead approved step 1 (`current_step` 2), the head of risk approved step 2: request `APPROVED` with `closed_at`, both actions listed, version `APPROVED`.
- **Live stack, unhappy flow:** head of risk on step 1 `403 APPROVER_NOT_ELIGIBLE`; analyst `403 FORBIDDEN`; `REJECT` without comment `422`; the risk lead a second time `409 APPROVAL_ALREADY_GIVEN`; an action after closing `409 APPROVAL_REQUEST_CLOSED`.
- During the run the first `rf-live019` API container could not download Go modules (`proxy.golang.org` connection refused, a transient network failure); restarting the container after the network recovered fixed it. No code change.
- Not covered: `migrate:rollback` of the two new migrations; approval with real latency or load; an approved version being published (RF-020).

## M4: RF-020 (atomic publishing)

Run on branch `feature/RF-020-atomic-publishing` (on top of RF-019) on 23 November 2026, in the disposable project `rf-test-rf020` (PostgreSQL 18) and a live stack `rf-live020` (fresh `migrate` and `db:seed`). Both were removed with `down -v` afterwards.

- `go vet ./...` clean; changed and new Go files `gofmt` clean. `go test -race -count=1 -v ./...` on a fresh database: **780 tests passed, 0 failed, 0 skipped**, 23 packages `ok` (new: `app/modules/audit/application`). The concurrency tests (`TestConcurrentFinalApprovalsLeaveExactlyOneActiveVersion`, `TestDecisionsDuringAPublishUseOneWholeVersion`, `TestAnOlderApprovedVersionCannotReplaceANewerActiveOne`) were run three more times with `-race` without a failure.
- `redocly lint` reports OpenAPI 0.17.0 valid. `./scripts/generate-postman.sh --check`: 41 requests up to date (no new operation). `./scripts/smoke-postman.sh rf-live020`: 41/41.
- **Live stack:** the seeded version 1 decided the example applicant `APPROVE`. A clone with `age_years >= 30` (with its own golden case) was submitted and approved by both tiers: the final action returned the request `APPROVED`; version 1 became `ARCHIVED` and version 2 `ACTIVE`; the next decision for the same applicant named version 2 and was `REJECT`. `audit.events` held one `POLICY_VERSION_PUBLISHED` event for version 2 with the request, package, checksum, workflow version, and archived version 1, and no applicant data.
- Not covered: `POLICY_NOT_PUBLISHABLE` through the API (unreachable with today's code; unit test only); `migrate:rollback` of the audit migration; publish latency (RF-024).

## M4: RF-021 (policy diff and approval review)

Run on branch `feature/RF-021-policy-diff-review` (on top of RF-020) in `rf-test-rf021`. `go vet` clean; `go test -race -count=1 -v ./...` on a fresh database: 790 passed and one feature test failed on its own expectation (the test rule body has other descriptions than the seeded rules, so three rules differ, not one); the expectation was corrected and the review, diff, and contract suites passed. OpenAPI 0.18.0 lint clean, 43 operations, `--check` stable twice. The full run on the milestone branch is below.

## M4 milestone validation and review (`feature/M4-governance`)

`feature/M4-governance` collects RF-017 to RF-021 (one `--no-ff` merge per ticket, from `main` at 61e8b3d; before the review fixes its tree was identical to `feature/RF-021-policy-diff-review`). Run on 23 November 2026 in `rf-test-m4` and the live stack `rf-live-m4` (PostgreSQL 18), both removed with `down -v` afterwards.

- **Semantic and security review** of `main..feature/M4-governance` by an independent reviewer: verdict NEEDS_CHANGES with four findings to fix now (simulate body logged on path variants, approve-versus-clone deadlock, workflow configuration not audited, one ACTIVE version not a database invariant). All four fixed and tested (`docs/M4_NOTES.md`); the rest is in `docs/BACKLOG.md`.
- **After the fixes:** `go vet ./...` clean; changed and new Go files `gofmt` clean. `go test -race -count=1 -v ./...` on a fresh database: **794 tests passed, 0 failed, 0 skipped**, 23 packages `ok`. Every M4 concurrency test (quorum, duplicate action, duplicate submit, two final approvals, decisions during a publish, clone during the final approval) was run three more times with `-race -count=3` without a failure.
- `redocly lint`: OpenAPI 0.18.0 valid. `./scripts/generate-postman.sh --check`: 43 requests up to date. `./scripts/smoke-postman.sh rf-live-m4`: **43/43**.
- **End-to-end on the live stack** (`scripts/e2e.sh`, fresh `migrate:reset`, `migrate`, `db:seed`): **40/40 checks**. Happy path: version 1 approves the example applicant; clone with minimum age 30; simulate (REJECT, `stored: false`); diff against the active version with the change summary and one impacted case; submit opens a request; review shows the golden tests; risk lead then head of risk approve; version 2 ACTIVE, version 1 ARCHIVED; the next decision uses version 2 and rejects; a replay keeps version 1; rollback by cloning version 1 and approving it; the applicant is approved again by the rollback version. Unhappy path: analyst cannot configure workflows or act; a maker cannot be a step role; invalid simulate data 422; auditor cannot simulate; second submit 409; head of risk on tier 1 403; reject without comment 422; second action of one approver 409; stale step 409; action on a closed request 409; loan application and admin refused on requests and review.
- **Log check on the live stack:** simulate bodies are `{"_omitted":"sensitive_route"}`; applicant-shaped values appear only in the bodies of test case, version, submit, diff, and review routes (analyst configuration; `BACKLOG.md` M4-SEC-03).
- Two script defects found while writing `scripts/e2e.sh` and fixed in the script, not in the product: a greedy `sed` picked the last `"id"` of a response, and a grep did not expect `>` encoded as `\u003e` (M4-TOOL-02).
- Not covered: `migrate:rollback` of the M4 migrations (M4-TOOL-03); latency of review and publish (RF-024); the upgrade of a database that has `PENDING_APPROVAL` versions from before RF-019 (M4-REL-01).

### Re-validation of `feature/M4-governance` at b2b9c4e (23 November 2026)

Run again on the committed branch, in `rf-test-m4val`, `rf-test-m4cov`, and the live stack `rf-live-m4val` (fresh volumes, `migrate`, `db:seed`), all removed with `down -v` afterwards.
- `go vet ./...` clean; `go test -race -count=1 -v ./...`: **794 passed, 0 failed**, every package `ok`.
- `redocly lint` valid (0.18.0); `generate-postman.sh --check` up to date (43); routes in `routes/api.go` are the 43 operations plus the 3 docs routes. Smoke **43/43**, `scripts/e2e.sh` **40/40**.
- `./scripts/coverage.sh rf-test-m4cov`: unit **57.5%**, unit plus integration **89.9%** ([COVERAGE.md](COVERAGE.md)).
- An independent read-only check of docs against code found no mismatch in the OpenAPI contract, the error codes, the M4 migrations, or the SYSTEM_DESIGN M4 sections. It found stale status text in other guides, which this change fixes:
  - `README.md`: status, API table without the 11 M4 routes, roadmap.
  - `ARCHITECTURE.md`: diagram and module rows still marked planned.
  - `DOMAIN_GUIDE.md`: maker-checker, evaluation, and reason code status.
  - `TESTING.md`: the M4 suites and concurrency tests were missing, and the smoke count was 30.
  - `API_EXAMPLES.md`: no diff and review example; they were listed as planned.
  - `GETTING_STARTED.md`, `SCRIPTS.md`, `docs/README.md`: counts and status text.
  - `SYSTEM_DESIGN.md` 7.2 and 7.3: the double-vote key and the request indexes now match the migration.
  - ADR 0020 now points to ADR 0021. ADR 0022 and `M4_NOTES.md` now give up to three compilations per review, as M4-SEC-04 does.
  - `COVERAGE.md`: re-measured, and a stray line of terminal output at the top of the file, present since RF-016, removed.

## M5: RF-022 (audit endpoints)

Run on branch `feature/RF-022-audit-endpoints` (from `main` at ebb85b4, M4 merged) on 24 November 2026 in the disposable projects `rf-test-rf022`, `rf-test-rf022cov`, and the live stack `rf-live-rf022` (PostgreSQL 18), all removed with `down -v` on that project only.

- `go vet ./...` clean; new and changed Go files `gofmt` clean. `go test -race -count=1 -timeout 25m -v ./...`: **822 tests passed, 0 failed, 0 skipped**, every package `ok` (794 at M4; 28 new: audit search, decision history, approval events, `RedactMap`, withheld route, and the HTTP suite in `tests/feature/audit_test.go`).
- The first full run after the new tests failed with `panic: test timed out after 10m0s`: `tests/feature` takes 603 s with `-race` on this machine, which is Go's default limit. Nothing had failed. The runbook and `docs/TESTING.md` now use `-timeout 25m`.
- Existing tests changed because approval now writes events: `TestTwoTiersApproveTheVersion` and `TestAFailedPublishRecordsNothingAndKeepsTheRequestOpen` (they assumed the publish event was the only one). The publish and approval feature suites passed unchanged.
- `redocly lint`: OpenAPI 0.19.0 valid. `./scripts/generate-postman.sh`: 45 requests; `--check` up to date. `ContractParityTestSuite` (routes, spec, and collection one to one; `expectedOperationCount` 45) and `ContractBehaviourTestSuite` (each role against `x-required-permission`) pass.
- `./scripts/smoke-postman.sh rf-live-rf022` on a fresh, seeded stack: **45/45** (the two audit searches answer 200 for the auditor).
- `./scripts/e2e.sh` on the same stack: **40/40**, so the new events did not change the submit, approval, publish, and rollback flow. The audit searches were then called against the data it left: the approval history of the published request returned `APPROVAL_REQUEST_OPENED`, two `APPROVAL_ACTION_RECORDED`, and `APPROVAL_REQUEST_CLOSED`, in that order, and the decision history of one application returned its three decisions with versions 3, 2, and 1 (`docs/API_EXAMPLES.md`). A token of `demo_analyst` got 403.
- `migrate` ran the new migration (`audit.events.seq`, `events_actor_idx`) on fresh databases (test and live stack); `migrate:rollback` rolled back every migration of the batch, including this one, and `migrate` ran them again.
- `./scripts/coverage.sh rf-test-rf022cov`: unit **56.7%**, unit plus integration **89.9%** ([COVERAGE.md](COVERAGE.md)).
- Not covered: search speed over a large `audit.events` or `decision.runs` (RF-024); `migrate:rollback` of this migration alone on a table with data; requests opened before RF-022 (they have no events by design).

## M5: RF-023 (observability and security)

Run on branch `feature/RF-023-observability-security` (on top of `feature/RF-022-audit-endpoints`) on 24 November 2026 in the disposable projects `rf-test-rf023`, `rf-test-rf023cov`, and the live stack `rf-live-rf023` (PostgreSQL 18), all removed with `down -v` on that project only.

- `go vet ./...` clean; new and changed Go files `gofmt` clean. `go test -race -count=1 -timeout 25m -v ./...`: **855 tests passed, 0 failed, 0 skipped**, every package `ok` (822 at RF-022; 33 new: metrics registry, rate limiter, configuration bounds, the `metrics:read` matrix, and the observability and rate limit suites). `tests/feature` took 707 s.
- Found by the first full run and fixed:
  - **Data race with the driver's timeout.** The security header middleware first ran inside the driver's timeout goroutine, and its header write raced with the copy of the response that the timeout makes (`TestPanicAfterDeadlineReachesErrorLog`, `-race`). It now runs before the timeout, next to the request ID middleware, which sets its header there for the same reason. The test passed after the move, with no race reported.
  - **`TestRequiredPermissionMatchesBehaviourForEveryRole`** expected every answer to be JSON; `GET /metrics` answers text. The helper now accepts a non-JSON successful answer and still reads the error code of every refusal.
  - Two of my own tests had wrong expectations (label order in a regular expression; a request hash that is not 64 hex characters), found and fixed before the full run.
- An earlier attempt to run the suite in the background with `nohup` never executed (the container died with the tool call), so it was run in the foreground; a `gofmt -l` with an empty file list in that command would also have waited on stdin forever. Neither affected a result.
- `redocly lint`: OpenAPI 0.20.0 valid, no warnings (the first lint warned that `RATE_LIMITED` was not in the error code enum; added with `APPROVAL_STATE_CONFLICT`). `./scripts/generate-postman.sh`: 46 requests; `--check` up to date. `ContractParityTestSuite` (46 operations) and `ContractBehaviourTestSuite` pass.
- `./scripts/smoke-postman.sh rf-live-rf023` on a fresh, seeded stack: **46/46** (`GET /metrics` answers 403 for the auditor, as the check expects).
- `./scripts/e2e.sh` on the same stack: **40/40**, so the limiters, the headers, and the claim lock timeout did not change the submit, approval, publish, and rollback flow. Then, by hand: `GET /metrics` as the admin returned the counters of that run (4 approvals, 2 publishes, decisions `APPROVE` 2, `REJECT` 1, `replayed` 1, cache loads 3); 13 wrong logins answered 401 and the next 429 with `Retry-After: 1`, which `riskforge_rate_limited_total{limiter="login"}` counted; the security headers were on the 200 and the 429 answers (`docs/API_EXAMPLES.md`).
- The 2 second claim timeout was proved in the test suite with a transaction that holds the key (waited between 1.9 and 2.9 s, then `503 SERVICE_BUSY`, nothing stored, and the retry after the rollback evaluated). It was not reproduced by hand: a decision takes about 30 ms.
- `./scripts/coverage.sh rf-test-rf023cov`: unit **57.3%**, unit plus integration **90.1%** ([COVERAGE.md](COVERAGE.md)).
- Not covered: behavior behind a reverse proxy (SEC-10); several instances (per-process counters and budgets); the load at which a limiter table fills (the 100,000 client bound is unit tested); throughput and latency with limiting on (RF-024); `migrate:rollback` (no migration in this ticket).
- Observation: `TestLoggingTestSuite` takes about 370 s in the same run, with single tests of 60 s, because it reads the `storage/logs` files, which the test and live runs of these tickets had grown to 505 MB (`query.log` 366 MB, `activity.log` 80 MB, the framework log 60 MB). That is REL-07 in practice. The files are git-ignored runtime output and were not deleted.

## M5: RF-024 (tests, e2e, and benchmark)

Run on branch `feature/RF-024-tests-benchmark` (on top of `feature/RF-023-observability-security`) on 24 November 2026 in the disposable projects `rf-test-rf024`, `rf-test-rf024cov`, `rf-live-e2e`, and `rf-test-bench` (PostgreSQL 18), each removed with `down -v` on that project only. `scripts/m4-e2e.sh` was renamed `scripts/e2e.sh` and extended; older sections of this file keep the name they had in their time only where the numbers (for example 40/40) are those of its governance part, now section M4.

- **`scripts/test.sh rf-test-rf024 --repeat 1`: ALL STEPS PASSED.** `gofmt` clean, `go vet` clean, `go test -race -count=1 -timeout 25m -v ./...`: **866 tests passed, 0 failed, 0 skipped**, 25 packages `ok` (855 at RF-023; 11 new: the ten golden cases and `TestBenchmarkApplicantsDecideAsNamed`), then the concurrency tests once more with `-race` (quorum, duplicate actions and submits, clones, claims, publish, scorecard and matrix replaces), without a failure.
- The ten golden cases passed on the first run, including exact scores 499.99, 500.00, 649.99, 650.00 and 900.00 on a draft built for the purpose.
- **Found by `test.sh`:** `app/modules/policy/domain/diff.go` (RF-021) was not gofmt clean (a struct with misaligned fields); no earlier check looked at it because `gofmt -l` is noisy on a CRLF checkout. Fixed, whitespace only.
- **Found by running it carelessly, not by the product:** the first full `test.sh` run failed nine log tests (`TestLoggingTestSuite`, `TestHardeningTestSuite/TestPanicDoesNotLogCredentials`): my shell still exported `LOG_FILES=false` from the benchmark session, `docker compose` passed it to the test container (compose now forwards it), and no log file was written. After `unset` the same run passed. `AGENT_RUNBOOK.md` now says so.
- **`scripts/e2e.sh --project rf-live-e2e`: 130 checks passed** (M1 25, M2 12, M3 22, M4 45, M5 26, counted from the `ok` lines of each section), then the Postman collection against the same stack: **46/46**, and the project was removed. The first run passed without a change to the script. Sections: foundation and catalog, policy configuration, golden cases through the Decision API, governance (including a rejection and a rollback), and the audit, metrics, and rate limit checks (the analysis budget ended in `429` with `Retry-After`).
- `./scripts/benchmark.sh` twice (release-like logging, then `--dev-logging`): no request failed, every response `200`. The figures, the environment, and the reading are in [BENCHMARK.md](BENCHMARK.md): the engine evaluates the demo policy in about 25 to 60 µs, `evaluate` takes about 25 ms sequentially, and the cost is database round trips (about 1.5 ms per query between containers on Docker Desktop). To check that claim, a temporary test timed `SELECT 1` 500 times through Goravel with log files on and off (1.4 and 1.8 ms) and `psql` on the socket inside the `db` container took 0.3 ms; the temporary test was deleted. `./scripts/benchmark.sh --self-test` (statistics code of `load.js`): ok.
- `redocly lint`: OpenAPI 0.20.0 valid; `./scripts/generate-postman.sh --check`: up to date (46). No contract change.
- `./scripts/coverage.sh rf-test-rf024cov`: unit **57.3%**, unit plus integration **90.1%**, the same as RF-023 because no application statement was added ([COVERAGE.md](COVERAGE.md)).
- Not covered: the scripts in CI (RF-025); login, publish, and large-database performance; more than one api instance; a second `benchmark.sh` run to measure the variation between runs (the engine benchmark was seen to vary from 34 to 47 µs between two runs).

## M5: RF-025 (CI/CD and local run)

Run on branch `feature/RF-025-ci-cd-local-run` (on top of `feature/RF-024-tests-benchmark`) on 24 November 2026, through `scripts/ci.sh` in the disposable projects `rf-test-ci-chunk1-contract`, `rf-test-ci-chunk1-mig`, `rf-live-ci-chunk2`, `rf-test-ci-chunk3-tests`, `rf-test-rf025cov`, and the temporary containers of the image and vulnerability gates, all removed on that name only.

- **`./scripts/ci.sh --only docs,contract,migrations,image,vuln`: ALL GATES PASSED** (`docs` 4 s, `contract` 349 s, `migrations` 356 s, `image` 154 s, `vuln` 99 s). **`ci.sh --only e2e`: PASS** (316 s): 130 checks and the Postman collection 46/46. **`scripts/test.sh --repeat 2`: ALL STEPS PASSED**: `gofmt` and `go vet` clean, **871 tests passed, 0 failed, 0 skipped**, 25 packages `ok` (866 at RF-024; 5 new: four contract documentation tests and `TestAppKeyMissing`), then the concurrency tests twice with `-race`.
- **Contract:** Redocly 2.79.0 lint without warnings (OpenAPI 0.20.1), the collection regenerated from scratch is byte-identical, and the new documentation tests passed after one fix to the spec: `GET /auth/me` had the `operationId` `me`, which the new lower camel case rule refused; it is `getCurrentUser` now. The health probes do not document `500` (they answer `503`), which the test knows.
- **Migrations:** 18 migrations applied, a second `migrate` did nothing, 18 rollback steps each ran and each changed the schema fingerprint, nothing application-specific was left, up-down-up and reset-up gave the same fingerprint. No migration needed a fix.
- **Image:** 83 MiB, non-root (uid 100), no `.env`, `api/`, Swagger UI, or source, `/health/ready` ok against a PostgreSQL 18 on a private network, `/swagger` and `/openapi.yaml` are 404, the security headers are set, `/metrics` needs a token, the logs go to stdout and no log file is written, and SIGTERM ends with exit code 0 and a `stopped` event. **It found a defect on its first real run:** without `APP_KEY` the container printed "Please initialize APP_KEY first" and exited with status 0 (Goravel does that while its packages are initialized, before `main`). The first fix, a check at the top of `main()`, did not work for that reason; the second, the package `app/preflight` imported for its `init` (it sorts before `goravel/config`), exits with status 1 and one JSON line, and the image check now requires a failure status for a missing key, an incomplete configuration, and the docs enabled in production, without any secret in the output. `artisan` is exempt (`key:generate`), and was checked.
- **Vulnerabilities:** `govulncheck` v1.1.4 on Go 1.25.14 found **26** reachable vulnerabilities in the first scan. Raising indirect dependencies within their line (pgx 5.7.2 to 5.9.2, x/text to 0.41.0, x/net to 0.58.0, x/crypto to 0.55.0, grpc to 1.83.2, brotli to 1.2.7, compress to 1.20.2) removed 9; `go build`, `go vet`, and the whole suite pass. The other **17** are in `scripts/vuln-baseline.txt`: 11 in the standard library and `x/net` with fixes only in Go 1.26.x (x/net 0.60.0 and otel 1.47 require Go 1.26.0, which `go get` said), and 4 in OpenTelemetry, where bumping the family to the fixed versions made `github.com/goravel/framework@v1.18.1/telemetry/instrumentation/log` fail to compile (`undefined: otellog.Value`), so it was not applied. The pipeline blocks new findings (SEC-11, High).
- **Trivy was not run.** `vuln-check.sh --image` built the image and saved it to a tar file, but the Trivy database download from `mirror.gcr.io` failed after 2 minutes. The script now separates "findings" (exit 10) from "could not run", the CI job is non-blocking, and this is TST-08.
- **Workflow:** `rhysd/actionlint:1.7.7` reports no problem in `ci.yml` (it also runs shellcheck on the `run:` blocks). The workflow was **not run on GitHub**. The action SHAs (`actions/checkout` v7.0.1, `actions/upload-artifact` v7.0.2) were read from the GitHub API on the day.
- **Documentation check:** `docs-check.sh` found no stale link or path in the 45 Markdown files at its first run, and reported the six new scripts as not described in `docs/SCRIPTS.md` until they were (which is its job). Its self-test caught an error in its own test of same-file anchors.
- **Script defects found while writing them, fixed in the scripts:** `image-check.sh` exited silently at its first line because `tr ... | head -c` under `pipefail` returns 141; a `docker save` to a `/tmp` path of Git Bash is not a path of `docker.exe` (the tar is now written inside the repository); the `/metrics` check read `wget` output that has no status line (it now uses `wget -S`); a shell that had exported `LOG_FILES` and a `python3` that is the Microsoft Store stub (it hangs) cost time, both noted in the runbook.
- `./scripts/coverage.sh rf-test-rf025cov`: unit **57.2%**, unit plus integration **90.0%** ([COVERAGE.md](COVERAGE.md)). The 0.1 point is `app/preflight` (6 statements in an `init`, 0%), checked by the image gate instead.
- Not covered: the workflow on GitHub (TST-08); Trivy; publishing the image; a cache of Go modules between runs (TST-09); a run of the whole `ci.sh` in one go (it was run in three parts because one command is limited to 30 minutes here; the sum of the gate times is about 45 minutes).

## M5: RF-026 (developer experience and demo)
Run on branch `feature/RF-026-developer-experience-demo` (on top of `feature/RF-025-ci-cd-local-run`) on 24 November 2026, in the disposable projects `rf-live-demo` and `rf-test-rf026`.
- **`./scripts/demo.sh --project rf-live-demo`: exit 0, twice.** The first run found a defect in the script (`set -e` stopped it when a field was missing from a response); fixed by dropping `-e`, because every step checks itself. The second run, from a new stack and a new database, ran the twelve steps: five applicants got `APPROVE` (grade A, 685.00), `REFER`, `REJECT` (`AGE_BELOW_MINIMUM`), `REJECT` (`BLACKLISTED`), and `422 INPUT_VALIDATION_ERROR`; the replay returned the same decision with `Idempotent-Replayed: true`; the head of risk was refused on tier 1 (`APPROVER_NOT_ELIGIBLE`); after the two approvals the version was `ACTIVE`, the same applicant was `REJECT`, and the first decision still read `APPROVE`; the audit trail had the four approval events without the approver comment, and the metrics were readable by the admin only (403 for the auditor). The project and its volumes were gone afterwards. This output is in `docs/DEMO.md`.
- **Fixture test:** `TestPolicyTestSuite/TestDemoFixturesGetTheirDocumentedOutcome` passes (5 fixtures, one 422, four decisions). `go vet ./tests/...` and `gofmt` are clean.
- **`./scripts/docs-check.sh`:** ok (49 Markdown files), including `docs/DEMO.md` and the new row in `docs/SCRIPTS.md`.
- **`./scripts/test.sh rf-test-rf026 --repeat 1`: ALL STEPS PASSED.** gofmt and `go vet` clean, `-race` on everything: 872 passed, 0 failed, 0 skipped, 25 packages ok (871 before, plus the fixture test); the concurrency tests passed once more with `-race`. `e2e.sh` and `coverage.sh` were not rerun: this ticket changes no code under `app/` and no API, so the 130 checks and the coverage figures (57.2% unit, 90.0% with integration) of RF-025 still describe the code.
- Not covered: the new Mermaid diagram was not rendered (the `mermaid-cli` image could not be pulled); `docs/DEMO.md` is not compared to the script output by a tool; the demo is not a CI gate.
## M5 milestone validation (`feature/M5-hardening`)
Run on 24 and 25 November 2026. The first two items ran in Compose; everything after them ran on the host, because Docker lost all its volumes and most images during the second stress run and the network was down (the cause was outside the scripts: the only `down -v` they ran were on `rf-test-stress` and `rf-test-stress2`). Host: Go 1.25.0 on Windows with the local module cache (`GOPROXY=off`), PostgreSQL 18 in a container on 127.0.0.1:55432, the API built with `go build` and started with `APP_ENV=local`, bcrypt cost 12 for the API and 4 for the tests.
- **Before any change, `./scripts/test.sh rf-test-m5val --repeat 2`: ALL STEPS PASSED** (872 tests, `-race`, concurrency tests twice).
- **First `./scripts/stress.sh` (Compose): every check passed, and it found the overload cliff**: from 128 workers all requests were `408`; nothing lost (817 stored, 773 seen), nothing duplicated, one decision for one key, recovery after a 4 s database pause without `500`, memory +2 MiB over a 60 s soak, login storm 2227 of 2239 refused with `429`, fairness kept. Details in [STRESS.md](STRESS.md).
- **Semantic and security review** of `main..RF-026`: 2 Medium and 12 Low findings, no High; fixes and open items in [M5_NOTES.md](M5_NOTES.md).
- **After the fixes, `go vet ./...`: clean. `go test -race -count=1 -timeout 28m ./...`: 880 passed, 0 failed, 0 skipped** (872 before, plus the in-flight gate, client address, and proxy check tests). After the `aggregate_id` fix two more full runs each had two or three `408` failures in different tests (`TestSubmitRacingWithAMatrixReplace...`, `TestAuthorization`, `TestSnapshotDoesNotChangeWhenTheDictionaryDoes`); each passed alone (the first five times in a row). The cause was REL-07: `storage/logs` had grown to 872 MB during the validation, and the synchronous appends to those files pushed single requests past 3 s under `-race`. With the files moved to `storage/logs-archive-20261125/` (git-ignored, nothing deleted) **the final full run: 881 passed, 0 failed, 0 skipped.**
- **`API=http://127.0.0.1:3999 ./scripts/e2e.sh --no-smoke`: 130 checks passed** (M1 to M5). The Postman smoke was skipped: its tools could not be installed offline.
- **`./scripts/demo.sh` on a fresh database: exit 0**, the twelve steps as in [DEMO.md](DEMO.md).
- **Stress phases with load shedding (host)**: ramp 16 to 512 workers without `408` or `500`, p99 of the accepted requests under 1.5 s, the rest `503`; one key stored once; recovery after a 4 s pause; 60 s soak, 13,577 decisions, +2.5 MB; login storm 13,662 of 13,674 refused; fairness kept. Not comparable in absolute numbers with the Compose run.
- **`./scripts/security-check.sh` (host API): 124 passed, 0 failed.** The first run found the `aggregate_id` `500` (fixed and re-run). `TRACE` checked with `curl`: `404`.
- **Contract tests** (`TestContractParityTestSuite`, `TestDocsTestSuite`) pass on OpenAPI 0.20.3.
- **Coverage (host)**: unit 57.7%, unit plus integration 90.1% ([COVERAGE.md](COVERAGE.md)).
- **Documentation audit**: about 60 statements that disagreed with the code were corrected; `node scripts/check-docs.js` passes (see the last line).
- **Final run in Compose, after the network came back** (the module volumes of the projects were filled from the host module cache, because the container got `connection refused` from `proxy.golang.org`):
  - `./scripts/generate-postman.sh`: 46 requests, then `--check`: up to date (the collection changed for 0.20.3).
  - `./scripts/ci.sh --only docs,contract`: **PASS** (docs 18 s, contract 548 s: Redocly lint, byte parity, contract tests).
  - `./scripts/ci.sh --only migrations,image`: **PASS** (374 s, 494 s).
  - `./scripts/ci.sh --only vuln`: **PASS**, 17 reachable findings, all in the baseline, no new one. The first two attempts failed before scanning because `go install` of the scanner could not reach the proxy; `vuln-check.sh` now reuses the cached scanner when it is the pinned version.
  - `./scripts/test.sh rf-test-m5final --repeat 1`: **ALL STEPS PASSED**, 881 passed, 0 failed, 0 skipped, 25 packages.
  - `./scripts/e2e.sh --project rf-live-m5e2e`: **130 checks passed, Postman smoke 46/46.** Two earlier attempts failed at the first check with `000`, because the shell had `MSYS_NO_PATHCONV=1` exported and Git Bash's curl could not write to the `/tmp` path; not a defect of the API or the script.
  - `./scripts/stress.sh`: **ALL STRESS CHECKS PASSED** (numbers in [STRESS.md](STRESS.md)).
  - `./scripts/security-check.sh --project rf-live-m5sec`: **124 passed, 0 failed.**
  - `./scripts/demo.sh --project rf-live-demo`: exit 0.
- Not run: `benchmark.sh` (the baseline phase of `stress.sh` measured the evaluate route on the same stack), the workflow on GitHub, Trivy.
- **Documentation of `scripts/` (follow-up):** `check-docs.js` checked only the `.sh` files at the top of `scripts/`, so `scripts/postman/smoke-check.js` was not described anywhere in `docs/SCRIPTS.md`. The checker now requires every file of `scripts/`, also in subfolders (a data folder may be named once); on the old text it reported exactly that file, and after the description was added `docs-check.sh` and its self-test (four new cases) pass, 54 Markdown files.
## M5: first run of the workflow on GitHub (PR #10)
Runs 45583106195 (`b4799d8`, cancelled by the next push) and 45584302316 (`fe0d049`) of `.github/workflows/ci.yml` on `ubuntu-latest`, 25 November 2026.
- **Passed on GitHub:** `docs`, `contract`, `migrations`, `image`, `vulnerabilities`, and **`vulnerabilities-image` (Trivy), its first successful run anywhere**.
- **`tests` failed:** 869 passed, 12 failed (9 tests of `TestLoggingTestSuite`, 1 of `TestHardeningTestSuite`, and the two suites), read from the `test-output` artifact. The log says `mkdir /workspace/storage/logs: permission denied; falling back to stdout only`. The checkout belongs to the runner user (uid 1001) and the `api` container runs as root with `cap_drop: ALL`, so it cannot create `storage/logs`; Docker Desktop does not enforce these permissions, so every local run passed. Reproduced locally with a Linux volume owned by uid 1001 and a root container without capabilities: the same error and the same failures. With `cap_add: DAC_OVERRIDE` on the `api` service, `TestLoggingTestSuite` and `TestHardeningTestSuite` pass with `-race` under the same conditions. **Fixed in `compose.yaml`; not yet confirmed by a new GitHub run.**
- **`e2e` failed, cause found in the third run (45591021471, `acc92b4`):** there `tests` passed (881 passed, 0 failed, concurrency tests three times, from the `test-output` artifact) and only `e2e` failed. Its step took 10 min 23 s (job API), which is the 120 x 5 s readiness wait of `e2e.sh`: the stack never became ready. The `api` service builds with `go build`, which stamps VCS data by running `git`; in the checkout of a runner `.git` belongs to the runner user, git refuses it ("dubious ownership"), and the build stops with `error obtaining VCS status: exit status 128`. `go test` and `go run` do not stamp, which is why `tests`, `contract`, and `migrations` passed, and the local runs passed because Docker Desktop shows the files as owned by root. Reproduced locally with a copy of the checkout, `.git` included, owned by uid 1001: `go build` fails with that message and `go build -buildvcs=false` builds. **Fixed in the `command` of the `api` service in `compose.yaml`;** an earlier simulation without `.git` had passed `e2e.sh` (130 checks) and the Postman smoke (46/46), which is why it did not show the cause.
- **Fourth run, 45596210311 (`736f83d`): every job passed**, `docs`, `contract`, `migrations`, `tests`, `e2e` with the Postman smoke, `image`, `vulnerabilities`, `vulnerabilities-image` (Trivy), and `CI passed`; 5 min 54 s. Both runner-only fixes are confirmed. After it, `continue-on-error` was removed from the Trivy job and the job was added to the `needs` of `CI passed`.
## M5: SEC-11, Go 1.26 and the module path (ADR 0029)
Run on branch `feature/M5-hardening` on 25 November 2026, in Compose (`golang:1.26-bookworm`, Go 1.26.11).
- **Scan before the change** (Go 1.26.11, `x/net` v0.63.0, OpenTelemetry still v1.44.0): 4 reachable findings, all OpenTelemetry; the 13 in the standard library and `x/net` were gone.
- **OpenTelemetry:** v1.47.0 needs `otel/log` v1.47.0, and Goravel v1.18.1 does not compile with `otel/log` v0.21.0, v0.22.0, or v1.47.0 (`undefined: otellog.Value` in `telemetry/instrumentation/log`); v1.46.0 and v1.45.0 with `otel/log` v0.20.0 compile. v1.46.0 was kept. Removing the telemetry provider would not help: `framework/log`, `database/db`, and `http/client` import the telemetry packages.
- **`./scripts/ci.sh --only docs,contract,migrations,image,vuln --id g126a`: ALL GATES PASSED** (docs 7 s, contract 463 s, migrations 293 s, image 235 s, vuln 190 s). `vuln`: "found 3 reachable vulnerabilities; 3 are in the baseline". `image`: the preflight still refuses a missing `APP_KEY` with a failure status, so the init order of `.../app/preflight` before `.../config` holds under the new module path.
- **`./scripts/test.sh rf-test-g126 --repeat 1`: ALL STEPS PASSED**, 881 passed, 0 failed, 0 skipped, 25 packages.
- **`./scripts/e2e.sh --project rf-live-g126`: 130 checks passed, Postman smoke 46/46.**
- **`./scripts/security-check.sh --project rf-live-g126sec`: 124 passed, 0 failed.**
- **`./scripts/coverage.sh rf-test-g126cov`:** unit 57.7%, unit plus integration 90.1%, the same as before; the script now prints paths relative to the module.
- Not run on Go 1.26: `stress.sh`, `benchmark.sh`, `demo.sh` (the evaluate path did not change).
## M5: second documentation audit (after ADR 0029)
25 November 2026, on `0a4838a`. A read-only audit of every guide, ADR, the design, the runbook, the env examples, the Compose and Docker comments, the script headers, the workflow, and the OpenAPI descriptions against the code found 28 current-state statements that the Go 1.26 move, the module path, the blocking Trivy job, and the green GitHub run had made wrong (for example "Trivy non-blocking", "17 in the baseline", "SEC-11 pending", "the workflow has not run on GitHub", ADRs "0001..0005", the import path `goravel/app/preflight` in the runbook, M2 to M4 tickets "not merged", and 13 unticked boxes of the Final Checklist). All were corrected; historical run records were left as they are. The Final Checklist now has 12 of 13 boxes ticked; "CI passes" is ticked after a green GitHub run on the final commit. A scan of the tracked files for private keys, cloud and GitHub tokens, and filled-in secrets of `.env` found none, and no `.env`, `.env.agent`, `.pem`, or `.key` file is tracked. `./scripts/docs-check.sh`: ok.
## M5: merge to `main` (PR #10)
- **Run 45620740455** on the pull request (`0de6818`, Go 1.26.11, module `github.com/lathief/RiskForge`): all 9 jobs passed, `vulnerabilities-image` (Trivy, now blocking) and `CI passed` included.
- PR #10 merged on 25 November 2026 at 13:20 UTC (merge commit `fdd3354`). **Run 45622572162** on `main` after the push: all 9 jobs passed.
- Branch protection of `main` after the merge: none (GitHub API: `protected: false`, no required status checks, no rulesets). `CI passed` as the required check is left to the repository owner (`docs/CI.md`).
- Dependabot opened three pull requests after the merge: #11 (`alpine` 3.22 to 3.24, release runtime), #12 (`golang` 1.26-alpine to 1.27-alpine, `Dockerfile` only), and #13 (`expr-lang/expr` 1.17.8 to 1.18.1, the rule language). #12 contradicts ADR 0029; `.github/dependabot.yml` now proposes only patch releases of `golang` (SEC-16).
## OPS-01: database settings (REL-13, part of SEC-19), `feature/OPS-01-database-config`
28 November 2026, Compose, Go 1.26.11. Changes: `config/database.go` (pool and session timeouts from the environment, connection string built by `support.PostgresDSN`, `DB_SSLMODE` with a default by environment), `app/support/config_validator.go` (bounds, idle not above open, TLS refused outside local and testing), `scripts/image-check.sh` (release image against a TLS database), `compose.yaml`, `.env.example`.
- **`./scripts/test.sh rf-test-ops01all --repeat 3`: ALL STEPS PASSED**, 891 passed, 0 failed, 25 packages (881 before, 10 new: validator bounds and TLS, DSN escaping, and `tests/feature/database_limits_test.go`, which shows that PostgreSQL itself cancels `pg_sleep` after the statement timeout and that the session carries both timeouts).
- **`./scripts/image-check.sh`: ok.** New checks: production with `DB_SSLMODE=disable` is refused and the log names the setting; the API connects to a TLS database (`pg_stat_ssl`) with the default `require`.
- **`./scripts/migration-check.sh rf-test-ops01mig`: ok** (18 migrations). `artisan` runs without the timeouts.
- **`./scripts/e2e.sh --project rf-live-ops01b`: 130 checks passed.** Postman smoke 46/46.
- **`./scripts/vuln-check.sh`: no new finding** (3 in the baseline, SEC-15).
- Behavior change: the default open pool is 64 (was 100), and a value outside 1 to 90 stops the start.
- Not verified: `DB_SSLMODE=verify-full` with a real certificate chain; a production deployment (only the release image against a self-signed TLS database).

## Not verified yet

| Item | Why | Planned in |
|---|---|---|
| `stress.sh`, `benchmark.sh`, `demo.sh` on Go 1.26 | The evaluate path did not change | After M5 |
