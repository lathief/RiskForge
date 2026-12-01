# ADR 0005: Local Swagger UI and generated Postman Collection

- Status: Accepted
- Date: 2026-11-17
- Ticket: DX-001 (`SYSTEM_DESIGN.md` 5.6)

## Context

The HTTP API documentation must always match the implementation. `api/openapi/openapi.yaml` (OpenAPI 3.1) is the single source. Swagger UI and the Postman Collection must be derived from it, not rewritten, and must not add services or open new access in production.

## Decision

1. **Swagger UI in the same application.** `GET /swagger`, `GET /swagger/assets/{file}`, and `GET /openapi.yaml` are registered by Goravel/Fiber only if `DOCS_ENABLED=true`. Startup rejects `DOCS_ENABLED=true` when `APP_ENV` is not `local` or `testing`. The dev/agent Compose files enable it. The release image carries neither `public/swagger` nor `api/` (`.dockerignore`).
2. **Local, pinned assets.** `swagger-ui-dist` 5.35.0 (the latest 5.x when pinned, supports OpenAPI 3.1) is vendored into `public/swagger/vendor` by `scripts/update-swagger-ui.sh`. The script **compares** the sha512 of the tarball with the recorded value (`sha512-U06rpMtW9V3XPGOBeamTUSr0Z09jMX4IJuANpE/EZbAhw0G8CgwrzU4YmXkn/h0wCDNsXdGarTNNHC3sU8yVUQ==`) and stops if it differs. Only `public/swagger` is mounted. There is no CDN, so it works offline in Docker.
3. **Hardening of the docs page.** CSP `script-src 'self'` (initialization in `swagger-initializer.js`, no inline script), `frame-ancestors 'none'`, `nosniff`, `no-referrer`. Swagger UI does not accept `?url=` (`queryConfigEnabled: false`) and does not store tokens (`persistAuthorization: false`). Only three asset files are on the whitelist. The request path is never used as a file path.
4. **Postman from a single generator, locked supply chain.** `scripts/generate-postman.sh` installs `openapi-to-postmanv2` 6.3.3, `js-yaml` 4.1.0, and `newman` 6.2.3 with `npm ci` from `scripts/postman/package-lock.json` into a Docker volume (the only step with network access), using the `node:22-alpine` image pinned by digest. The conversion runs in a second container with `--network none`, a read-only root filesystem, a read-only spec and tools, and only `api/postman` writable. The repository (including `.env.dev`) is never mounted. Then `scripts/postman/normalize.js` makes the output deterministic: random ids are removed, and it sets `{{baseUrl}}`, `{{accessToken}}`, `{{productCode}}`, `{{variableCode}}`, explicit auth per request (`noauth` for `security: []`, bearer otherwise), and optional query parameters disabled. `--check` regenerates and fails if the result differs from the committed file.
5. **Parity gate in Go tests.** `tests/feature/api_contract_test.go` compares the registered Goravel routes, the OpenAPI operations, and the Postman requests as sets of `(METHOD, path)`. It checks unique `operationId`, auth matching `security`, v2.1 format, and the number of operations (8 at the M1 baseline). `tests/feature/api_behaviour_test.go` adds spec vs collection parameter names, validity of `x-required-permission`, and evidence **from the running code**: operations with `security` reject anonymous callers, and every demo role gets 403 exactly when the permission matrix does not grant it access. The docs tooling routes and `/test/*` routes are excluded explicitly.
6. **Import smoke test.** `scripts/smoke-postman.sh` runs the collection with Newman in the Compose network (`http://api:3000`) using the read-only token of `demo_auditor` (the analyst may write the dictionary since RF-005): read 200, write 403, sample login 401 (placeholder password), without changing data.

## Alternatives

- **Separate Swagger service (`swaggerapi/swagger-ui`):** adds a container, which 5.6 forbids.
- **Assets from a CDN:** does not work offline and opens a third-party dependency at runtime.
- **Hand-written collection:** it will drift from the spec.

## Consequences

- Every endpoint change must: update the spec, run `redocly lint`, run `./scripts/generate-postman.sh`, commit the result, and run the tests. The parity test fails if any of these is missed.
- Examples in the spec must be deterministic. A schema without `example` makes the converter invent random values, so `--check` fails.
- Raising the version of Swagger UI or the converter means rerunning the related script, reviewing the diff, and updating this ADR. For the converter: change `scripts/postman/package.json`, regenerate the lockfile, then `--check`. For Swagger UI: set `SWAGGER_UI_VERSION` and `SWAGGER_UI_INTEGRITY` (from `npm view swagger-ui-dist@<v> dist.integrity`).
- The parity test does not compare the request/response body schemas with the code. Body correctness is covered by HTTP tests per endpoint and by review.
