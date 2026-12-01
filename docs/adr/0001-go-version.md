# ADR 0001: Go 1.25 as the baseline version

- Status: Superseded by [ADR 0029](0029-go-1-26-and-module-path.md) (25 November 2026, Go 1.26)
- Date: 2026-11-17

## Context

The first version of `SYSTEM_DESIGN.md` targeted Go 1.27.x (the document now uses Go 1.25.x and names 1.27.x as the initial target). The official Goravel v1.18.1 scaffold requires `go 1.25.0` in `go.mod`, and the `golang:1.27-bookworm` image was not yet available when RF-001 was done.

## Decision

Use Go 1.25 (`golang:1.25-bookworm`) as the baseline. The version is pinned through `go.mod` and the default `GO_IMAGE` in `compose.yaml`.

## Consequences

- Compatibility with Goravel v1.18.1, `goravel/fiber` v1.18.1, and `goravel/postgres` v1.18.0 is verified by build and tests.
- To move to Go 1.27, change `go.mod` and `GO_IMAGE`, then rerun all tests.
