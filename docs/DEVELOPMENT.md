# Development guide

This is the command reference for developers and AI coding assistants working on the repository (formerly `AGENT_RUNBOOK.md`).

All Go, migration, and test commands run **in a container**, not on the host. Go and PostgreSQL do not need to be installed on the host. Design details: `SYSTEM_DESIGN.md` section 5.5.

## Rules

- Use a unique Compose project name (`-p`) per session. Use `rf-dev` for development and `rf-test-<ticket>` for tests (for example `rf-test-rf012`).
- Do not test against the `rf-dev` database.
- `down -v` deletes volumes. Run it only with an explicit `-p rf-test-<ticket>`.
- Do not mount the Docker socket, and do not use `privileged`, `host network`, or `external` volumes/networks.

## Initial setup (once)

```sh
./scripts/init-dev-env.sh        # creates or completes .env.dev (git-ignored); existing values are never overwritten
docker compose -p rf-dev --env-file .env.dev config --quiet
```

## Development (`rf-dev`)

```sh
docker compose -p rf-dev --env-file .env.dev up -d
docker compose -p rf-dev --env-file .env.dev exec -T api ./artisan migrate
curl -fsS http://127.0.0.1:3000/health/live
curl -fsS http://127.0.0.1:3000/health/ready
docker compose -p rf-dev --env-file .env.dev down      # stop; the data is kept
```

The first time, the container downloads and compiles dependencies, so `/health/live` becomes available only after a few minutes.

## Isolated tests (`rf-test-<ticket>`)

```sh
P=rf-test-rf001
docker compose -p $P --env-file .env.dev up -d db
docker compose -p $P --env-file .env.dev run --rm --no-deps api ./artisan migrate
docker compose -p $P --env-file .env.dev run --rm --no-deps api go vet ./...
docker compose -p $P --env-file .env.dev run --rm --no-deps -e HASH_BCRYPT_ROUNDS=4 api go test -race -count=1 -timeout 25m ./...
docker compose -p $P --env-file .env.dev down -v --remove-orphans   # this project only
```

`-timeout 25m` is required for the whole `./...`: the `tests/feature` suite takes about 10 minutes with `-race` (603 s in RF-022). That equals the Go default limit of 10 minutes, and it will exceed it as tests are added (`panic: test timed out after 10m0s`). It is not needed for a single suite or a single package. Add `-T` to `docker compose run` when the command runs from a script or in the background without a terminal.

`HASH_BCRYPT_ROUNDS=4` is required for tests. With the production cost (12), login under the race detector exceeds the 3-second request timeout and the test fails with 408. The test `TestPasswordsAreStoredHashed` fails with a clear message if this flag is forgotten. If the test database already holds cost-12 hashes from an earlier run, delete the test project with `down -v` first.

## Database and migrations

Commands (run them through the `api` container; see the section above for the `docker compose` prefix):

```sh
./artisan migrate              # runs the migrations not applied yet; safe to repeat
./artisan migrate:rollback     # rolls back the last migration batch
./artisan make:migration name  # creates a new migration file in database/migrations
```

A new migration must be registered in `bootstrap/migrations.go`.

**Rollback deletes data.** `Down()` on a table migration runs `DROP TABLE`, which deletes every row of that table. The ban on `CASCADE` only stops a rollback from also deleting other dependent objects (for example `DROP SCHEMA` fails if the schema still contains tables); it does not protect the table contents. Do not run `migrate:rollback` on a database whose data you want to keep; back it up first.

### Reset a local database

- **Test (`rf-test-*`):** delete the whole project with `docker compose -p rf-test-<ticket> --env-file .env.dev down -v --remove-orphans`, then recreate it.
- **Development (`rf-dev`):** `docker compose -p rf-dev --env-file .env.dev exec -T api sh -c './artisan migrate:reset && ./artisan migrate && ./artisan db:seed'`. This is destructive; run it only if you really want to delete the `rf-dev` data.
- **Do not use `./artisan migrate:fresh`.** It drops only the tables in the `public` schema, then the migrations fail (`relation "roles" already exists`) while still printing "success", which leaves the database half-built. `migrate:reset` runs the `Down()` of every migration in reverse and handles the per-module schemas correctly. If `migrate:fresh` has already broken the database, use `down -v`.

### Data access and transaction patterns

- Use cases depend on the `tx.Manager` port (`app/platform/tx`), not on Goravel.
- Repository adapters use `database.Manager` (`app/platform/database`) and **always** call `manager.Querier(ctx)` for queries. Do not use `facades.DB()` or `facades.Orm()` directly in a repository, because those queries run outside the transaction.
- `WithinTransaction(ctx, fn)` commits if `fn` returns `nil`, and rolls back if `fn` returns an error or panics. Goravel turns a panic into an error. Nested calls with the same `ctx` join the outer transaction (no savepoint).
- Raw SQL (`Insert`, `Select`, `Statement`) uses the PostgreSQL placeholders `$1, $2, ...`, not `?`.
- An example of the pattern and the atomicity tests are in `tests/feature/database_test.go`.

## Identity, login, and RBAC

The synthetic demo users (`demo_admin`, `demo_analyst`, `demo_approver_1`, `demo_approver_2`, `demo_auditor`, `demo_loan_application`) share one password from `DEMO_USER_PASSWORD` in `.env.dev`. The seeder runs only if `APP_ENV` is `local` or `testing`, and it does not overwrite existing users.

```sh
docker compose -p rf-dev --env-file .env.dev exec -T api ./artisan db:seed --seeder DemoUsersSeeder

PW=$(sed -n 's/^DEMO_USER_PASSWORD=//p' .env.dev)
curl -s -X POST http://127.0.0.1:3000/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d "{\"username\":\"demo_analyst\",\"password\":\"$PW\"}"
curl -s http://127.0.0.1:3000/api/v1/auth/me -H "Authorization: Bearer <access_token>"
```

Rules for new endpoints (full decision in `docs/adr/0002-authentication-and-rbac.md`):

- Protect the route with `middleware.NewAuthenticate(...)` followed by `middleware.NewRequirePermission(domain.Perm...)`. Check the permission, not the role name.
- Add a new permission in `app/modules/identity/domain/permission.go`, and make sure `TestSeparationOfDuties` still reflects the prohibitions in `SYSTEM_DESIGN.md` section 4.
- Register test-only routes in `tests/routes.go`, **not** in `SetupSuite`. The Fiber driver installs the 404 handler (fallback) as a catch-all on the first request; a route registered after that is shadowed and always returns 404.
- `middleware.Recover` handles panics. It writes only the request ID, module, method, path, panic value, and stack trace to `error.log`. Do not bring back the default Goravel handler; it logs headers (tokens) and body (passwords).
- A handler that can run long must stop when `ctx.Context()` finishes (3-second timeout) and must not write a response afterwards. The Fiber driver has already written 408 to the request context and left it; writing a response after that is a data race (see ADR 0004).
- Pass `ctx.Context()` to the use case, **not** `http.Context`. The Fiber driver returns `http.Context` to the pool after the handler finishes, so passing it to a database query causes a data race.
- Return errors with the helpers in `app/http/responses` so the format and `request_id` stay consistent.

## Product catalog and API contract

- `./artisan db:seed` runs all demo seeders, including the `KTA_DEMO` product. Single seeder: `--seeder DemoProductsSeeder`.
- Products are never deleted. Deactivate with `PATCH /api/v1/products/{code}` `{"status":"INACTIVE"}`. `code` cannot be changed.
- The API contract is in `api/openapi/openapi.yaml`. Update this file in the same ticket as the endpoint change, then run the lint:

```sh
docker run --rm -v "$PWD/api/openapi:/spec:ro" redocly/cli:2.79.0 lint /spec/openapi.yaml
```

In Git Bash on Windows, run it with `MSYS_NO_PATHCONV=1` and replace `$PWD` with `$(pwd -W)`.

## Data dictionary (RF-005)
- `./artisan db:seed` also runs `DemoDictionarySeeder` (8 variables from `SYSTEM_DESIGN.md` section 8). Single seeder: `--seeder DemoDictionarySeeder`. The seeder creates variables through the service, so each variable gets a version history and raises the schema version; existing variables are not touched.
- Endpoints: `/api/v1/dictionary/variables` (GET, POST) and `/api/v1/dictionary/variables/{variable_code}` (GET, PATCH). Permissions `dictionary:read` / `dictionary:write` (admin and analyst may write).
- The dictionary is **append-only**: there is no DELETE, and PostgreSQL triggers reject UPDATE/DELETE on `dictionary.variables` and `dictionary.variable_versions`. To empty a test database use `TRUNCATE` (it does not fire triggers) or `down -v`; in `rf-dev` use `migrate:reset` (destructive, see the reset section).
- Every dictionary write must go through `VariableService`: it locks `dictionary.schema_state` first (one writer at a time), so schema versions are sequential with no gaps. Do not write to its tables directly from other application code.
- `domain.ValidateInput(dictionary, input)` validates applicant input against the dictionary. Use this function in the feature builder and the Decision API; do not rewrite the type/range rules.
- A new test that touches the dictionary tables empties them with `TRUNCATE TABLE dictionary.variable_versions, dictionary.variables` and `UPDATE dictionary.schema_state SET current_version = 0` (see `DictionaryTestSuite.SetupTest`).
- The Postman smoke run uses the `demo_auditor` token (read-only role). `demo_analyst` is not used because it may write to the dictionary, so a write request would change data. The environment variable `variableCode` (default `age_years`) is used by the `{variable_code}` requests.

## Decision matrix (RF-009)
- Endpoints: `GET`, `PUT`, and `DELETE /api/v1/policy-versions/{version_id}/decision-matrix` (permissions `policy:read` / `policy:write`). `PUT` replaces the whole matrix; `DELETE` removes it (204). `DRAFT` only.
- Validation is in `domain.ValidateMatrix` (`app/modules/policy/domain/matrix.go`): rows `[min_score, max_score)` ascend with no gaps or overlaps; if the draft has a scorecard, the rows must cover `Scorecard.ScoreRange()` (`does_not_cover_score_range`). Scores are `NUMERIC(12,2)`, computed with `math/big.Rat`.
- `PUT` scorecard does not check the matrix; submit checks everything together (`domain.ValidatePolicy` since RF-010, matrix paths start with `decision_matrix.`). A new content part follows the same pattern: a domain validator, a path prefix, and an entry in `domain.Content`.
- `DecisionMatrix.Lookup` is used by the RF-013 evaluator; it never returns a default decision.
- The table `policy.decision_matrix_rows` can be written only while its parent version is `DRAFT` (trigger). A test that empties the policy tables includes it at the start of the `TRUNCATE` (see `PolicyTestSuite.SetupTest`).
- `./artisan db:seed` fills the `SYSTEM_DESIGN.md` 20.3 matrix on the `KTA_DEMO` version 1 draft as long as that draft has no matrix; the complete demo draft passes submit.
- **Shared log:** `storage/logs` is mounted by all Compose projects. Do not run two stacks (for example `rf-dev` and `./scripts/coverage.sh`) at the same time: concurrent writes through a Windows bind mount can truncate `query.log` lines, and `LoggingTestSuite` then fails with "invalid JSON line". If this happens, move the damaged log file away (do not run the suite against it) and run again.

## Test cases and full validation (RF-010)
- Endpoints: `GET` and `PUT /api/v1/policy-versions/{version_id}/test-cases` (permissions `policy:read` / `policy:write`, `PUT` only on `DRAFT`) and `POST /api/v1/policy-versions/{version_id}/validate` (permission `policy:submit`, any status, writes nothing).
- The only point of full validation is `domain.ValidatePolicy` (`app/modules/policy/domain/validation.go`); `PolicyService.Validate` and `PolicyService.Submit` call the same function through `PolicyService.validate`. A new content part (for example the feature definition in RF-011) is added to `domain.Content`, `loadContent`, and `ValidatePolicy`, not to submit separately.
- Completeness: submit needs a scorecard, a decision matrix, and at least one `required` test case. A test that only wants to submit uses the helper `s.submit(versionID)` in `tests/feature` (it completes the empty parts, then submits) or `f.submit` in a unit test; use `s.submitRaw` to test rejection.
- Test case input is run against the dictionary through the `DictionaryReader.CheckInput` port (the adapter in `infrastructure/adapters.go` calls `dictionary/domain.ValidateInput`). The policy domain does not import the dictionary domain.
- **Golden tests have been executed since RF-013** (`domain.RunTestCases`, called by `ValidatePolicy`). `pending_checks` contains `golden_test_execution` only when the test cases are not run (there is another validation issue, or there is no `InputPreparer`); never empty it without running the cases. A test that builds a complete draft through `complete()` gets a `FILLER_CASE` test case that records the actual policy result; a test that changes the rules, scorecard, or matrix afterwards must call `complete()` again (it updates the filler) or write its own test case.
- `SnapshotFormat` = 2 (adds `test_cases`). Old format 1 snapshots are never rewritten.
- The table `policy.test_cases` can be written only while its parent version is `DRAFT` (trigger) and is always named first in the policy tables `TRUNCATE`.
- `./artisan db:seed` fills six golden cases (`DemoTestCases`) on the `KTA_DEMO` version 1 draft as long as that draft has no test case; the demo draft passes `POST .../validate` (`TestTheSeededDemoPolicyIsValid`).
## Scorecard (RF-008)
- Endpoints: `GET`, `PUT`, and `DELETE /api/v1/policy-versions/{version_id}/scorecard` (permissions `policy:read` / `policy:write`). `PUT` replaces the whole scorecard in one transaction; `DELETE` removes it (204). `DRAFT` only; a frozen version returns `409 POLICY_VERSION_FROZEN`.
- Validation is in `domain.ValidateScorecard` (`app/modules/policy/domain/scorecard.go`). Bins are `[min, max)`, written in ascending order with no gaps or overlaps, and must cover the whole range of the dictionary variable (`does_not_cover_lower_bound`/`does_not_cover_upper_bound`). The variable must be `INTEGER` or `DECIMAL` at the draft's `dictionary_schema_version`.
- All score numbers are `math/big.Rat` and decimal strings; never use `float64` for points, bin bounds, or totals. Points are `NUMERIC(12,2)` and bounds are `NUMERIC(26,8)`; bounds are read back through `domain.CanonicalDecimal`, so the stored scorecard is exactly the one that was validated.
- `Characteristic.SelectBin` and `Scorecard.TotalScore` are the functions the RF-013 evaluator will use; change them only together with the property test in `scorecard_test.go` (`TestTheValidationGuaranteesExactlyOneBinForEveryValue`).
- The tables `policy.scorecards`, `policy.scorecard_characteristics`, `policy.scorecard_bins` can be written only while their parent version is `DRAFT` (trigger). A test that empties the policy tables includes all three in one `TRUNCATE` (see `PolicyTestSuite.SetupTest`).
- Clone copies the scorecard; submit rechecks the RAC rules and the scorecard together (`422 POLICY_VALIDATION_FAILED`, scorecard paths start with `scorecard.`). The snapshot contains `scorecard` or `null`.
- `./artisan db:seed` fills the illustrative `SYSTEM_DESIGN.md` 20.2 scorecard on the `KTA_DEMO` version 1 draft only as long as that draft has no scorecard.

## RAC rules and the expression language (RF-007)
- Endpoints: `GET` and `PUT /api/v1/policy-versions/{version_id}/rac-rules` (permissions `policy:read` / `policy:write`). `PUT` replaces the whole list in one transaction; the array order is the evaluation order. `DRAFT` only; a frozen version returns `409 POLICY_VERSION_FROZEN`.
- Every expression is checked by `ruleengine.Analyze` (a pure package in `app/modules/ruleengine`): syntax, the allowed subset of the `expr` language, variable names that exist in the dictionary at the draft's `dictionary_schema_version`, and a boolean result. The results are `syntax_error`, `unsupported_syntax`, `unknown_variable`, `type_error` in `details[].issue`, with a `message` when needed.
- Adding a language feature (function, operator, type) means changing the allowlist in `check.go` **and** adding rejection/acceptance tests in `check_test.go`. Do not open up the `expr` built-ins; all of them are disabled (`DisableAllBuiltins`) and only AST nodes on the list pass. `DECIMAL` values are checked as numbers without changing their calculation semantics; decimal precision at evaluation time is decided in RF-012 (ADR 0008).
- `rule_code` is unique per version, `reason_code` is required and may be shared, the maximum is 100 rules, and a single-line expression has a maximum of 500 characters.
- The table `policy.rac_rules` can be written only while its parent version is `DRAFT` (trigger). A test that empties the policy tables must include `policy.rac_rules` in one `TRUNCATE` (see `PolicyTestSuite.SetupTest`, `ProductTestSuite.SetupTest`).
- Clone copies the rules as they are (without revalidation); submit rechecks all expressions against the draft's dictionary and fails with `422 POLICY_VALIDATION_FAILED` (the draft stays `DRAFT`). The snapshot contains the ordered `rac_rules` and is part of the checksum.
- `./artisan db:seed` fills three example rules on the `KTA_DEMO` version 1 draft only as long as that draft has no rules.

## Policy package and version (RF-006)
- `./artisan db:seed` also runs `DemoPolicySeeder`: the `KTA_DEMO`/`DEFAULT` package with a version 1 draft (it needs the demo product and dictionary; the seeder order is already correct). Since RF-007..RF-010 the seeder also fills the RAC rules, scorecard, matrix, and test cases on that draft, only if the latest version of the package is still the version 1 draft and that part is empty; old data (for example `rf-dev`) is not touched (`docs/M2_NOTES.md`). Single seeder: `--seeder DemoPolicySeeder`. The seeder never submits or activates.
- Endpoints: `/api/v1/policies` (GET, POST), `/api/v1/policies/{policy_id}` (GET), `/api/v1/policies/{policy_id}/clone` (POST), `/api/v1/policy-versions/{version_id}` (GET, PATCH), `/api/v1/policy-versions/{version_id}/submit` (POST). Only `RISK_ANALYST` writes and submits; `ADMIN` cannot read policies.
- A version that is not `DRAFT` is frozen: the service rejects changes (`409 POLICY_VERSION_FROZEN`) and PostgreSQL triggers reject changes to content, `DELETE`, and status transitions outside `SYSTEM_DESIGN.md` 9.2. A package is never changed or deleted. To reset a test database use `TRUNCATE` (it does not fire triggers) or `down -v`.
- A test that empties `catalog.products` must also empty the dependent approval, decision, and policy tables in one `TRUNCATE` (`TRUNCATE TABLE approval.actions, approval.requests, approval.workflow_steps, approval.workflow_versions, approval.workflow_definitions, decision.rule_traces, decision.runs, decision.requests, policy.active_policy_bindings, policy.test_cases, policy.decision_matrix_rows, policy.scorecard_bins, policy.scorecard_characteristics, policy.scorecards, policy.rac_rules, policy.policy_versions, policy.policy_packages, catalog.products`), because of the foreign keys referencing products and policy versions. See `ProductTestSuite.SetupTest` and `PolicyTestSuite.SetupTest`.
- Draft content added by RF-007..RF-010 must be written only while the version is `DRAFT`, be copied by clone in the same transaction (after the package is locked), and be included in `snapshotDocument` (`app/modules/policy/domain/snapshot.go`). Change `SnapshotFormat` if the meaning of the snapshot changes.
- Other modules are read through ports (`ProductLookup`, `DictionaryReader`), not through their tables.
- The Postman smoke run needs a seeded stack: `scripts/postman/resolve-ids.js` fetches the first policy id for the variables `policyId` and `versionId`.

## Feature builder (RF-011)
- `domain.BuildFeatures(dictionary, input)` (`app/modules/dictionary/domain/feature.go`) is the only place where `DERIVED` variables are computed. Use this function in the evaluator (RF-012, RF-013) and the Decision API (RF-014); do not rewrite the formulas or divide `big.Rat` anywhere else.
- Formulas are in code (`Formulas()`), not in the database or `expr` expressions. To change a formula: change its calculation function, raise `Version`, and add a test. Adding a new `DERIVED` variable means adding a formula; without a formula, `BuildFeatures` returns `ErrFeatureConfiguration`.
- Do not use `float64` for money or ratios, and do not round in the middle of a calculation. Compare `FeatureValue.Value` (exact); `Display()` is for output only.
- Two error types with different meanings: `*InputError` (caller mistake, `INPUT_VALIDATION_ERROR`) and `ErrFeatureConfiguration` (`POLICY_CONFIGURATION_ERROR`). Neither is a `REJECT`; check them with `errors.As` and `errors.Is`.
- RF-011 adds no endpoint, so OpenAPI and Postman do not change. The next M3 ticket that adds an endpoint (RF-014) must update them in the same ticket.
- Limits and open decisions: `docs/M3_NOTES.md`; decision: `docs/adr/0012-feature-builder.md`.
## RAC evaluator (RF-012)
- RAC rule evaluation is in `app/modules/ruleengine/evaluate.go`: `CompileRules(rules, env)` once, then `CompiledRules.Evaluate(facts)`. Do not run expressions through the `expr` VM (`expr.Run`): that VM uses `float64`. Do not write a second evaluator in another module.
- Facts are built by `dictionary/domain.BuildFacts(dictionary, input)`; stored rules are converted with `policy/domain.RuleSet.EngineRules()`. A fact is a `*big.Rat`, a `bool`, or `nil` (an explicit null); a missing key is an error, not null.
- Compare with `errors.As`/`errors.Is`: `*ruleengine.EvaluationError` (`EVALUATION_ERROR`), `*ruleengine.CompileError` / `ruleengine.ErrConfiguration` (`POLICY_CONFIGURATION_ERROR`), `*domain.InputError` (`INPUT_VALIDATION_ERROR`). None of them may become a `REJECT`.
- Adding a language feature: change the allowlist in `check.go`, add its handling in `convert`/`binary` in `evaluate.go`, and add tests in `check_test.go` and `evaluate_test.go`. An unhandled node must become a `CompileError`, not be skipped.
- `CompiledRules` is immutable and safe for goroutines; do not add mutable state to it (the RF-016 cache shares it).
- RF-012 adds no endpoint, so OpenAPI and Postman do not change. Decision: `docs/adr/0013-rac-evaluator.md`; limits: `docs/M3_NOTES.md`.
## Decision evaluator and golden tests (RF-013)
- The decision evaluator is in `app/modules/policy/domain/evaluate.go`: `CompilePolicy(content, dictionary)` once, then `CompiledPolicy.Evaluate(facts)` for RAC, scorecard, matrix, and `Precedence`. Use this function in the Decision API (RF-014), the simulator (RF-017), and golden tests; do not write bin selection, score summation, or precedence anywhere else. `SelectBin`, `TotalScore`, and `Lookup` remain the only definition of the `[min, max)` interval.
- The `Evaluate` result keeps `MatrixDecision` (before precedence) and a trace per characteristic. Failures: `*ScoringError` (`EVALUATION_ERROR`), `*ruleengine.EvaluationError` (`EVALUATION_ERROR`), and anything for which `errors.Is(err, domain.ErrPolicyConfiguration)` holds (`POLICY_CONFIGURATION_ERROR`). None of them becomes a default `REJECT` or `APPROVE`.
- Golden tests: `domain.RunTestCases(compiled, prepare, cases)`; `ValidatePolicy` calls it through the `InputPreparer` port, which is filled by `DictionaryVersions.PrepareInput` (it uses `dictionary/domain.BuildFacts`). A required case that fails blocks submit; an optional case does not. Reason codes are compared as a set (an empty list means none); the grade is compared only if it is named.
- Changing the `validate` response or the golden test issues means changing the contract: update `api/openapi/openapi.yaml`, run the Redocly lint, `./scripts/generate-postman.sh`, and `--check`, in the same ticket (done in RF-013, OpenAPI 0.11.0).
- Tests that build a complete draft: `complete()` in `tests/feature/policy_test.go` and `application/testcase_service_test.go` fills `FILLER_CASE` with the actual policy result. If a test changes the rules, scorecard, or matrix after that and still wants submit to succeed, call `complete()` again (the filler is updated) or write its own test case.
- Decision: `docs/adr/0014-scorecard-matrix-evaluator-and-golden-tests.md`; limits: `docs/M3_NOTES.md`.
## Decision API (RF-014)
- Endpoint: `POST /api/v1/decisions/evaluate`, permission `decision:evaluate` (only `demo_loan_application`). Request body `{"application_id","product_code","applicant":{...}}`; money is a decimal string. Examples and real responses: `docs/API_EXAMPLES.md`.
- Structure: the controller (`app/http/controllers/decision_controller.go`) only maps HTTP and errors; the use case is in `app/modules/decision/application` (port `PolicyResolver`); the adapter in `app/modules/decision/infrastructure` calls `PolicyService.ActiveVersion`, `domain.ParseSnapshot`, `domain.CompilePolicy`, and `dictionary/domain.BuildFacts`. Do not put decision logic in the controller, and do not read the policy content tables for evaluation: evaluation uses the frozen snapshot whose checksum is verified.
- Active policy: the table `policy.active_policy_bindings`. In development, `./artisan db:seed` runs `DemoActivePolicySeeder` (only `APP_ENV` local/testing), which submits the demo draft and binds it as active. Do not add an endpoint or use case that activates a policy outside approval (M4). A new test that touches policy must add `decision.rule_traces, decision.runs, decision.requests, policy.active_policy_bindings` to the `TRUNCATE` that empties the policy tables (see `PolicyTestSuite.SetupTest`, `ProductTestSuite.SetupTest`), because `decision.runs` references `policy.policy_versions`.
- Status 200 is only for business decisions. Technical failures (`POLICY_CONFIGURATION_ERROR`, `EVALUATION_ERROR`, `INTERNAL_ERROR`) are 500 with no decision; invalid data is 422. Never map an error to `REJECT`.
- Changing the response or error shape means changing the contract: update `api/openapi/openapi.yaml`, the Redocly lint, `./scripts/generate-postman.sh` and `--check`, run `./scripts/smoke-postman.sh` (the evaluate request is answered with 403 for the auditor), and update `expectedOperationCount` in `tests/feature/api_contract_test.go`.
- An old `rf-dev` has no active policy (an empty version 1 draft), so evaluate answers 409 there; a new stack, or the result of `migrate:reset` + `migrate` + `db:seed`, has one.
- Decision: `docs/adr/0015-decision-api-and-active-policy-resolution.md`; limits: `docs/M3_NOTES.md`.
## Decision persistence and idempotency (RF-015)
- `POST /api/v1/decisions/evaluate` must carry the header `Idempotency-Key` (1 to 128 characters of `A-Za-z0-9._:-`, starting with a letter or digit). A decision is stored once per `(user, key)`; the same request returns the stored decision with the header `Idempotent-Replayed: true`; a different request with the same key returns `409 IDEMPOTENCY_CONFLICT`. Read it back with `GET /api/v1/decisions/{decision_id}`.
- `EvaluationService.Evaluate` (updated in Phase 2, ADR 0031): performs a lock-free `FindByKey` replay lookup first, resolves and compiles the active policy **outside** `WithinTransaction`, then opens one transaction to claim `(client_id, idempotency_key)`, evaluate in memory, and persist run + rule traces in one writable CTE (`DecisionRepository.Save`). Do not store an error result under the key, and do not send the response before commit. All queries go through `database.Manager.Querier(ctx)` (`app/modules/decision/infrastructure/decision_repository.go`).
- The claim uses `INSERT ... ON CONFLICT DO NOTHING RETURNING` on the unique `(client_id, idempotency_key)`: a concurrent duplicate waits for the first transaction, so no extra lock is needed. Do not replace it with "check, then insert".
- The tables `decision.requests`, `decision.runs`, `decision.rule_traces`, and `decision.runs_archive` (monthly range-partitioned archive table from `20261211000001`) are append-only (triggers reject UPDATE and DELETE). To empty a test database use `TRUNCATE`; in `rf-dev`, `migrate:reset` deletes all decisions (destructive). Adding a column to a decision table means a new migration, not an UPDATE of old data.
- `application.Outcome` carries JSON tags and is stored as-is in `runs.outcome`. Changing the name or shape of its fields changes how old decisions are read; add new fields, and do not rename fields that are already stored.
- Concurrency tests: `TestConcurrent*Produce*` and `TestConcurrentRequests*` in `tests/feature/decision_test.go` call the use case from many goroutines on top of the real repository. Run them with `-race -count=8` if you change the claim or the transaction.
- The Postman smoke run calls `GET /decisions/{decision_id}` with a placeholder `decisionId` and expects 404 (`scripts/postman/smoke-check.js`); do not change it to 200 without creating a decision in the script (the auditor is read-only).
- Decision: `docs/adr/0016-decision-persistence-and-idempotency.md`; limits: `docs/M3_NOTES.md`.
## Compiled policy cache (RF-016)
- Every decision reads the active version pointer (`PolicyService.ActiveReference`, without the snapshot), then fetches the compiled policy from the cache `decision/infrastructure/policy_cache.go` with the key `(version id, checksum)`. Only on a miss does `LoadActiveSnapshot` read the snapshot, followed by `ParseSnapshot` and `CompilePolicy`. Do not add a TTL or invalidation: the key is immutable, and publish points to another version. Do not cache the pointer; the pointer must be read for every decision (Section 10.6).
- `resolvedPolicy` is shared by all requests, so it must stay immutable: do not add mutable fields or methods that write to the dictionary, `CompiledPolicy`, or the `known` map. `Evaluate` must not change the applicant map.
- The cache stores deterministic errors (`ErrPolicyConfiguration`) and does not store temporary failures. If you add an error kind in `load`, decide which one it is; the `cacheable` function is in `ResolveActive`. A code fix that makes an old snapshot readable requires a process restart.
- The loader runs in the goroutine of the first caller, with that caller's context and transaction. Do not move it to another goroutine with the same context: a database transaction is not safe to use across goroutines.
- The decision cache (`decision/infrastructure/policy_cache.go`) is for the decision path. The simulator (RF-017) compiles mutable drafts fresh on every call; for frozen versions (non-empty checksum), `simulation/infrastructure/policy_source.go` keeps a separate 64-entry LRU cache to accelerate historical backtesting (`POST .../backtest`, ADR 0032).
- `PolicyResolver.CacheStats()` gives hits, misses, loads, waits, and entries for tests; a test that proves "one load" uses those numbers. To run an informal benchmark: `go test -run XXX -bench BenchmarkResolveAndEvaluate ./database/seeders/` (not a baseline, see RF-024).
- Tests: `app/modules/decision/infrastructure/policy_cache_test.go` (unit, `-race`), `database/seeders/demo_decision_cache_test.go` (the resolver on top of the demo policy), `tests/feature/decision_cache_test.go` (a publish done by hand through SQL, a single load from a real database). Decision: `docs/adr/0017-compiled-policy-cache.md`.
## Policy simulator (RF-017)
- Endpoint: `POST /api/v1/policy-versions/{version_id}/simulate`, permission `policy:simulate` (only `demo_analyst`). Body `{"applicant": {...}}`; a version of any status. Real example: `docs/API_EXAMPLES.md`, section "Policy simulator".
- One evaluation core: `decision/infrastructure.NewEvaluablePolicy(ref, content, dictionary)` is used by the Decision API resolver (frozen snapshot) and by the simulator (draft content). Do not write a second evaluation, trace mapping, or input validation in the `simulation` module; change the shared function and let `TestSimulationMatchesTheDecisionOfTheSameVersion` prove that both agree.
- The decision and simulation responses share `outcomeResponse`/`toOutcomeResponse` (`app/http/controllers/decision_controller.go`), and the OpenAPI schema `SimulationResult` references the `DecisionResult` properties. A new trace field is added there once.
- The simulator and backtest endpoints write nothing: `PolicyService.LoadForSimulation` only reads (no `FOR UPDATE`), there is no `Idempotency-Key`, and no `decision.*` row is created. Mutable drafts compile fresh on every request; frozen versions (non-empty checksum) are cached in `simulation/infrastructure/policy_source.go` for backtesting (`ADR 0032`).
- A draft that cannot be evaluated yet is `422 POLICY_NOT_EVALUABLE` (`simulation/application.NotEvaluableError`), not a 500 as in the Decision API. The version is compiled before the input is checked.
- The body of the simulate route is withheld from `activity.log` (`logging.BodyWithheld`). A new route that accepts applicant data must be added there, with tests (`withheld_test.go`, `decision_logging_test.go`).
- The Postman smoke run uses `demo_auditor`, so the simulate request is answered with 403 (the "write" rule in `scripts/postman/smoke-check.js`).
- Tests: `app/modules/simulation/application/simulation_service_test.go` (unit), `app/modules/policy/application/simulation_source_test.go` (read without write), `database/seeders/demo_simulation_test.go` (the demo policy, same as the resolver), `tests/feature/simulation_test.go` (HTTP, RBAC, no side effects). Limits: `docs/M4_NOTES.md`.
## Approval workflow configuration (RF-018)
- Endpoints: `GET`/`POST /api/v1/approval-workflows`, `GET /api/v1/approval-workflows/{workflow_id}`, `POST /api/v1/approval-workflows/{workflow_id}/versions`, `GET /api/v1/approval-workflow-versions/{workflow_version_id}`. Write: `workflow:manage` (only `demo_admin`). Read: `approval:read` or `workflow:manage` (`middleware.NewRequireAnyPermission`). Real examples: `docs/API_EXAMPLES.md`, section "Approval workflows".
- The module `app/modules/approval`: validation in `domain.ValidateNewWorkflow`/`ValidateNewVersion`, the use case `application.WorkflowService`, and `infrastructure` adapters (SQL repository, `CatalogProducts`, `IdentityRoles`). The approver roles and the scope vocabulary are read from identity (`identitydomain.ApproverRoles`, `ApprovalScope`); do not copy the role list into the approval module.
- The configuration is append-only: triggers reject `UPDATE`/`DELETE`, steps may be added only in the transaction that creates their version, and a version without steps fails at commit. A change is always a new version through `AddVersion` (it locks the workflow row). To empty a test database use `TRUNCATE TABLE approval.workflow_steps, approval.workflow_versions, approval.workflow_definitions`; a test that runs `TRUNCATE` on `catalog.products` must include all three (see `ProductTestSuite.SetupTest`).
- `WorkflowService.CurrentVersion(product, scope)` is the point that submit uses in RF-019; store its version id in the request, and do not reread the "current version" at action time.
- An operation that may be reached with any one of several permissions is declared in OpenAPI with `x-required-permission` plus `x-alternative-permissions`; `ContractBehaviourTestSuite` checks both for every demo role.
- `./artisan db:seed` runs `DemoWorkflowSeeder` (workflow `KTA_DEMO`/`DEFAULT` version 1, Section 11.1); an existing workflow is not touched.
- Postman: the path params `{workflow_id}` and `{workflow_version_id}` become `{{workflowId}}` and `{{workflowVersionId}}`; `scripts/postman/resolve-ids.js` fetches them from the seeded stack for the smoke run.
- Tests: `app/modules/approval/domain/workflow_test.go`, `application/workflow_service_test.go`, `infrastructure/adapters_test.go`, `app/modules/identity/domain/approval_scope_test.go`, `tests/feature/approval_workflow_test.go` (HTTP, RBAC, triggers, concurrency). Decision: `docs/adr/0019-approval-workflow-configuration.md`; limits: `docs/M4_NOTES.md`.
## Approval state machine (RF-019)
- Endpoints: `POST /api/v1/policy-versions/{version_id}/submit` (now opens an approval request), `GET /api/v1/approval-requests`, `GET /api/v1/approval-requests/{request_id}` (permission `approval:read` or `policy:submit`), `POST /api/v1/approval-requests/{request_id}/actions` (permission `approval:act`). Real examples: `docs/API_EXAMPLES.md`, section "Approval requests".
- Submit over HTTP always goes through `approval/application.RequestService.Submit` (freeze + request in one transaction). Do not add a route that calls `PolicyService.Submit` directly; only `DemoActivePolicySeeder` (a dev shortcut) may.
- The decision logic is in `approval/domain.Decide`; change the order of the checks only together with `request_test.go`. `RequestService.Act` locks the request row first; do not read the request without `forUpdate` before deciding.
- The final result changes the policy version through `PolicyService.ConcludeReview` (port `PolicyGateway`), only for the checksum that was submitted. The policy module does not import the approval module.
- Approver scope: the table `identity.user_approval_scopes`; `SeedDemoUsers` gives `demo_approver_1` `RISK_LEAD` and `demo_approver_2` `HEAD_OF_RISK` (also for old demo users). After changing a scope you do not need a new token to log in again: the principal is reread on every request.
- A test that runs `TRUNCATE` on the policy tables must put `approval.actions, approval.requests` first; `PolicyTestSuite.SetupTest` also empties the workflow tables and calls `SeedDemoWorkflow()`, because submit needs a workflow. A scope other than `DEFAULT` needs `s.ensureWorkflow(scope)`.
- Concurrency tests: `TestConcurrentApprovalsReachTheQuorumExactlyOnce`, `TestConcurrentDuplicateActionsOfOneApproverAreRecordedOnce`, `TestConcurrentSubmitsOpenOneRequest` in `tests/feature/approval_request_test.go`; run them with `-race -count=3` if you change `Act` or `Submit`.
- Postman smoke run: `GET /approval-requests/{request_id}` uses the placeholder `approvalRequestId` and is expected to return 404 (seeding does not open a request); `POST .../actions` returns 403 for the auditor.
- Decision: `docs/adr/0020-approval-state-machine.md`; limits: `docs/M4_NOTES.md`.
## Atomic publish (RF-020)
- The last approval publishes in its action's transaction: `RequestService.Act` -> `PolicyGateway.ApproveAndPublish` (`PolicyService.ConcludeReview` + `PolicyService.Publish`) -> `AuditTrail.Record` -> close the request. Do not move publish outside that transaction or into another goroutine.
- `PolicyService.Publish` (`app/modules/policy/application/publish.go`) is the only code that moves `policy.active_policy_bindings`; the dev seeder also uses it. Lock order: request, package, version, binding (`lockVersionOfPackage`), the same as `Clone`; do not lock the version before its package (deadlock, M4 review). A partial unique index guarantees one `ACTIVE` version per package: archive the old version before activating the new one.
- A version older than the active version is rejected (`ErrVersionSuperseded`); rollback = clone the old version through approval. Do not add a "reactivate" for an `ARCHIVED` version.
- Audit: the module `app/modules/audit` (`application.Recorder`, `infrastructure.EventRepository`), the append-only table `audit.events`. Event data contains only identifiers, codes, and checksums; never include applicant input. A test that counts events empties `audit.events` (already in `PolicyTestSuite.SetupTest`).
- Tests: `app/modules/policy/application/publish_test.go`, `app/modules/approval/application/request_service_test.go` (rollback when publish or audit fails), `tests/feature/publish_test.go` (flow, rollback, concurrency, decisions during publish). Run them with `-race -count=3` if you change `Publish` or `Act`.
- Decision: `docs/adr/0021-atomic-publishing.md`; limits: `docs/M4_NOTES.md`.
## Policy diff and approval review (RF-021)
- Endpoints: `GET /api/v1/policy-versions/{version_id}/diff?base_version_id=` (permission `policy:read`) and `GET /api/v1/approval-requests/{request_id}/review` (permission `approval:read` or `policy:submit`). Both only read.
- The pure diff is in `app/modules/policy/domain/diff.go` (`CompareVersions`, `Summary`); the comparison, validation report, and impact are in `app/modules/policy/application/compare.go` (`PolicyService.Compare`). A new content part in `domain.Content` must also be added to the diff, with tests in `diff_test.go`.
- Impact uses `CompilePolicy` and `RunTestCases` (the same evaluation core); do not write a second evaluation.
- Tests: `app/modules/policy/domain/diff_test.go`, `app/modules/policy/application/compare_test.go`, `tests/feature/policy_diff_test.go`. Decision: `docs/adr/0022-policy-diff-and-review.md`.
## Audit endpoints (RF-022)
- Endpoints: `GET /api/v1/audit/events` and `GET /api/v1/audit/decisions`, permission `audit:read` (only `demo_auditor`). Both only read and do not write events. Real examples: `docs/API_EXAMPLES.md`, section "Audit search".
- The approval history of one request is not a separate endpoint: `GET /audit/events?aggregate_type=APPROVAL_REQUEST&aggregate_id=<request_id>&order=asc`. `RequestService` writes `APPROVAL_REQUEST_OPENED`, `APPROVAL_ACTION_RECORDED`, and `APPROVAL_REQUEST_CLOSED` in the same transaction as the change. A new approval step must write its event through the `AuditTrail` port in that transaction; free-text comments and applicant data must not enter `data`.
- Event search: `audit/application.SearchService` (filter validation, `logging.RedactMap` over `data`) and `audit/infrastructure.EventSearch` (one SQL statement with `NULL`-able parameters; do not build SQL from input). The order is `occurred_at, seq`; the `seq` column comes from migration `20261202000001`, and migration `20261211000001` added composite indexes, keyset `?cursor=` pagination support, `audit.events_archive`, and `audit.ensure_monthly_partition`.
- Decision search belongs to the decision module (`decision/application.HistoryService`, `DecisionRepository.Search`). The audit module does not read the `decision.*` tables. The list does not read `input_snapshot`, `outcome`, or the trace; do not add them. The body of `/api/v1/audit/decisions` is withheld from `activity.log` (`logging.withheldBodyPrefixes`).
- A new filter means: validation in the service's `Validate()` (stable issue code), a parameter in OpenAPI, `./scripts/generate-postman.sh`, and tests in `tests/feature/audit_test.go`.
- A test that counts events must filter by `action` (since Phase 3, auth events, `403 ACCESS_DENIED`, user/API-client admin, product/dictionary/draft edits, workflow config, submit, and actions all write `audit.events`). A `TRUNCATE` that already includes `audit.events` does not need to change.
- Tests: `app/modules/audit/application/search_test.go`, `app/modules/decision/application/history_test.go`, `app/modules/approval/application/request_service_test.go` (approval events), `app/platform/logging/redact_map_test.go`, `tests/feature/audit_test.go` (HTTP, RBAC, approval history, filters, pagination, redaction, order). Decision: `docs/adr/0023-audit-search.md`; milestone notes: `docs/M5_NOTES.md`.

## Metrics, rate limits, and security headers (RF-023)
- `GET /metrics` (permission `metrics:read`, held by `ADMIN` and `METRICS_SCRAPER`) returns the Prometheus text format. Metrics are in `app/platform/metrics` (`metrics.Default`): add a new metric in `metrics.go`, count it in one place (the controller after commit, or a middleware), and label it only from a fixed set (module, status code, outcome). Never use an id, username, or applicant data as a label. A single metric stops at 200 label combinations.
- The request metric is counted in `ActivityLog.finish`; the decision metric in `DecisionController.Evaluate` (a failure has its own outcome and is never `REJECT`); the approval and publish metrics in `ApprovalRequestController.Act`; the cache and `sql.DBStats` pool metrics in `routes/metrics.go`. A test that asserts a counter reads the value before and after (`metrics.DecisionRequests.Value("APPROVE")`), because the registry is shared by the whole process.
- Rate limit: `middleware.NewRateLimit(limiter, key)` is placed after `authenticate` and before `NewRequirePermission` (login and refresh: `ByIP` without `authenticate`). Three limiters in `routes/limiters.go` (`Login`, `Decision`, `Analysis`), configured by `RATE_LIMIT_*` (`config/ratelimit.go`, `.env.example`): `Login` guards `/auth/login` and `/auth/refresh`; `Decision` guards `/decisions/evaluate` (plus per-`(client, product)` budgets for scoped `X-API-Key` clients); `Analysis` guards `validate`, `simulate`, `backtest`, `diff`, and `review`. A new route that compiles or evaluates a policy for one user must use `Analysis` or `Decision`. Add `429` to OpenAPI for that route.
- The test suites turn the limiters off (`tests/test_case.go`). A limit test uses `s.limitTo(routes.Limiters.X, perMinute, burst)` (`tests/feature/rate_limit_test.go`), which turns the limiter on and restores it through `T().Cleanup`. Do not call `ratelimit.SetEnabled(true)` without restoring it.
- On a live stack, the default login limit (burst 10) can be tried with consecutive wrong logins: after the burst of 10, plus the tokens refilled during the bcrypt checks (about 14 attempts at cost 12), one attempt is answered with `429` and `Retry-After`. `compose.yaml` passes through `RATE_LIMIT_ENABLED`, `LOG_FILES`, `LOG_HTTP_BODIES`, `LOG_MAX_FILE_MB`, `LOG_MAX_FILES`, `HTTP_MAX_IN_FLIGHT`, `SHUTDOWN_DRAIN_MS`, `HTTP_PROXY_HEADER`, `HTTP_TRUSTED_PROXIES`, `DOCS_ENABLED`, `DB_SSLMODE`, `DB_MAX_OPEN_CONNS`, `DB_MAX_IDLE_CONNS`, `DB_STATEMENT_TIMEOUT_MS` and `DB_IDLE_IN_TRANSACTION_TIMEOUT_MS`; `RATE_LIMIT_*_PER_MIN` and `RATE_LIMIT_*_BURST` are not passed yet, so add them to `environment` if you want to change them in the Compose stack. In Compose, `LOG_HTTP_BODIES` and `DOCS_ENABLED` default to `true` for development; the code defaults are `false`.
- The idempotency claim uses `SET LOCAL lock_timeout = 2000` (`DecisionRepository.WithLockTimeout`) and resets it with `SET LOCAL lock_timeout TO DEFAULT` once the claim returns, so the rest of the transaction keeps the normal timeout; a duplicate that waits longer is answered with `503 SERVICE_BUSY`. Do not move the claim out of the use case transaction. The test for that limit (`TestADuplicateThatWaitsTooLongAnswersServiceBusy`) holds the lock in an open transaction and takes about 2 seconds.
- Security headers are set by `SecurityHeaders` for all application responses; `middleware.SecurityHeaderValues` is the list, and a handler may replace them (Swagger UI). A new route or response does not need to set them itself.
- The permission `metrics:read` is in `identity/domain/permission.go`; `TestOnlyAdminAndMetricsScraperReadMetrics` guards that only `ADMIN` and `METRICS_SCRAPER` hold it. The Postman smoke run uses the auditor, so `/metrics` is expected to return `403` in `scripts/postman/smoke-check.js`.
- Tests: `app/platform/metrics/registry_test.go`, `app/platform/ratelimit/limiter_test.go`, `app/support/config_validator_test.go`, `app/modules/identity/domain/permission_test.go`, `tests/feature/observability_test.go`, `tests/feature/rate_limit_test.go`. Decision: `docs/adr/0024-observability-and-rate-limits.md`; notes: `docs/M5_NOTES.md`.

## Tests, e2e, and benchmarks (RF-024)
- **One command for all tests:** `./scripts/test.sh [rf-test-<name>]` creates a disposable project, runs `gofmt` (Windows CRs are removed first), `go vet`, `go test -race -timeout 25m ./...`, then repeats the concurrency tests (`--repeat N`, default 3; `--quick` skips them), and deletes the project with `down -v`. The full output is in `storage/test/`. Use it before declaring a ticket done; the manual commands in the "Isolated tests" section still apply to a single package or a single suite.
- **E2E of the whole API:** `./scripts/e2e.sh --project rf-live-<name>` (a new stack, at `127.0.0.1:3200`, deleted afterwards) or `./scripts/e2e.sh` for a stack that is already running and seeded (it changes its data; do not point it at a stack whose data you want to keep). This script replaces `m4-e2e.sh`. Add a new check to the matching M1 to M5 section with `check NAME STATUS "$(call ...)" 'text'`; one failed check stops the script. It uses the default rate limit, so two consecutive runs on the same stack within one minute can exhaust the login budget.
- **Demo:** `./scripts/demo.sh --project rf-live-<name>` runs a twelve-step story with the synthetic applicants from `scripts/demo/applications/` on a new stack (port 3300, deleted afterwards); every step is checked and the script stops with code 1 if one differs. Without `--project` the script changes the data of the stack it targets. The real output is in `docs/DEMO.md`; if the behavior changes, run the script again and paste its output into that document. Add a new fixture to the list in `tests/feature/demo_fixtures_test.go` and to `demo.sh`.
- **Stress test:** `./scripts/stress.sh` (project `rf-test-stress`, port 3400, deleted afterwards) runs eight phases: a ramp to 512 workers, 100 requests with one `Idempotency-Key`, PostgreSQL paused for 4 seconds, recovery, soak, a login storm, and fairness. It fails if there is any `500`, a connection dropped by the server, a lost or duplicated decision, or a slow recovery. `408` and `503` under overload are allowed. One phase can be run on its own: `API_URL=... DEMO_PASSWORD=... node scripts/bench/stress.js ramp`. See `docs/STRESS.md`.
- **Security check:** `./scripts/security-check.sh --project rf-live-<name>` or `API=http://127.0.0.1:3000 ./scripts/security-check.sh` (124 black-box checks; it does not change data, but it uses up your address's login budget for about one minute). See `docs/SECURITY_TESTING.md`.
- **Shutdown and healthcheck (OPS-03):** after SIGTERM, `/health/ready` answers `503 draining` and the server keeps serving for `SHUTDOWN_DRAIN_MS` (default 0). The drain state is kept in `lifecycle.Process()` and is never cleared, so a test **must not** call `Start` on the process state; use its own `lifecycle.Drain{}` like the route `tests.ReadyDrainingPath`. `/www/main healthcheck` checks `/health/live` of the running instance without booting the application.
- **If `proxy.golang.org` is unreachable** (the whole Google range 34.128.x is refused from the network, OPS-03): fill the project's module cache first with another proxy, `docker compose -p <project> --env-file .env.dev run --rm --no-deps -T -e GOPROXY=https://goproxy.io api sh -c 'go mod download && go mod verify'`, then run the script with the same project. For `image-check.sh`, set `GOPROXY=https://goproxy.io` in the shell; the script passes it on as a `--build-arg`. `go mod verify` must answer `all modules verified`: every module is checked against `go.sum`. Record the proxy used in `docs/VERIFICATION.md`.
- **Load shedding and proxy:** `HTTP_MAX_IN_FLIGHT` (default 64, 0 turns it off) answers `503 SERVICE_BUSY` above the limit; `/health/*` is excluded. A test that holds many requests at once must raise or turn off this limit, or restore it with `middleware.InFlight.SetLimit(middleware.DefaultMaxInFlight)` (see `tests/feature/in_flight_test.go`). Behind a proxy, set `HTTP_PROXY_HEADER` and `HTTP_TRUSTED_PROXIES` together; startup refuses a header without a trusted proxy.
- **If Docker cannot build the stack** (missing volume, no network): tests can run on the host with Go 1.26 and a local module cache (`GOPROXY=off GOFLAGS=-mod=mod`), PostgreSQL in a container with its own `127.0.0.1` port, and the same env as `compose.yaml` (`DB_HOST=127.0.0.1`, `HASH_BCRYPT_ROUNDS=4` for tests). Record in `docs/VERIFICATION.md` that the run was on the host; gates that need an image or the network must still be repeated in Compose.
- **Golden cases:** the ten cases of Section 12 are in `tests/feature/golden_test.go` (`TestGolden01` to `TestGolden10`). Add a new case for the demo policy there, not in a feature test file; a case that needs a specific score uses a draft with a scorecard that maps one value to one score (see `goldenBoundaryScorecard`).
- **Benchmark:** `./scripts/benchmark.sh` (engine-only with `go test -bench` and end-to-end with `scripts/bench/load.js`), results in `storage/benchmark/` and summarized in `docs/BENCHMARK.md`. Run it after changes to the request path, queries, or the cache, and add a new section in `docs/BENCHMARK.md`; do not overwrite old numbers. Put a new Go benchmark in a `*_test.go` of the measured package with the name `Benchmark...`, and one test makes sure the benchmark input really produces the named result (`TestBenchmarkApplicantsDecideAsNamed`). The load script has `--self-test` for its statistics code: `./scripts/benchmark.sh --self-test`.
- `compose.yaml` passes through the optional runtime variables listed above (`RATE_LIMIT_ENABLED`, `LOG_FILES`, `LOG_HTTP_BODIES`, `LOG_MAX_FILE_MB`, `LOG_MAX_FILES`, `HTTP_MAX_IN_FLIGHT`, `SHUTDOWN_DRAIN_MS`, `HTTP_PROXY_HEADER`, `HTTP_TRUSTED_PROXIES`, `DOCS_ENABLED`, `DB_SSLMODE`, `DB_MAX_OPEN_CONNS`, `DB_MAX_IDLE_CONNS`, `DB_STATEMENT_TIMEOUT_MS`, `DB_IDLE_IN_TRANSACTION_TIMEOUT_MS`; note `LOG_HTTP_BODIES` and `DOCS_ENABLED` default to `true` in Compose vs `false` in the application). A shell session that exports those variables affects the next `docker compose` (one `test.sh` run failed in the log tests because `LOG_FILES=false` was left in the shell); run `unset` when done.
- Do not run `docker compose run` with `nohup ... &` from a tool that kills its processes when the command returns: the container dies without a message. Run it in the foreground with `timeout`.

## CI/CD and local runs (RF-025)
- **One command before pushing:** `./scripts/ci.sh --quick` runs the core local script gates (`docs`, `contract`, `migrations`, `tests`, `e2e`, `image`, `vuln`); use `--only docs,contract` for the fast ones, and run `golangci-lint`, `./scripts/coverage.sh --min-coverage 85`, and `./scripts/security-check.sh` separately to match all 11 jobs in `.github/workflows/ci.yml`. It uses the Compose projects `rf-test-ci-<id>-...` and `rf-live-ci-<id>`, which it creates and deletes itself with `down -v` on those projects. Guide: `docs/CI.md`.
- **Thin workflow:** `.github/workflows/ci.yml` calls `golangci-lint-action` for `lint` and the scripts in `scripts/` for every other job. Write a new gate as a script (exit 0 only if it passes, tools run in containers, the Compose project comes from an argument, `down -v`), describe it in `docs/SCRIPTS.md` (the `docs` gate fails if you forget), then wire it into `ci.yml` and `scripts/ci.sh`. Check the workflow with `docker run --rm -v "$PWD:/repo:ro" -w /repo rhysd/actionlint:1.7.7` (in Git Bash on Windows use `$(pwd -W)` and `MSYS_NO_PATHCONV=1`).
- **A ticket that changes an endpoint** runs `./scripts/contract-check.sh`: lint with no warnings, the Postman collection is regenerated and compared byte for byte, and the contract tests. A new operation must have a unique lower camel case `operationId`, a unique `summary` (the Postman request name), one tag declared in `tags`, the responses `401`/`403`/`408`/`500` if it is protected, and `429` if it is rate limited (`tests/feature/api_contract_documentation_test.go`).
- **A new migration:** `./scripts/migration-check.sh` must pass. A `Down()` that does not undo `Up()` fails (every rollback step must change the schema, and no object may be left over).
- **Documentation:** `./scripts/docs-check.sh` fails if a Markdown link or a path in a code span (`scripts/...`, `docs/...`, `app/...`) points to a file that does not exist, if a new file in `scripts/` (including helpers in subfolders such as `postman/` or `bench/`) is not mentioned in `docs/SCRIPTS.md` (a data folder such as `scripts/demo/applications/` only needs to be mentioned once), or if a new guide is not listed in `docs/README.md`. A name that is mentioned on purpose because it was replaced (`m4-e2e.sh`) is in `HISTORICAL` in `scripts/check-docs.js`.
- **Vulnerabilities:** `./scripts/vuln-check.sh` fails on a `govulncheck` finding that is not in `scripts/vuln-baseline.txt`. Raise the dependency; if that is not possible, add a line with the reason. Most version bumps of indirect dependencies within their line are safe (build, vet, and all tests pass), but the OpenTelemetry family must move together: the log signal is held at v0.20.0 until a Goravel release after v1.18.1 (SEC-15; SEC-11 is done, ADR 0029). Before `go get`, run a copy of the repository in a container, not in the working tree.
- **`APP_KEY`:** the server refuses to start with status 1 without `APP_KEY` and without `.env` (`app/preflight`); Goravel itself exits with status 0. Do not move the import `_ "github.com/lathief/RiskForge/app/preflight"` in `main.go` below other packages that touch `facades`: the package initialization order (sorted by import path) is what makes it run before `github.com/lathief/RiskForge/config`.
- **Format:** `.gitattributes` forces LF for `*.go`, `go.mod`, `go.sum`, and YAML. If `gofmt -l` in an old checkout still lists many files, run `./scripts/test.sh`, which removes CRs first.
- **Persistent shell:** a command that runs `python3` on Windows (the Microsoft Store stub) hangs; use `python` or `/c/Python314/python`. Do not put a multi-line Python script in double quotes in a command; write it to a file.

## Milestone 4 validation
- Workflow configuration is now written to `audit.events` (`APPROVAL_WORKFLOW_CREATED`, `APPROVAL_WORKFLOW_VERSION_CREATED`); `NewWorkflowService` takes an `AuditTrail` (`approvalinfra.NewDatabaseAuditLog(db)`). A test that counts publish events uses `s.publishedEvents()`, not the count of all rows.
- The M4 end-to-end flow on a real stack: `./scripts/e2e.sh` (an already seeded stack at `127.0.0.1:3000`; it changes data, so use it only for disposable projects such as `rf-live-<name>`, not for an `rf-dev` you want to keep). See `docs/SCRIPTS.md`.
- Deferred review findings: `docs/BACKLOG.md`.
## Coverage
`./scripts/coverage.sh [rf-test-<name>]` measures statement coverage (unit only, then unit + integration) in a disposable Compose project and prints a Markdown table. The result is recorded in `docs/COVERAGE.md`; update that file after every ticket.

## Structured logs

The files in `storage/logs` (JSON per line): `activity.log`, `error.log`, `lifetime.log`, `query.log`. Format details: `SYSTEM_DESIGN.md` section 15.4 and `docs/adr/0004-structured-logging.md`.

```sh
# All traces of one request across the four files:
grep -h '"requestID":"<id>"' storage/logs/{activity,error,query}.log
# Slow queries:
grep '"slow":true' storage/logs/query.log
# Container lifecycle:
cat storage/logs/lifetime.log
```

Settings (env, defaults in `config/logging.go`): `LOG_PRINT` (copy to stdout), `LOG_FILES` (write the four files and switch Goravel's `stack` channel to JSON stdout when `false`; default `true`, release image `false`), `LOG_MAX_FILE_MB` (rotation size per file, default 20, 0 turns rotation off; OPS-02), `LOG_MAX_FILES` (rotated files kept per type, default 3; they are named `activity.1.log`, `activity.2.log`, and so on, `.1` being the newest; a test that reads logs must read the rotated files too), `LOG_HTTP_BODIES` (default `false` since REV-01; `compose.yaml` sets `true`; refused outside `local` and `testing`), `LOG_MAX_BODY_BYTES` (default 8192), `LOG_SLOW_QUERY_MS` (default 200).

Rules for new code:

- Errors in a controller/middleware: `logging.Default().Error(ctx.Context(), "message", err)` (or `Warn`), not `facades.Log()`, so that `requestID` and `module` are recorded.
- A new module route group gets `middleware.NewModule("<module>")`, and its repository receives `dbManager.WithModule("<module>")`.
- A body field that contains a secret must use a name that redaction recognizes (`password`, `*_token`, `secret`, `api_key`, ...). If that is not possible, add the key name in `app/platform/logging/redact.go` together with its test.
- Queries through the query builder (`Querier(ctx).Table(...)`) are not yet recorded in `query.log`; use parameterized raw SQL like the existing repositories.
- The dev container runs the binary produced by `go build` (not `go run`), so that SIGTERM from `docker compose stop` reaches the application and `lifetime.log` records `stopped`.

## Swagger UI, OpenAPI, and Postman (DX-001)

The dev container (`rf-dev`) runs the interactive documentation at `http://127.0.0.1:3000/swagger`; the raw contract is at `/openapi.yaml`. It is active only if `DOCS_ENABLED=true` and `APP_ENV` is `local`/`testing` (the Compose default). Details: `SYSTEM_DESIGN.md` 5.6 and `docs/adr/0005-swagger-ui-and-generated-postman.md`.

Required workflow for every ticket that adds, changes, or removes an endpoint:

```sh
# 1. Update api/openapi/openapi.yaml (unique operationId, security, x-required-permission, examples).
#    Every schema used by a response needs an `example`, so the generated output is deterministic.
# 2. Lint:
docker run --rm -v "$PWD/api/openapi:/spec:ro" redocly/cli:2.79.0 lint /spec/openapi.yaml
# 3. Regenerate the Postman collection, then commit api/postman/*.json:
./scripts/generate-postman.sh
# 4. Make sure there is no drift (also used by CI RF-025):
./scripts/generate-postman.sh --check
# 4b. Run the collection against a running, seeded stack (default rf-dev):
./scripts/smoke-postman.sh
# 5. Run the tests; ContractParityTestSuite compares routes, spec, and collection:
docker compose -p rf-test-<ticket> --env-file .env.dev run --rm --no-deps -e HASH_BCRYPT_ROUNDS=4 api go test ./tests/feature -run ContractParity
```

- Raise `expectedOperationCount` in `tests/feature/api_contract_test.go` when adding an endpoint.
- Do not edit `api/postman/RiskForge.postman_collection.json` by hand; always go through the generator.
- Import into Postman: the collection + `api/postman/RiskForge.local.postman_environment.json`, log in with the request "Exchange username and password...", then copy `access_token` into the variable `accessToken`.
- Update Swagger UI: `SWAGGER_UI_VERSION=<5.x> SWAGGER_UI_INTEGRITY=<sha512-...> ./scripts/update-swagger-ui.sh`, review the diff, update ADR 0005.
- Full explanation of every script (mounts, network, pinned versions): `docs/SCRIPTS.md`.

## Git workflow

One backlog ticket = one branch, created from `main`, in the format `feature/<TICKET>-short-description` (for example `feature/RF-005-data-dictionary`). Fixes use `fix/...` and documentation uses `docs/...`. A branch that depends on another branch that is not yet merged (for example `fix/M1-hardening`, which combines LOG-001, DX-001, and DOC-001) is created on top of that branch and merged in order.

## Notes

- If `go: go.mod requires go >= 1.26.11` appears, the `golang:1.26-bookworm` image on your machine is still an old version (the official image uses `GOTOOLCHAIN=local`): run `docker pull golang:1.26-bookworm`.
- `go.mod` uses Go 1.26.11 and the module path `github.com/lathief/RiskForge` (see `docs/adr/0029-go-1-26-and-module-path.md`, which supersedes ADR 0001). Application package imports are written `github.com/lathief/RiskForge/app/...`.
- On Windows, set `git config core.autocrlf` to `input` or make sure `artisan` and `scripts/*.sh` end in LF. `.gitattributes` already forces LF for those files on a fresh checkout.

## Tagging milestones and deleting merged branches (ADR 0030, decision 5)

Run by the repository owner, because it changes the shared remote. Tags first, so every milestone stays reachable by name:

```sh
git fetch --prune origin
for t in "m1 5bf6748" "m2 a3bd3fc" "m3 61e8b3d" "m4 ebb85b4" "m5 fdd3354" "ops caa6115"; do
  set -- $t; git tag -a "$1" "$2" -m "Milestone $1 merged to main"
done
git push origin m1 m2 m3 m4 m5 ops
# Only branches whose every commit is already in main; Dependabot branches are left alone.
for b in $(git branch -r --merged origin/main | sed 's#^ *origin/##' | grep -vE '^(HEAD|main)|dependabot/'); do
  git push origin --delete "$b"
done
git branch --merged main | grep -vE '^\*|^ *main$' | xargs -r git branch -d
```

`git branch -d` refuses a branch that is not merged, so the last line cannot drop unmerged work.
