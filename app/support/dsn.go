package support

import (
	"net"
	"net/url"
	"strconv"
)

// PostgresOptions are the settings that make up the connection string of the PostgreSQL driver.
// StatementTimeoutMS and IdleInTransactionTimeoutMS are sent as session settings at connection
// start; 0 leaves the server default (no timeout) in place.
type PostgresOptions struct {
	Host, Port, Database, Username, Password string
	SSLMode, Timezone, Schema                string

	StatementTimeoutMS         int
	IdleInTransactionTimeoutMS int
}

// PostgresDSN builds the connection URL that Goravel's PostgreSQL driver would build itself
// (sslmode, timezone, search_path), plus the session timeouts it has no setting for. Credentials
// are escaped, so a password with reserved characters cannot change the meaning of the URL.
func PostgresDSN(o PostgresOptions) string {
	q := url.Values{}
	q.Set("sslmode", o.SSLMode)
	q.Set("timezone", o.Timezone)
	q.Set("search_path", o.Schema)
	if o.StatementTimeoutMS > 0 {
		q.Set("statement_timeout", strconv.Itoa(o.StatementTimeoutMS))
	}
	if o.IdleInTransactionTimeoutMS > 0 {
		q.Set("idle_in_transaction_session_timeout", strconv.Itoa(o.IdleInTransactionTimeoutMS))
	}
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(o.Username, o.Password),
		Host:     net.JoinHostPort(o.Host, o.Port),
		Path:     "/" + o.Database,
		RawQuery: q.Encode(),
	}
	return u.String()
}
