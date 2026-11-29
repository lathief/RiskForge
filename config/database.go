package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/goravel/framework/contracts/database/driver"
	postgresfacades "github.com/goravel/postgres/facades"
	"github.com/lathief/RiskForge/app/facades"
	"github.com/lathief/RiskForge/app/support"
)

func init() {
	config := facades.Config()

	// TLS is off by default only where the database is a disposable container (local, testing).
	// Everywhere else the default is `require`, and ValidateConfig refuses a mode that does not
	// encrypt the connection (REL-13, SEC-19).
	appEnv := strings.TrimSpace(fmt.Sprint(config.Env("APP_ENV", "production")))
	defaultSSLMode := "require"
	if support.LocalOrTesting(appEnv) {
		defaultSSLMode = "disable"
	}
	sslMode := strings.TrimSpace(fmt.Sprint(config.Env("DB_SSLMODE", defaultSSLMode)))

	// Session timeouts (REL-13): a statement that runs longer than the 3 s request budget has no
	// caller left to answer, and a transaction left open by a stuck handler holds locks. They are
	// sent in the connection string. Artisan commands (migrate) are excluded: a migration may
	// legitimately run for a long time.
	statementTimeoutMS := envInt(config.Env("DB_STATEMENT_TIMEOUT_MS", 2500), 2500)
	idleInTxTimeoutMS := envInt(config.Env("DB_IDLE_IN_TRANSACTION_TIMEOUT_MS", 5000), 5000)
	if len(os.Args) >= 2 && os.Args[1] == "artisan" {
		statementTimeoutMS, idleInTxTimeoutMS = 0, 0
	}
	dsn := ""
	if host := strings.TrimSpace(fmt.Sprint(config.Env("DB_HOST", ""))); host != "" {
		dsn = support.PostgresDSN(support.PostgresOptions{
			Host:                       host,
			Port:                       fmt.Sprint(config.Env("DB_PORT", "5432")),
			Database:                   fmt.Sprint(config.Env("DB_DATABASE", "")),
			Username:                   fmt.Sprint(config.Env("DB_USERNAME", "")),
			Password:                   fmt.Sprint(config.Env("DB_PASSWORD", "")),
			SSLMode:                    sslMode,
			Timezone:                   "UTC",
			Schema:                     fmt.Sprint(config.Env("DB_SCHEMA", "public")),
			StatementTimeoutMS:         statementTimeoutMS,
			IdleInTransactionTimeoutMS: idleInTxTimeoutMS,
		})
	}

	config.Add("database", map[string]any{
		// Default database connection name
		"default": config.Env("DB_CONNECTION"),
		// Database connections
		"connections": map[string]any{
			"postgres": map[string]any{
				"host":     config.Env("DB_HOST"),
				"port":     config.Env("DB_PORT"),
				"database": config.Env("DB_DATABASE"),
				"username": config.Env("DB_USERNAME"),
				"password": config.Env("DB_PASSWORD"),
				"sslmode":  sslMode,
				// The driver uses the DSN as is when it is set; it carries the settings above plus
				// the session timeouts.
				"dsn":      dsn,
				"singular": false,
				"prefix":   "",
				"schema":   config.Env("DB_SCHEMA", "public"),
				"via": func() (driver.Driver, error) {
					return postgresfacades.Postgres("postgres")
				},
			},
		},
		// Pool configuration
		"pool": map[string]any{
			// Sets the maximum number of connections in the idle
			// connection pool.
			//
			// If MaxOpenConns is greater than 0 but less than the new MaxIdleConns,
			// then the new MaxIdleConns will be reduced to match the MaxOpenConns limit.
			//
			// If n <= 0, no idle connections are retained.
			"max_idle_conns": config.Env("DB_MAX_IDLE_CONNS", 10),
			// Sets the maximum number of open connections to the database. The default of 100
			// equalled PostgreSQL's default max_connections, so a second instance or a migration
			// could find none left. 64 matches the default HTTP_MAX_IN_FLIGHT; ValidateConfig accepts 1 to 90.
			//
			// If MaxIdleConns is greater than 0 and the new MaxOpenConns is less than
			// MaxIdleConns, then MaxIdleConns will be reduced to match the new
			// MaxOpenConns limit.
			//
			// If n <= 0, then there is no limit on the number of open connections.
			"max_open_conns": config.Env("DB_MAX_OPEN_CONNS", 64),
			// Sets the maximum amount of time a connection may be idle.
			//
			// Expired connections may be closed lazily before reuse.
			//
			// If d <= 0, connections are not closed due to a connection's idle time.
			// Unit: Second
			"conn_max_idletime": 3600,
			// Sets the maximum amount of time a connection may be reused.
			//
			// Expired connections may be closed lazily before reuse.
			//
			// If d <= 0, connections are not closed due to a connection's age.
			// Unit: Second
			"conn_max_lifetime": 3600,
		},
		// Read by support.ValidateConfig; the connection string above carries the same values.
		"statement_timeout_ms":           config.Env("DB_STATEMENT_TIMEOUT_MS", 2500),
		"idle_in_transaction_timeout_ms": config.Env("DB_IDLE_IN_TRANSACTION_TIMEOUT_MS", 5000),
		// Sets the threshold for slow queries in milliseconds, the slow query will be logged.
		// Unit: Millisecond
		"slow_threshold": 200,
		// Migration Repository Table
		//
		// This table keeps track of all the migrations that have already run for
		// your application. Using this information, we can determine which of
		// the migrations on disk haven't actually been run in the database.
		"migrations": map[string]any{
			"table": "migrations",
		},
	})
}

// envInt reads an integer setting; a value that is not a number falls back to def. The raw value
// is validated separately by support.ValidateConfig, so a typo is refused at start.
func envInt(v any, def int) int {
	n, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(v)))
	if err != nil {
		return def
	}
	return n
}
