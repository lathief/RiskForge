#!/usr/bin/env bash
# Builds the release image of the Dockerfile and checks what the design promises of it (RF-025,
# SYSTEM_DESIGN.md 5.5, 5.6.1, 15.1, 15.4). Nothing is pushed anywhere.
#
#   ./scripts/image-check.sh               # build riskforge-release-check:<pid> and check it
#   ./scripts/image-check.sh --keep        # keep the image afterwards (tag riskforge-release-check:local)
#
# What it proves, with a disposable PostgreSQL and a private Docker network (both removed at the end):
#   - the build works from a clean context, and the image has no .env, no api/ contract, and no
#     Swagger UI (`.dockerignore`);
#   - the process runs as a non-root user;
#   - startup refuses to run, with a failure exit status, with the docs enabled in production and
#     without its secrets (the checks of main.go), and says why without printing a secret value;
#   - `main artisan migrate` works in the image (the release has no Go toolchain);
#   - with a valid configuration the API becomes ready, `/swagger` and `/openapi.yaml` do not exist,
#     the response headers of RF-023 are set, the structured log goes to stdout and no log file is
#     written, and a stop signal ends the process with exit code 0 and a `stopped` event;
#   - the HEALTHCHECK (`main healthcheck`) reports healthy, and fails with a reason when nothing
#     listens; after SIGTERM with SHUTDOWN_DRAIN_MS readiness answers 503 while the server still
#     answers, and the process stops only after the drain (REL-12).
set -euo pipefail
cd "$(dirname "$0")/.."

KEEP=0
for arg in "$@"; do
  case "$arg" in
    --keep) KEEP=1 ;;
    -h|--help) sed -n '2,19p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "unknown argument: $arg" >&2; exit 2 ;;
  esac
done

SUFFIX="$$"
TAG="riskforge-release-check:$SUFFIX"
NET="rf-test-image-$SUFFIX"
DB="rf-test-image-db-$SUFFIX"
APP="rf-test-image-app-$SUFFIX"
POSTGRES_IMAGE="${POSTGRES_IMAGE:-postgres:18}"
export MSYS_NO_PATHCONV=1
cleanup() {
  docker rm -f "$APP" "$DB" >/dev/null 2>&1 || true
  docker network rm "$NET" >/dev/null 2>&1 || true
  if [ "$KEEP" = 1 ]; then docker tag "$TAG" riskforge-release-check:local >/dev/null 2>&1 || true; fi
  docker rmi "$TAG" >/dev/null 2>&1 || true
}
trap cleanup EXIT
fail() { echo "FAIL: $*"; exit 1; }
ok() { echo "ok   $*"; }
rand() { head -c 256 /dev/urandom | od -An -tx1 | tr -d ' \n' | head -c "$1" || true; }

APP_KEY="$(rand 32)" JWT_SECRET="$(rand 64)" DB_PASSWORD="$(rand 24)"
# Every value the image needs; a secret is passed by name so it never appears in a command line.
export APP_KEY JWT_SECRET DB_PASSWORD
env_args=(-e APP_KEY -e JWT_SECRET -e DB_PASSWORD -e APP_ENV=production -e APP_HOST=0.0.0.0 -e APP_PORT=3000
  -e DB_CONNECTION=postgres -e "DB_HOST=$DB" -e DB_PORT=5432 -e DB_DATABASE=riskforge -e DB_USERNAME=riskforge)

echo "== build =="
# GOPROXY from the environment reaches the build only when it is set (see the Dockerfile).
# The build identity (ARC-11): a fixed test value, so the check below knows what to expect.
BUILD_VERSION="check-$SUFFIX" BUILD_COMMIT="0123456789ab"
docker build -q ${GOPROXY:+--build-arg "GOPROXY=$GOPROXY"} --build-arg "VERSION=$BUILD_VERSION" \
  --build-arg "COMMIT=$BUILD_COMMIT" -t "$TAG" . >/dev/null || fail "docker build"
size=$(docker image inspect "$TAG" --format '{{.Size}}')
ok "the image builds from a clean context ($((size / 1024 / 1024)) MiB)"

echo "== contents and user =="
configured=$(docker image inspect "$TAG" --format '{{.Config.User}}')
[[ "$configured" =~ ^[1-9][0-9]*(:[0-9]+)?$ ]] || fail "USER is not numeric ($configured): runAsNonRoot cannot verify a name"
ok "USER is numeric ($configured), so runAsNonRoot can verify it"
if docker run --rm --entrypoint /bin/sh "$TAG" -c 'exit 0' >/dev/null 2>&1; then
  fail "the distroless release image unexpectedly contains /bin/sh"
fi
ok "the runtime image is distroless (no /bin/sh)"
cid=$(docker create "$TAG")
listing=$(docker export "$cid" | tar -tf - | sed 's|^\./||' | grep -E '^www/' || true)
docker rm -f "$cid" >/dev/null
for forbidden in www/.env www/api www/public/swagger www/go.mod; do
  grep -qx "$forbidden" <<< "$listing" && fail "the image contains $forbidden"
done
grep -qx "www/main" <<< "$listing" || fail "the image has no /www/main"
ok "no .env, no api/ contract, no Swagger UI, no source in the image"

echo "== startup guards =="
status=0; out=$(docker run --rm "${env_args[@]}" -e DOCS_ENABLED=true "$TAG" 2>&1) || status=$?
[ "$status" != 0 ] || fail "DOCS_ENABLED=true in production exited with status 0"
echo "$out" | grep -q "startup_failed" || fail "DOCS_ENABLED=true in production was not refused: $(echo "$out" | head -3)"
echo "$out" | grep -q "DOCS_ENABLED" || fail "the refusal does not name the setting"
ok "the docs cannot be enabled in production, and the log says which setting"
status=0; out=$(docker run --rm -e APP_ENV=production -e DB_HOST=db "$TAG" 2>&1) || status=$?
[ "$status" != 0 ] || fail "a missing APP_KEY exited with status 0 (Goravel does that on its own; main.go must refuse)"
echo "$out" | grep -q "startup_failed" || fail "a missing APP_KEY was not refused with startup_failed: $out"
ok "a missing APP_KEY is refused with a failure status"
status=0; out=$(docker run --rm -e APP_ENV=production -e APP_KEY="$APP_KEY" -e DB_HOST=db "$TAG" 2>&1) || status=$?
[ "$status" != 0 ] || fail "a missing JWT secret and database settings exited with status 0"
echo "$out" | grep -q "startup_failed" || fail "an incomplete configuration was not refused: $out"
ok "an incomplete configuration is refused with a failure status"
status=0; out=$(docker run --rm "${env_args[@]}" -e DB_SSLMODE=disable "$TAG" 2>&1) || status=$?
[ "$status" != 0 ] || fail "DB_SSLMODE=disable in production exited with status 0"
echo "$out" | grep -q "DB_SSLMODE" || fail "an unencrypted database connection in production was not refused: $(echo "$out" | head -3)"
ok "production refuses a database connection that can be unencrypted, and the log says which setting"
if echo "$out$(docker run --rm "${env_args[@]}" -e DOCS_ENABLED=true "$TAG" 2>&1 || true)" | grep -qF -e "$APP_KEY" -e "$JWT_SECRET" -e "$DB_PASSWORD"; then
  fail "a secret value was printed"
fi
ok "no secret value appears in the output"

echo "== database and migrations =="
docker network create "$NET" >/dev/null
# A production image defaults to sslmode=require (SEC-19), so the database must speak TLS. A
# throwaway self-signed certificate is enough, because require encrypts but does not verify.
docker run -d --name "$DB" --network "$NET" -e POSTGRES_DB=riskforge -e POSTGRES_USER=riskforge -e DB_PASSWORD \
  -e POSTGRES_PASSWORD="$DB_PASSWORD" --entrypoint sh "$POSTGRES_IMAGE" -c \
  'openssl req -new -x509 -nodes -days 1 -subj /CN=db -keyout /tmp/server.key -out /tmp/server.crt 2>/dev/null \
   && chown postgres:postgres /tmp/server.key /tmp/server.crt && chmod 600 /tmp/server.key \
   && exec docker-entrypoint.sh postgres -c ssl=on -c ssl_cert_file=/tmp/server.crt -c ssl_key_file=/tmp/server.key' >/dev/null
for _ in $(seq 1 40); do
  docker exec "$DB" pg_isready -q -U riskforge -d riskforge >/dev/null 2>&1 && break
  sleep 2
done
docker exec "$DB" pg_isready -q -U riskforge -d riskforge >/dev/null || fail "the database did not start"
out=$(docker run --rm --network "$NET" "${env_args[@]}" "$TAG" artisan migrate 2>&1) || { echo "$out" | tail -5; fail "artisan migrate in the image"; }
echo "$out" | grep -q "Migration success" || { echo "$out" | tail -5; fail "migrate did not report success"; }
ok "the release binary runs the migrations ($(echo "$out" | grep -c 'Running: ') applied)"

echo "== running API =="
docker run -d --name "$APP" --network "$NET" -p 127.0.0.1::3000 "${env_args[@]}" "$TAG" >/dev/null
APP_PORT_HOST=$(docker port "$APP" 3000/tcp | head -1 | awk -F: '{print $NF}' | tr -d '\r')
[ -n "$APP_PORT_HOST" ] || fail "could not determine mapped host port for $APP"
ready=0
for _ in $(seq 1 30); do
  if curl -fsS "http://127.0.0.1:${APP_PORT_HOST}/health/ready" 2>/dev/null | grep -q '"status":"ok"'; then ready=1; break; fi
  sleep 1
done
[ "$ready" = 1 ] || { docker logs "$APP" 2>&1 | tail -5; fail "the API did not become ready"; }
ok "/health/ready answers ok against the database"
tls=$(docker exec "$DB" psql -U riskforge -d riskforge -Atc "SELECT count(*) FROM pg_stat_ssl s JOIN pg_stat_activity a ON a.pid = s.pid WHERE s.ssl AND a.client_addr IS NOT NULL" 2>/dev/null || echo 0)
[ "${tls:-0}" -gt 0 ] || fail "the API did not connect to the database over TLS"
ok "the API connects to the database over TLS ($tls connections)"
get() { curl -sS -i "http://127.0.0.1:${APP_PORT_HOST}$1" 2>&1 || true; }
get /swagger | grep -q "404" || fail "/swagger exists in the release image"
get /openapi.yaml | grep -q "404" || fail "/openapi.yaml exists in the release image"
ok "/swagger and /openapi.yaml are not served"
headers=$(get /health/live)
for h in "Cache-Control: no-store" "X-Content-Type-Options: nosniff" "X-Frame-Options: DENY" "X-Request-Id:"; do
  echo "$headers" | grep -qi "$h" || fail "missing response header: $h"
done
ok "the security headers and the request id are set"
get /metrics | grep -q "401" || fail "/metrics is open"
ok "/metrics needs a token"
# Capture docker logs into a variable and search via here-string instead of piping into `grep -q`:
# under `set -o pipefail`, `grep -q` exits on the first matching line and closes the pipe while
# `docker logs` is still streaming later lines, causing SIGPIPE (exit 141) and a false failure.
logs=$(docker logs "$APP" 2>&1)
grep -q '"event":"starting"' <<< "$logs" || fail "no structured lifetime event on stdout"
starting=$(grep -m1 '"event":"starting"' <<< "$logs" || true)
grep -q "version=$BUILD_VERSION commit=$BUILD_COMMIT" <<< "$starting" \
  || fail "the starting event does not carry the build identity: $starting"
ok "the starting event names the version and commit given to the build"
grep -q '"requestID"' <<< "$logs" || fail "no structured activity entry on stdout"
diff_logs=$(docker diff "$APP" 2>/dev/null | grep '/www/storage/logs/' || true)
[ -z "$diff_logs" ] || fail "the release image wrote log files: $diff_logs"
ok "the structured and framework logs go to stdout and no log file is written"

echo "== healthcheck =="
health=""
for _ in $(seq 1 40); do
  health=$(docker inspect "$APP" --format '{{if .State.Health}}{{.State.Health.Status}}{{end}}')
  [ "$health" = healthy ] && break
  sleep 1
done
[ "$health" = healthy ] || fail "the HEALTHCHECK did not report healthy (status: ${health:-none})"
ok "the image declares a HEALTHCHECK and the binary's own probe reports healthy"
status=0; docker exec "$APP" /www/main healthcheck >/dev/null 2>&1 || status=$?
[ "$status" = 0 ] || fail "main healthcheck exited with $status against a live instance"
status=0; out=$(docker exec -e APP_PORT=3999 "$APP" /www/main healthcheck 2>&1) || status=$?
[ "$status" != 0 ] || fail "main healthcheck exited 0 with nothing listening on the port"
echo "$out" | grep -q "^healthcheck:" || fail "the failed probe does not say why: $out"
ok "main healthcheck fails with a reason when nothing answers"

echo "== graceful stop =="
docker stop -t 15 "$APP" >/dev/null
code=$(docker inspect "$APP" --format '{{.State.ExitCode}}')
[ "$code" = "0" ] || fail "the API exited with code $code after SIGTERM"
logs=$(docker logs "$APP" 2>&1)
grep -q '"event":"stopped"' <<< "$logs" || fail "no stopped event after SIGTERM"
grep -q '"event":"draining"' <<< "$logs" || fail "no draining event after SIGTERM"
ok "SIGTERM ends the process with exit code 0, a draining and a stopped event"

echo "== drain before stop (SHUTDOWN_DRAIN_MS) =="
docker rm -f "$APP" >/dev/null
docker run -d --name "$APP" --network "$NET" -p 127.0.0.1::3000 "${env_args[@]}" -e SHUTDOWN_DRAIN_MS=5000 "$TAG" >/dev/null
APP_PORT_HOST=$(docker port "$APP" 3000/tcp | head -1 | awk -F: '{print $NF}' | tr -d '\r')
ready=0
for _ in $(seq 1 30); do
  if curl -fsS "http://127.0.0.1:${APP_PORT_HOST}/health/ready" 2>/dev/null | grep -q '"status":"ok"'; then ready=1; break; fi
  sleep 1
done
[ "$ready" = 1 ] || { docker logs "$APP" 2>&1 | tail -5; fail "the second API did not become ready"; }
start=$(date +%s)
docker kill -s TERM "$APP" >/dev/null
sleep 1
during_ready=$(get /health/ready)
during_live=$(get /health/live)
echo "$during_ready" | grep -q "HTTP/1.1 503" || fail "readiness was not 503 while draining: $(echo "$during_ready" | head -3)"
echo "$during_live" | grep -q "HTTP/1.1 200" || fail "the server stopped accepting requests during the drain"
ok "after SIGTERM readiness answers 503 and the server still answers requests"
for _ in $(seq 1 20); do
  [ "$(docker inspect "$APP" --format '{{.State.Running}}')" = false ] && break
  sleep 1
done
elapsed=$(( $(date +%s) - start ))
[ "$(docker inspect "$APP" --format '{{.State.Running}}')" = false ] || fail "the API did not stop after the drain"
code=$(docker inspect "$APP" --format '{{.State.ExitCode}}')
[ "$code" = "0" ] || fail "the API exited with code $code after the drain"
[ "$elapsed" -ge 5 ] || fail "the API stopped after ${elapsed}s, before the 5 s drain"
logs=$(docker logs "$APP" 2>&1)
grep -q '"event":"stopped"' <<< "$logs" || fail "no stopped event after the drain"
ok "the process waits the drain (${elapsed}s for 5 s), then stops with exit code 0"

echo
echo "image check: ok"
