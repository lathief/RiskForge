# ADR 0029: Go 1.26, module path `github.com/lathief/RiskForge`, and OpenTelemetry 1.46

- Status: Accepted
- Date: 2026-11-25
- Ticket: Milestone 5 validation, BACKLOG SEC-11 (High). It supersedes ADR 0001.

## Context

`govulncheck` found 17 reachable vulnerabilities (SEC-11, High): 13 in the Go standard library and `golang.org/x/net` whose fix exists only in Go 1.26.x, and 4 in OpenTelemetry. ADR 0001 uses Go 1.25 because the Goravel v1.18.1 scaffold requires it. Go 1.26.11 is now available (`golang:1.26-bookworm`, `golang:1.26-alpine`), and Goravel v1.18.1 is still the latest release.

The module path is still `goravel`, the default name of the scaffold. That name is not a path that can be imported from outside, it does not point to the repository, and it appears in every import of an application package.

## Decision

1. **Go 1.26.** `go.mod` uses `go 1.26.11` (the first version that contains all reported standard library fixes, including GO-2026-6859). The dev and CI image is `golang:1.26-bookworm`, and the release image builder is `golang:1.26-alpine`, pinned by digest. `golang.org/x/net` goes up to v0.63.0 (needs Go 1.26). Indirect dependencies that moved up because of `go get` are recorded in `go.mod`.
2. **OpenTelemetry v1.46.0 for the trace and metric signals, the log signal stays at v0.20.0.** Goravel v1.18.1 (`telemetry/instrumentation/log`) cannot compile with `go.opentelemetry.io/otel/log` v0.21 or later (`undefined: otellog.Value`), and otel v1.47 requires log v1.47. v1.46.0 with log v0.20.0 compiles, passes all tests, and removes GO-2026-6505. Three log signal vulnerabilities (GO-2026-6508, GO-2026-6615, GO-2026-6974) stay in `scripts/vuln-baseline.txt` and are tracked as SEC-15. The telemetry exporter is not enabled.
3. **Module path `github.com/lathief/RiskForge`**, the same as the repository. All imports of application packages change from `goravel/...` to `github.com/lathief/RiskForge/...`. Framework packages (`github.com/goravel/...`) do not change. The init order that `app/preflight` relies on stays correct because `.../app/preflight` still sorts before `.../config`.

## Rejected alternatives

| Alternative | Reason rejected |
|---|---|
| Stay on Go 1.25 with a baseline | 13 standard library vulnerabilities (HTTP/2, TLS, x509, MIME) would stay with no fix in the 1.25 line. |
| Goravel from a development branch (pseudo-version) | An unreleased framework would become the foundation of the whole application. Undocumented changes are riskier than three vulnerabilities in an exporter that is not active. |
| Fork or `replace` the Goravel telemetry packages | Permanent maintenance debt for a feature that is not used. |
| Remove the telemetry provider | `framework/log`, `database/db`, and `http/client` import the telemetry packages, so the code stays linked and is still reported. |

## Consequences

- `scripts/vuln-baseline.txt` goes down from 17 to 3 lines. Those lines are removed when Goravel releases a version that uses otel 1.47 (its development branch already does).
- Dependabot proposes only patch releases of `golang` (1.26.x) for `Dockerfile` and `compose.yaml`. A new minor or major version (for example 1.27) is a ticket with an ADR, because it must change together in `go.mod`, `compose.yaml`, `Dockerfile`, and `scripts/vuln-check.sh` (BACKLOG SEC-16). Dependabot PR #12 (`golang` 1.27-alpine for `Dockerfile` only) conflicts with this decision.
- Developers who run Go on the host need Go 1.26.11 or `GOTOOLCHAIN=auto` (the toolchain is downloaded automatically).
- `scripts/coverage.sh` prints package paths relative to the module, so the table in `docs/COVERAGE.md` does not depend on the module name.
- Output recorded before this change (for example in `docs/BENCHMARK.md`) still mentions `goravel/...` packages. It is a record of an old run, not a command.
