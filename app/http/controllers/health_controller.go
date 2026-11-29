package controllers

import (
	"context"

	"github.com/goravel/framework/contracts/http"
)

// ReadinessCheck reports whether dependencies (e.g. the database) are reachable.
// It receives the request context so the check's queries carry the request ID in query.log.
type ReadinessCheck func(ctx context.Context) error

// DrainState reports whether the process has started to shut down (REL-12).
type DrainState interface {
	Draining() bool
}

type HealthController struct {
	ready ReadinessCheck
	drain DrainState
}

// NewHealthController builds the health endpoints. drain may be nil (no shutdown signal, as in
// the test route that simulates a failed dependency).
func NewHealthController(ready ReadinessCheck, drain DrainState) *HealthController {
	return &HealthController{ready: ready, drain: drain}
}

// Live reports that the process is running. It checks no dependencies, and stays 200 while the
// process drains: the process is alive and still finishing requests.
func (r *HealthController) Live(ctx http.Context) http.Response {
	return ctx.Response().Json(http.StatusOK, http.Json{"status": "ok"})
}

// Ready reports whether the service can handle traffic. It answers 503 "draining" as soon as the
// process has received SIGTERM, before any dependency check, so a load balancer stops sending
// new requests while the server finishes the ones it has. Failure details are not exposed.
func (r *HealthController) Ready(ctx http.Context) http.Response {
	if r.drain != nil && r.drain.Draining() {
		return ctx.Response().Json(http.StatusServiceUnavailable, http.Json{"status": "draining"})
	}
	if err := r.ready(ctx.Context()); err != nil {
		return ctx.Response().Json(http.StatusServiceUnavailable, http.Json{"status": "unavailable"})
	}
	return ctx.Response().Json(http.StatusOK, http.Json{"status": "ok"})
}
