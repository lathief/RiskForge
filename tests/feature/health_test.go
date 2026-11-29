package feature

import (
	"os"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/lathief/RiskForge/app/platform/lifecycle"
	"github.com/lathief/RiskForge/tests"
)

type HealthTestSuite struct {
	suite.Suite
	tests.TestCase
}

func TestHealthTestSuite(t *testing.T) {
	suite.Run(t, new(HealthTestSuite))
}

func (s *HealthTestSuite) TestLive() {
	resp, err := s.Http(s.T()).Get("/health/live")
	s.Require().NoError(err)
	resp.AssertOk().AssertJson(map[string]any{"status": "ok"})
}

func (s *HealthTestSuite) TestReady() {
	if os.Getenv("DB_HOST") == "" {
		s.T().Skip("DB_HOST not set; run inside the Compose test project")
	}
	resp, err := s.Http(s.T()).Get("/health/ready")
	s.Require().NoError(err)
	resp.AssertOk().AssertJson(map[string]any{"status": "ok"})
}

func (s *HealthTestSuite) TestGeneratesRequestID() {
	resp, err := s.Http(s.T()).Get("/health/live")
	s.Require().NoError(err)
	s.Regexp(`^[0-9a-f]{32}$`, resp.Headers().Get("X-Request-ID"))
}

func (s *HealthTestSuite) TestKeepsValidRequestID() {
	resp, err := s.Http(s.T()).WithHeader("X-Request-ID", "client-id-12345").Get("/health/live")
	s.Require().NoError(err)
	resp.AssertHeader("X-Request-ID", "client-id-12345")
}

func (s *HealthTestSuite) TestReplacesUnsafeRequestID() {
	resp, err := s.Http(s.T()).WithHeader("X-Request-ID", "bad id\twith spaces").Get("/health/live")
	s.Require().NoError(err)
	s.Regexp(`^[0-9a-f]{32}$`, resp.Headers().Get("X-Request-ID"))
}

func (s *HealthTestSuite) TestReadyReturns503WhenDependencyFails() {
	resp, err := s.Http(s.T()).Get(tests.ReadyDownPath)
	s.Require().NoError(err)
	resp.AssertServiceUnavailable().AssertJson(map[string]any{"status": "unavailable"})
	body, err := resp.Content()
	s.Require().NoError(err)
	s.NotContains(body, "unreachable")
}

// After SIGTERM, readiness answers 503 even though the database is fine, so a load balancer
// stops sending traffic, and liveness stays 200 because the process is still finishing requests
// (REL-12).
func (s *HealthTestSuite) TestADrainingProcessIsAliveButNotReady() {
	resp, err := s.Http(s.T()).Get(tests.ReadyDrainingPath)
	s.Require().NoError(err)
	resp.AssertServiceUnavailable().AssertJson(map[string]any{"status": "draining"})

	resp, err = s.Http(s.T()).Get(tests.LiveDrainingPath)
	s.Require().NoError(err)
	resp.AssertOk().AssertJson(map[string]any{"status": "ok"})
}

// The process-wide state starts clear: nothing in the test run has asked the process to stop.
func (s *HealthTestSuite) TestTheProcessIsNotDrainingWhileRunning() {
	s.False(lifecycle.Process().Draining())
}
