# CI/CD and local run

What the pipeline checks, how to run the same checks on your machine, and what to do when one fails. The design is `SYSTEM_DESIGN.md` 16.4 and [ADR 0026](adr/0026-ci-pipeline-and-quality-gates.md). The workflow is `.github/workflows/ci.yml`; a weekly vulnerability scan runs from `.github/workflows/scheduled-scan.yml` (see the baseline section).

## The idea

Every check except `lint` (`golangci-lint` with `.golangci.yml`) is a script in `scripts/`. The workflow runs those scripts one per job, and `./scripts/ci.sh` runs the core local script gates (`docs`, `contract`, `migrations`, `tests`, `e2e`, `image`, `vuln`, plus optional `vulnimage`) one after the other; `lint`, `coverage` (`./scripts/coverage.sh --min-coverage 85`), and `security` (`./scripts/security-check.sh`) are run directly with their own commands. So there is nothing to learn about the pipeline that is not already in [SCRIPTS.md](SCRIPTS.md), and a red job is reproduced by the command written in it.

Every gate that needs a database makes its own Compose project with a new PostgreSQL, named after the run (`rf-test-ci-<run>-<gate>`, `rf-live-ci-<run>`), and removes it with `down -v` on that project only. Nothing is shared between jobs or runs, nothing is pushed or deployed, and no job has a secret or write access to the repository.

## The jobs

| Job | Command | What fails it | About |
|---|---|---|---|
| `docs` | `./scripts/docs-check.sh` (and `--self-test`, `benchmark.sh --self-test`, actionlint on the workflows) | A broken relative link or heading anchor, a `code span` that names a missing repository path, a file of `scripts/` (also in its subfolders) not named in `docs/SCRIPTS.md`, a guide not listed in `docs/README.md`, a workflow error | 1 min |
| `lint` | `golangci-lint` (`.golangci.yml` with `gosec`) | Static analysis, error-handling, or `gosec` security linter findings | 2 min |
| `contract` | `./scripts/contract-check.sh` | OpenAPI 3.1 lint error or warning; the Postman collection regenerated from scratch differs from the committed one; a route, spec, or collection mismatch; a missing or duplicate `operationId`, summary, or tag; a secured operation without `401`, `403`, `408`, `500`; a rate-limited one without `429`; a permission claim the code does not honour; then `generate-postman.sh` and `git diff --exit-code api/postman` | 6 min |
| `migrations` | `./scripts/migration-check.sh` | A migration that cannot be applied, a second `migrate` that does something, a rollback step that fails or changes nothing, objects left behind, or up-down-up giving another schema | 6 min |
| `tests` | `./scripts/test.sh --repeat 3` | `gofmt` or `go vet` findings, a failing test or a data race anywhere (unit, PostgreSQL integration, golden cases, HTTP, contract), or a failing concurrency test in three repeated runs | 30 min |
| `coverage` | `./scripts/coverage.sh --min-coverage 85` | Combined unit + integration statement coverage drops below `85%` | 8 min |
| `security` | `./scripts/security-check.sh --project rf-live-ci-<run>-sec` | Any of the black-box security probes (forged JWTs, RBAC matrix, injection, oversized bodies, CORS, headers, XFF spoofing, redaction) fails | 6 min |
| `e2e` | `./scripts/e2e.sh --project rf-live-ci-<run>` | Any of the 130 end-to-end checks on a new stack (M1 to M5), or the Postman collection run against it | 6 min |
| `image` | BuildKit cache warm + `./scripts/image-check.sh` | The distroless release image does not build, contains `/bin/sh`, `.env`, the contract, or Swagger UI, runs as root (or not numeric `USER 65532:65532`), starts with docs enabled in production, without its key, or with `DB_SSLMODE=disable` in production, cannot migrate or connect over TLS, is missing `VERSION`/`COMMIT` in the `starting` event, fails `HEALTHCHECK` (`main healthcheck`), is not ready, serves `/swagger`, lacks security headers, writes log files, does not answer `503 draining` during `SHUTDOWN_DRAIN_MS`, or does not stop cleanly | 5 min |
| `vulnerabilities` | `./scripts/vuln-check.sh` | A reachable vulnerability that is not in `scripts/vuln-baseline.txt` | 4 min |
| `vulnerabilities-image` | `./scripts/vuln-check.sh --image` | Trivy finds a fixed HIGH or CRITICAL OS package vulnerability in the release image, or cannot run | 4 min |
| `ci` | (a status job) | Any of the required jobs above did not succeed | seconds |

The jobs run in parallel. Make the status `CI passed` the required check of the protected branch: it is the one name that stays the same when a job is added, and it waits for every job, `vulnerabilities-image` included. On GitHub: Settings, Branches (or Rules), a rule for `main` that requires a pull request and the status check `CI passed`. At the merge of M5 (PR #10) `main` had no such rule yet; it is a setting of the repository owner, not of this repository's files.

## Run it on your machine

```sh
./scripts/ci.sh                       # core script gates (excludes lint, coverage, security, and default vulnimage)
./scripts/ci.sh --quick               # without the repeated concurrency run
./scripts/ci.sh --only docs,contract  # the quick ones, a few minutes
./scripts/ci.sh --skip vuln,image     # without the gates that need the network
```

The first start of each stack compiles the application and downloads the Go modules into a new volume, so the first run is the slow one. `docker`, `bash`, and `curl` are all you need; Go, Node, and PostgreSQL run in containers. On Windows use Git Bash. The summary at the end lists PASS or FAIL and the time of every gate, and the full output of each is in `storage/ci/<id>/<gate>.log`.

Before a pull request: `./scripts/ci.sh --quick` and paste its summary into the pull request (the template asks for it).

## When a job fails

| Job | First thing to look at |
|---|---|
| `docs` | The `file:line` of each problem. A renamed script or file leaves stale text; fix the text, not the checker. A name that must stay in a guide because it was renamed goes in `HISTORICAL` of `scripts/check-docs.js`. |
| `lint` | The `file:line` and linter name (including `gosec` rules) reported by `golangci-lint` under `.golangci.yml`. |
| `contract` | The lint output, or `generate-postman.sh` and `git diff api/postman`. If you changed `openapi.yaml`, run `./scripts/generate-postman.sh` and commit the collection; never edit it by hand. |
| `migrations` | The line that starts with `FAIL`. A rollback step that "changed nothing" means a `Down()` that does not undo its `Up()`. |
| `tests` | The summary names the step. The full output is the artifact `test-output` (`*.log.full`, `*.log.conc`). A data race or a timeout in `TestLoggingTestSuite` on a laptop can be caused by a huge `storage/logs` (structured logs now rotate by size since OPS-02, though Goravel's daily `goravel-YYYY-MM-DD.log` does not). |
| `coverage` | The combined total vs `--min-coverage 85` printed by `./scripts/coverage.sh`; add unit or feature tests for the under-covered package. |
| `security` | The first `FAIL` line from `scripts/security/probe.js` (token, RBAC, injection, header, CORS, XFF, or redaction check). |
| `e2e` | The first `FAIL [M#] name: got X, want Y` and the body under it, or any `FAIL` line in the Postman smoke output (`scripts/postman/smoke-check.js`). |
| `image` | The `FAIL:` line. `startup_failed` events appear in `docker logs` (stderr for the missing-key preflight, stdout for `ValidateConfig`). |
| `vulnerabilities` | The new advisory with its traces. Raise the dependency, or add the finding to `scripts/vuln-baseline.txt` with the reason and the work that removes it. |
| `vulnerabilities-image` | Either the `govulncheck` error/new advisory or Trivy's fixed HIGH/CRITICAL OS package table (exit code 10 -> 1; mirror/network error -> 2). |

## Vulnerabilities: the baseline
The first `govulncheck` scan of this repository (RF-025) found 26 reachable vulnerabilities. Raising indirect dependencies within their release line (pgx, x/text, x/net, x/crypto, grpc, brotli, compress) removed 9. The M5 validation moved to Go 1.26.11 and `x/net` v0.63.0, which removed the 13 in the standard library and `x/net`, and raised OpenTelemetry to v1.46.0, which removed one more ([ADR 0029](adr/0029-go-1-26-and-module-path.md)). The 3 left are in `scripts/vuln-baseline.txt`, each with its reason:
- All 3 are in the OpenTelemetry log signal. Their fixes need `go.opentelemetry.io/otel/log` v0.21 or later, and Goravel v1.18.1, the latest release, does not compile with that API. `&telemetry.ServiceProvider{}` has been removed from `bootstrap/providers.go` so OTel exporters cannot initialize at runtime; the 3 entries remain in static call-graph analysis only because `github.com/goravel/framework/database/db` unconditionally imports `telemetry/instrumentation/database -> telemetry`. A Goravel release after v1.18.1 removes them (BACKLOG SEC-15).

The pipeline blocks new findings and keeps these visible. Dependabot opens the pull requests (`.github/dependabot.yml`) and each goes through this pipeline.

**Interactive API Docs (GitHub Pages).** `.github/workflows/pages.yml` builds a static Redoc bundle from `api/openapi/openapi.yaml` using digest-pinned `redocly/cli:2.79.0` on pushes to `main` (and `workflow_dispatch`) and publishes it to GitHub Pages.

**Release provenance (GHCR + SBOM + Cosign).** `.github/workflows/release.yml` runs on semantic version tags (`v*.*.*`) and `workflow_dispatch`: it lowercases `$GITHUB_REPOSITORY` for OCI references, builds and pushes the distroless image to `ghcr.io/<owner>/riskforge` with BuildKit provenance, generates an SPDX JSON SBOM (`anchore/sbom-action`), uploads it as a 90-day artifact, and signs both the image digest and the SBOM attestation with keyless Cosign OIDC (`sigstore/cosign-installer`, pinned to `v4.1.4`).

**Weekly scan (OPS-05, REL-15).** `.github/workflows/scheduled-scan.yml` runs the two vulnerability jobs every Monday at 03:17 UTC, and on demand (`workflow_dispatch`), with `./scripts/vuln-check.sh --strict-baseline`. Without the flag a line of the baseline that the scan no longer finds is only printed; with it the run fails, so an upstream fix (a Goravel release that removes SEC-15) is noticed within a week and the line is deleted. It is a separate workflow so that `ci.yml` and the status `CI passed` stay as they are. A red scheduled run blocks nothing; it is a notice to the repository owner, who reruns `./scripts/vuln-check.sh --strict-baseline` locally and fixes the dependency or the baseline in a pull request.

## Known limits

- **Trivy depends on its database download** (`mirror.gcr.io`). If the mirror is down, the job fails with exit code 2 (could not run), not 1 (findings; Trivy's internal exit code 10 is mapped to 1 by `scripts/vuln-check.sh`). With the distroless runtime image (`Dockerfile`), Trivy finds zero OS packages to patch.
- **Docker Hub rate limits** apply to the base images (`golang`, `postgres`, `node`, `redocly/cli`, `rhysd/actionlint`). A fork with no registry login may be limited.
- **Several instances and TLS** are not exercised, as before (BENCHMARK.md).

## Add a gate

1. Write the check as a script in `scripts/` that exits 0 only when it passes, runs its tools in containers, uses a Compose project named from its argument, and removes it with `down -v`.
2. Describe it in [SCRIPTS.md](SCRIPTS.md) (the docs gate fails if you forget).
3. Add a job to `ci.yml` that calls it, put the job in `needs` of `ci`, and add it to the table above and to `scripts/ci.sh`.
4. Run `./scripts/ci.sh --only <gate>`, and actionlint (`docker run --rm -v "$PWD:/repo:ro" -w /repo rhysd/actionlint:1.7.7`).

## Pinning

Container base images across `Dockerfile`, `.github/workflows/ci.yml`, `.github/workflows/pages.yml`, `.github/workflows/scheduled-scan.yml`, and the Node-based tooling scripts (`scripts/*.sh`) are pinned by `@sha256:` digest (`golang:1.26-bookworm`, `golang:1.26-alpine`, `gcr.io/distroless/static-debian12`, `postgres:18`, `aquasec/trivy:0.58.1`, `rhysd/actionlint:1.7.7`, `redocly/cli:2.79.0`, `node:22-alpine`). Core GitHub Actions (`actions/checkout`, `actions/upload-artifact`, and `sigstore/cosign-installer` `v4.1.4` in `.github/workflows/release.yml`) are pinned by commit SHA and `govulncheck` to `v1.11.0`. Dependabot proposes the updates.
