package lifecycle

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestDrainIsSetOnceAndNeverCleared(t *testing.T) {
	var d Drain
	assert.False(t, d.Draining())
	assert.True(t, d.Since().IsZero())

	at := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	assert.True(t, d.Start(at), "the first call starts the drain")
	assert.False(t, d.Start(at.Add(time.Minute)), "later calls change nothing")
	assert.True(t, d.Draining())
	assert.True(t, d.Since().Equal(at), "the first time is kept")
}

func TestDrainIsSafeForConcurrentUse(t *testing.T) {
	var d Drain
	var wg sync.WaitGroup
	first := make(chan bool, 50)
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			first <- d.Start(time.Now())
			_ = d.Draining()
		}()
	}
	wg.Wait()
	close(first)
	n := 0
	for f := range first {
		if f {
			n++
		}
	}
	assert.Equal(t, 1, n, "exactly one caller starts the drain")
}

func TestTheRunnerDrainsBeforeTheHTTPServer(t *testing.T) {
	r := &DrainRunner{}
	assert.Less(t, r.ShutdownPriority(), 0, "the HTTP runner has priority 0; the drain must come first")
	assert.Equal(t, "riskforge:drain", r.Signature())
	assert.True(t, r.ShouldRun())
	assert.NoError(t, r.Run(), "Run returns at once and the runner stays registered")
}

func TestShutdownSetsTheFlagThenWaitsTheDelay(t *testing.T) {
	var d Drain
	var events []string
	var slept []time.Duration
	r := &DrainRunner{
		Drain: &d,
		Delay: 1500 * time.Millisecond,
		Log:   func(event, detail string) { events = append(events, event+": "+detail) },
		Sleep: func(dur time.Duration) {
			assert.True(t, d.Draining(), "readiness is already 503 while the runner waits")
			slept = append(slept, dur)
		},
	}

	assert.NoError(t, r.Shutdown())
	assert.True(t, d.Draining())
	assert.Equal(t, []time.Duration{1500 * time.Millisecond}, slept)
	assert.Equal(t, []string{"draining: readiness answers 503; the HTTP server stops in 1.5s"}, events)

	assert.NoError(t, r.Shutdown(), "a second shutdown (Restart, a second signal) does not wait again")
	assert.Len(t, slept, 1)
	assert.Len(t, events, 1)
}

func TestWithoutADelayShutdownDoesNotWait(t *testing.T) {
	var d Drain
	r := &DrainRunner{Drain: &d, Sleep: func(time.Duration) { t.Fatal("must not sleep with Delay 0") }}
	assert.NoError(t, r.Shutdown())
	assert.True(t, d.Draining(), "readiness still turns 503, for the time the server needs to stop")
}

func TestShutdownWaitsForReal(t *testing.T) {
	var d Drain
	r := &DrainRunner{Drain: &d, Delay: 50 * time.Millisecond}
	start := time.Now()
	assert.NoError(t, r.Shutdown())
	assert.GreaterOrEqual(t, time.Since(start), 50*time.Millisecond)
}

func TestDBShutdownRunnerRunsAfterHTTPServer(t *testing.T) {
	closed := false
	var events []string
	r := &DBShutdownRunner{
		Close: func() error { closed = true; return nil },
		Log:   func(event, detail string) { events = append(events, event+": "+detail) },
	}
	assert.Greater(t, r.ShutdownPriority(), 0, "must run after the HTTP runner (priority 0)")
	assert.Equal(t, "riskforge:db-shutdown", r.Signature())
	assert.True(t, r.ShouldRun())
	assert.NoError(t, r.Run())
	assert.NoError(t, r.Shutdown())
	assert.True(t, closed)
	assert.Equal(t, []string{"db_closed: database connection pool closed"}, events)
}
