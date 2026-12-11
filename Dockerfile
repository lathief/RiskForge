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

FROM gcr.io/distroless/static-debian12@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
WORKDIR /www
COPY --from=builder /build/main /www/main
COPY --from=builder /build/public/ /www/public/
# RiskForge's structured logs and Goravel's framework logs both stream JSON to stdout only
# (`docker logs`) when LOG_FILES=false: no shell, no package manager, and no writable log dir.
ENV LOG_PRINT=true \
    LOG_FILES=false \
    LOG_HTTP_BODIES=false
# Explicit numeric uid:gid matching distroless nonroot so runAsNonRoot verifies it without name lookup.
USER 65532:65532
EXPOSE 3000
# The binary probes its own /health/live (REL-12); the image has no shell or curl. Liveness, not
# readiness: a draining instance or one whose database is down is still a running process.
HEALTHCHECK --interval=10s --timeout=3s --start-period=15s --retries=3 CMD ["/www/main", "healthcheck"]
ENTRYPOINT ["/www/main"]
