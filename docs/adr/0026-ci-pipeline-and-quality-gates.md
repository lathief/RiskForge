# ADR 0026: CI pipeline, script-based quality gates, and vulnerability baseline

- Status: Accepted
- Date: 2026-11-24
- Ticket: RF-025 (`SYSTEM_DESIGN.md` section 5.6.3, 16.2, 16.4, 17.1)

## Context

Section 5.6.3 requires CI to reject API documentation drift (OpenAPI 3.1 lint, the Postman collection regenerated from scratch and compared byte by byte, `(method, path)` parity, operationId coverage). Section 17.1 defers `govulncheck` to CI. RF-025 asks for GitHub Actions, a build and HTTP tests for Goravel/Fiber, a release image build, a Compose runbook, and Artisan migration checks, with a unique project namespace and a throwaway test database. Up to RF-024 all of these checks were run by hand: `test.sh`, `e2e.sh`, `generate-postman.sh --check`, and the lint commands. The backlog lists SEC-08 (no vulnerability scanning), TST-02 (gofmt and CRLF), M4-TOOL-01 (e2e and smoke are not in CI), and M4-TOOL-03 (no `migrate:rollback` test).

## Decision

1. **Thin workflow, thick scripts.** Each job in `.github/workflows/ci.yml` calls one script in `scripts/`. `scripts/ci.sh` calls the same scripts in order on a developer machine. There is no logic in the YAML. A CI failure is reproduced with one command, and the scripts can be used by another CI system.
2. **Gates.** `docs` (links and paths in Markdown, the list of scripts and guides), `contract` (lint without warnings, the Postman collection regenerated and compared byte by byte, contract tests, then `git diff --exit-code api/postman`), `migrations` (up, down one step per migration, up again, reset, up, compared through a schema fingerprint), `tests` (`test.sh`: gofmt, vet, `-race`, repeated concurrency tests), `e2e` (a new stack, 130 checks, the Postman collection), `image` (build and check the release image), and `vulnerabilities`. One status job `CI passed` is the required check of the protected branch, so adding a job does not change the branch configuration.
3. **Unique, throwaway namespace.** Each job creates a Compose project from the run id (`rf-test-ci-<run>-<job>`, `rf-live-ci-<run>`) with a new PostgreSQL and removes it with `down -v` for that project only. There is no shared volume, network, or database between jobs. There is no module cache between runs (a few minutes slower, but each run is independent).
4. **Least privilege.** `permissions: contents: read`, no secrets, and no job that writes to the repository, a registry, or an environment. Third-party actions are pinned to a commit SHA with the tag in a comment. Container images are pinned to a version or digest. `govulncheck` is pinned to a version. Dependabot (gomod grouped, github-actions, docker) proposes updates that go through the same pipeline.
5. **Vulnerabilities: a baseline, not a false green light.** The first scan found 26 reachable vulnerabilities. Raising indirect dependencies within their release line removed 9 (pgx, x/text, x/net, x/crypto, grpc, brotli, compress; build, vet, and all tests pass). The remaining 17 cannot be removed without a decision: 13 are in the Go standard library (5 of them also in `x/net`) whose fix exists only in Go 1.26.x (the 1.25 line pinned by ADR 0001 has no fix), and 4 are in OpenTelemetry, whose fixed version changes the log API used by Goravel v1.18.1 (the build fails, this was tried). `scripts/vuln-baseline.txt` records every ID with a reason. The pipeline fails on **new** findings and reports baseline lines that are no longer found. Moving the toolchain to Go 1.26 and upgrading Goravel are separate decisions (SEC-11). **Update (M5 validation):** decided in ADR 0029. Only 3 findings remain in the baseline (SEC-15).
6. **Image scanning does not block at first.** Trivy scans the OS packages of the image from a tar file (without mounting the Docker socket, following the prohibition in Section 0). This step was written without being able to run it (the Trivy database is not reachable from the development environment), so its job is `continue-on-error` until it passes once in CI. Exit code `10` separates findings from a failure to run. **Update (M5 validation):** this job passed on GitHub in PR #10, then `continue-on-error` was removed and the job was added to the `needs` of `CI passed`.
7. **The release image is only built and checked, not published.** The registry, credentials, and tag policy are not decided yet. `image-check.sh` proves the image can be released (no `.env`, contract, or Swagger UI; non-root; refuses to start with a wrong configuration and a failure status; migrations with its own binary; headers and logs to stdout; stops cleanly on SIGTERM). There is no CD job.
8. **API documentation coverage is widened.** The contract tests now also check a unique `operationId` in lower camel case, unique summaries, one declared tag per operation, request names and folders in the collection equal to the spec summary and tag, the responses `401`, `403`, `408`, `500` on protected operations, and `429` on limited operations. The `operationId` `me` is renamed `getCurrentUser` (OpenAPI 0.20.1).
9. **A production fix found by the image check.** Goravel exits with status 0 when `APP_KEY` is missing, so a container without a key looks like it finished normally. The package `app/preflight` (imported by main for its init effect, which is ordered before `goravel/config`) now refuses to start with status 1 and one JSON line on stderr. `artisan` commands are excluded because `key:generate` runs before the key exists.
10. **File format.** `.gitattributes` forces LF for `*.go`, `go.mod`, `go.sum`, and YAML (TST-02).

## Rejected alternatives

| Alternative | Reason rejected |
|---|---|
| Logic directly in the YAML (many long `run:` blocks, tool-specific actions) | It cannot be run locally, it ties the project to one CI provider, and it duplicates existing scripts. |
| One big sequential job | Slower, and one failure hides the others. Parallel jobs report all failures at once. |
| `govulncheck` without a baseline (fail on anything) | CI would be red from day one because of 17 findings that need a toolchain decision. The team learns to ignore red. |
| A baseline as `continue-on-error` for the whole job | New findings would pass unseen. |
| Force an upgrade to Go 1.26 and the latest Goravel in this ticket | It changes the toolchain, the framework, and ADR 0001 without approval, with behavior risk in every module. |
| Raise only part of the OpenTelemetry family | Tried: the build fails because the log API changed. |
| Go module cache across runs | It adds shared state and a risk of stale packages. The time saved is not worth it. |
| A job that publishes the image to GHCR | The registry and credentials are not decided. Code that cannot be tested here must not hold write access. |
| Test `preflight` by building a binary in a Go test | It adds minutes to every `go test`. `image-check.sh` tests that behavior on the same image that is released, and the logic is unit tested (`AppKeyMissing`). |

## Consequences

- The pipeline takes about 30 minutes (job `tests`), in parallel with the others. The cost in CI minutes is real. The `tests/feature` tests take about 12 minutes with `-race`.
- The workflow had not run on GitHub yet (only actionlint and its scripts were run here). Environment differences (ownership of bind-mounted files on Linux, Docker Hub limits) may show up only on the first run. **Update (M5 validation):** the workflow ran on GitHub in PR #10. Two environment differences were found and fixed (`cap_add: DAC_OVERRIDE`, `-buildvcs=false`). Run 45596210311 passed all jobs.
- The vulnerability baseline is visible debt. Each dependency upgrade can remove its lines, and the script tells you. Until SEC-11 is decided, 17 reachable vulnerabilities (mostly in the HTTP/2 path and in client code that the fasthttp server does not use) stay in the image. **Update (M5 validation):** SEC-11 was decided (ADR 0029). 3 OpenTelemetry log signal vulnerabilities remain (SEC-15).
- The stricter contract tests can fail for a new operation that forgot to document `401`, `403`, `408`, `500`, or `429`. This is intended.
- Dependabot will open pull requests for indirect Goravel dependencies that can fail to build if their family does not move together. They are grouped to reduce this case.
