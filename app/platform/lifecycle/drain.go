// Package lifecycle holds the process state that the health endpoints report during shutdown
// (REL-12). It is framework-agnostic: the Goravel runner that drives it lives in runner.go.
package lifecycle

import (
	"sync/atomic"
	"time"
)

// Drain records that the process has started to stop. Once set it is never cleared: a process
// that is shutting down does not become ready again.
type Drain struct {
	draining atomic.Bool
	since    atomic.Int64 // unix nanoseconds of Start; 0 before
}

// Start marks the process as draining. It reports whether this call was the first.
func (d *Drain) Start(now time.Time) bool {
	if !d.draining.CompareAndSwap(false, true) {
		return false
	}
	d.since.Store(now.UnixNano())
	return true
}

// Draining reports whether Start has been called.
func (d *Drain) Draining() bool { return d.draining.Load() }

// Since returns when Start was first called, or the zero time.
func (d *Drain) Since() time.Time {
	n := d.since.Load()
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n)
}

var process Drain

// Process returns the drain state of this process. The health controller reads it and the
// shutdown runner sets it; nothing else should.
func Process() *Drain { return &process }
