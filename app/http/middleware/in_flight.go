package middleware

import (
	"strings"
	"sync/atomic"

	"github.com/goravel/framework/contracts/http"

	"github.com/lathief/RiskForge/app/http/responses"
	"github.com/lathief/RiskForge/app/platform/metrics"
)

// InFlight is the process-wide limit on requests being handled at once. The API sets it from
// HTTP_MAX_IN_FLIGHT when the routes are registered; tests change it with SetLimit.
var InFlight = newProcessGate(DefaultMaxInFlight)

// DefaultMaxInFlight is the limit when HTTP_MAX_IN_FLIGHT is not set. Throughput on the
// reference machine stops growing at about 8 to 32 concurrent requests (docs/BENCHMARK.md) and
// a request waits as long as the queue in front of it, so 64 keeps the wait of a request in the
// 3 second request timeout where an unbounded queue does not (the M5 stress test: from 128
// concurrent clients every request timed out while the server kept working on them).
const DefaultMaxInFlight = 64

// Gate counts requests in flight using lock-free atomic CAS operations and refuses a new one
// beyond its limit. The count covers the whole handler, including work that goes on after the
// driver has answered 408, so abandoned requests keep their place until they really end.
type Gate struct {
	limit         atomic.Int64 // 0 means unlimited
	inFlight      atomic.Int64
	publishMetric bool
}

// NewGate constructs an isolated gate with the given limit (0 means unlimited).
func NewGate(limit int) *Gate {
	g := &Gate{}
	g.limit.Store(int64(limit))
	return g
}

func newProcessGate(limit int) *Gate {
	g := &Gate{publishMetric: true}
	g.limit.Store(int64(limit))
	return g
}

// SetLimit changes the limit; 0 switches the gate off. Requests already in flight are not
// interrupted.
func (g *Gate) SetLimit(n int) {
	g.limit.Store(int64(n))
}

// Limit is the current limit (0 when off).
func (g *Gate) Limit() int {
	return int(g.limit.Load())
}

// InFlightNow is the number of requests being handled.
func (g *Gate) InFlightNow() int {
	return int(g.inFlight.Load())
}

// Enter takes a place without locking. It returns false when the gate is full.
func (g *Gate) Enter() bool {
	for {
		cur := g.inFlight.Load()
		if lim := g.limit.Load(); lim > 0 && cur >= lim {
			return false
		}
		if g.inFlight.CompareAndSwap(cur, cur+1) {
			if g.publishMetric {
				metrics.InFlight.Add(1)
			}
			return true
		}
	}
}

// Leave gives the place back without locking, clamping at zero.
func (g *Gate) Leave() {
	for {
		cur := g.inFlight.Load()
		if cur <= 0 {
			return
		}
		if g.inFlight.CompareAndSwap(cur, cur-1) {
			if g.publishMetric {
				metrics.InFlight.Add(-1)
			}
			return
		}
	}
}

// exemptFromGate is true for the health endpoints: an overloaded process must still answer its
// orchestrator, so that it is judged by what it reports and not restarted for being busy. The
// path is normalized like the other path rules (case and trailing slash).
func exemptFromGate(path string) bool {
	p := strings.ToLower(strings.TrimRight(path, "/"))
	return p == "/health" || strings.HasPrefix(p, "/health/")
}

// InFlightLimit refuses a request with 503 SERVICE_BUSY and Retry-After when the process already
// handles HTTP_MAX_IN_FLIGHT requests. Beyond the capacity of the process a queue only moves the
// wait from the client to the server and ends in 408 for everybody; refusing early keeps the
// requests that are accepted fast, and the client can retry. Register it after ActivityLog, so a
// refused request is still logged and counted.
type InFlightLimit struct{ gate *Gate }

// NewInFlightLimit uses the process-wide gate.
func NewInFlightLimit() *InFlightLimit { return &InFlightLimit{gate: InFlight} }

func (m *InFlightLimit) Signature() string { return "in_flight_limit" }

func (m *InFlightLimit) Handle(ctx http.Context) {
	if exemptFromGate(ctx.Request().Path()) {
		ctx.Request().Next()
		return
	}
	if !m.gate.Enter() {
		metrics.RequestsShed.Inc()
		_ = responses.ServiceBusy(ctx, "1").Abort()
		return
	}
	defer m.gate.Leave()
	ctx.Request().Next()
}
