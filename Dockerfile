# Release image. Configuration comes from environment variables at runtime; no .env is baked in.
# Base images are pinned by digest; refresh them deliberately (docker pull + inspect RepoDigests).
FROM golang:1.26-alpine@sha256:ecb67f987aa1a57794c91d19ade7ae0209f2f0f5496aaef9e6ae85ddf92d02ab AS builder
ENV CGO_ENABLED=0
# Go's default module proxy. A network that cannot reach it may pass another one
# (docker build --build-arg GOPROXY=...); every module is still checked against go.sum.
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The build identity (ARC-11), shown in the `starting` event. It is passed in, not read from git:
# the build context has no .git (.dockerignore), and on a CI runner .git belongs to another user.
# A value outside [0-9A-Za-z._+-] is logged as "invalid" (app/support/build_info.go).
ARG VERSION=dev
ARG COMMIT=unknown
RUN go build -trimpath \
    -ldflags "-s -w -X github.com/lathief/RiskForge/app/support.Version=${VERSION} -X github.com/lathief/RiskForge/app/support.Commit=${COMMIT}" \
    -o main .

FROM alpine:3.22@sha256:49340b346798875b5592e5d420241f2f9cfba5f47e62ebb1446a1b34734e898f
# OS security fixes ahead of the pinned base image (OPS-06 / CVE-2026-140044):
# - OpenSSL CVE-2026-124709 (HIGH, QUIC stream memory leak): fixed in 3.5.9-r2.
# - BusyBox CVE-2026-140044 (HIGH, HTTP daemon document root disclosure): fixed in 1.37.0-r21
#   (covers busybox, busybox-binsh, and ssl_client).
# The Go binary does not link OpenSSL or run BusyBox httpd, but Trivy scans the base OS packages.
# The minimum versions make the build fail rather than ship old packages if the repository lacks
# the fix. Delete entries once the pinned base image ships those versions or later.
RUN apk add --no-cache \
    'libcrypto3>=3.5.9-r2' \
    'libssl3>=3.5.9-r2' \
    'busybox>=1.37.0-r21' \
    'busybox-binsh>=1.37.0-r21' \
    'ssl_client>=1.37.0-r21'
# A fixed numeric uid and gid (ARC-11), so a platform that checks runAsNonRoot can verify that the
# image does not run as root without resolving a user name.
RUN addgroup -S -g 10001 app && adduser -S -u 10001 -G app app
WORKDIR /www
COPY --from=builder /build/main /www/
COPY --from=builder /build/public/ /www/public/
# Goravel's own framework log (goravel-YYYY-MM-DD.log, daily) is written to storage/logs, so
# the directory must be writable by the non-root user.
RUN mkdir -p /www/storage/logs && chown -R app:app /www/storage
# RiskForge's structured logs go to stdout only (`docker logs`): the activity/error/lifetime/
# query files are not written (they are rotated since OPS-02, but a container should log to stdout
# and leave retention to the platform), and request/response bodies are not logged.
ENV LOG_PRINT=true \
    LOG_FILES=false \
    LOG_HTTP_BODIES=false
USER 10001:10001
EXPOSE 3000
# The binary probes its own /health/live (REL-12); the image has no curl. Liveness, not readiness:
# a draining instance or one whose database is down is still a running process. start-period
# covers the boot; the probe itself gives up after 2 s.
HEALTHCHECK --interval=10s --timeout=3s --start-period=15s --retries=3 CMD ["/www/main", "healthcheck"]
ENTRYPOINT ["/www/main"]
