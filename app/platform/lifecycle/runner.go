package lifecycle

import (
	"fmt"
	"time"
)

// DrainRunnerPriority orders the drain before the HTTP server. Goravel shuts its runners down in
// groups by ascending priority and waits for each group before the next; the HTTP runner has no
// priority (0) and telemetry has 100 (framework v1.18.1, foundation/application.go).
const DrainRunnerPriority = -100

// DBShutdownPriority orders closing the database pool strictly after the HTTP server (0) has
// finished serving in-flight requests and before telemetry (100).
const DBShutdownPriority = 50

// DrainRunner is a Goravel runner whose only work is at shutdown: it marks the process as
// draining, so /health/ready answers 503, and then waits Delay before the next group (the HTTP
// server) stops. A load balancer that polls readiness more often than Delay stops sending new
// requests before the listener closes. Requests already accepted are finished by the HTTP
// server's own graceful shutdown afterwards.
type DrainRunner struct {
	Drain *Drain
	Delay time.Duration
	// Log records the event in lifetime.log; may be nil.
	Log func(event, detail string)
	// Sleep and Now are replaced in tests.
	Sleep func(time.Duration)
	Now   func() time.Time
}

func (r *DrainRunner) Signature() string { return "riskforge:drain" }

// ShouldRun is always true: the runner costs nothing until shutdown.
func (r *DrainRunner) ShouldRun() bool { return true }

// Run returns at once; Goravel keeps a runner that returned nil as running and calls Shutdown
// when the process receives SIGINT or SIGTERM.
func (r *DrainRunner) Run() error { return nil }

func (r *DrainRunner) ShutdownPriority() int { return DrainRunnerPriority }

// Shutdown sets the drain flag and waits for the delay.
func (r *DrainRunner) Shutdown() error {
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	sleep := time.Sleep
	if r.Sleep != nil {
		sleep = r.Sleep
	}
	if !r.Drain.Start(now()) {
		return nil
	}
	if r.Log != nil {
		r.Log("draining", fmt.Sprintf("readiness answers 503; the HTTP server stops in %s", r.Delay))
	}
	if r.Delay > 0 {
		sleep(r.Delay)
	}
	return nil
}

// DBShutdownRunner closes the database connection pool after the HTTP server stops accepting
// traffic so PostgreSQL connections terminate cleanly instead of relying on process exit.
type DBShutdownRunner struct {
	Close func() error
	Log   func(event, detail string)
}

func (r *DBShutdownRunner) Signature() string     { return "riskforge:db-shutdown" }
func (r *DBShutdownRunner) ShouldRun() bool       { return true }
func (r *DBShutdownRunner) Run() error            { return nil }
func (r *DBShutdownRunner) ShutdownPriority() int { return DBShutdownPriority }

func (r *DBShutdownRunner) Shutdown() error {
	if r.Close == nil {
		return nil
	}
	err := r.Close()
	if r.Log != nil {
		if err != nil {
			r.Log("db_close_failed", err.Error())
		} else {
			r.Log("db_closed", "database connection pool closed")
		}
	}
	return err
}
