package feature

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/suite"

	"github.com/lathief/RiskForge/app/facades"
	"github.com/lathief/RiskForge/app/platform/database"
	"github.com/lathief/RiskForge/tests"
)

// DatabaseLimitsTestSuite proves that the session timeouts of config/database.go reach the
// database (REL-13): the settings are sent in the connection string, and PostgreSQL itself
// cancels a statement that runs too long, not only the Go side.
type DatabaseLimitsTestSuite struct {
	suite.Suite
	tests.TestCase

	manager *database.Manager
}

func TestDatabaseLimitsTestSuite(t *testing.T) {
	if os.Getenv("DB_HOST") == "" {
		t.Skip("DB_HOST not set; run inside the Compose test project")
	}
	suite.Run(t, new(DatabaseLimitsTestSuite))
}

func (s *DatabaseLimitsTestSuite) SetupSuite() {
	s.manager = database.NewManager(facades.DB())
}

func (s *DatabaseLimitsTestSuite) show(setting string) string {
	var out []string
	s.Require().NoError(s.manager.Querier(context.Background()).Select(&out, "SHOW "+setting))
	s.Require().Len(out, 1)
	return out[0]
}

func (s *DatabaseLimitsTestSuite) TestTheSessionCarriesTheConfiguredTimeouts() {
	statementMS := facades.Config().GetInt("database.statement_timeout_ms")
	idleMS := facades.Config().GetInt("database.idle_in_transaction_timeout_ms")
	s.Require().Greater(statementMS, 0)
	s.Require().Greater(idleMS, 0)

	// PostgreSQL prints a value in the largest whole unit ("2500ms", "5s"); compare as durations.
	got, err := time.ParseDuration(s.show("statement_timeout"))
	s.Require().NoError(err)
	s.Equal(time.Duration(statementMS)*time.Millisecond, got)

	got, err = time.ParseDuration(s.show("idle_in_transaction_session_timeout"))
	s.Require().NoError(err)
	s.Equal(time.Duration(idleMS)*time.Millisecond, got)
}

func (s *DatabaseLimitsTestSuite) TestTheDatabaseCancelsAStatementThatRunsTooLong() {
	statement := time.Duration(facades.Config().GetInt("database.statement_timeout_ms")) * time.Millisecond

	start := time.Now()
	err := s.manager.Querier(context.Background()).Statement(
		fmt.Sprintf("SELECT pg_sleep(%d)", int((statement+3*time.Second)/time.Second)))
	elapsed := time.Since(start)

	s.Require().Error(err, "a statement longer than the timeout must fail")
	// 57014 is query_canceled; the message of a timeout reads "canceling statement due to statement timeout".
	s.True(strings.Contains(err.Error(), "57014") || strings.Contains(err.Error(), "statement timeout"),
		"the database, not the client, ended the statement: %v", err)
	s.Less(elapsed, statement+2*time.Second, "it must stop at the timeout, not run to the end")
}

func (s *DatabaseLimitsTestSuite) TestAShortStatementIsUnaffected() {
	s.NoError(s.manager.Querier(context.Background()).Statement("SELECT pg_sleep(0.05)"))
}

func (s *DatabaseLimitsTestSuite) TestThePoolSettingsAreRead() {
	s.Equal(64, facades.Config().GetInt("database.pool.max_open_conns"), "default pool size")
	s.Equal(10, facades.Config().GetInt("database.pool.max_idle_conns"), "default idle size")
}
