package support

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func baseOptions() PostgresOptions {
	return PostgresOptions{
		Host: "db", Port: "5432", Database: "riskforge", Username: "riskforge", Password: "secret",
		SSLMode: "require", Timezone: "UTC", Schema: "public",
	}
}

func TestPostgresDSNCarriesTheDriverSettings(t *testing.T) {
	o := baseOptions()
	o.StatementTimeoutMS = 2500
	o.IdleInTransactionTimeoutMS = 5000

	u, err := url.Parse(PostgresDSN(o))
	require.NoError(t, err)
	assert.Equal(t, "postgres", u.Scheme)
	assert.Equal(t, "db:5432", u.Host)
	assert.Equal(t, "/riskforge", u.Path)
	assert.Equal(t, "riskforge", u.User.Username())
	q := u.Query()
	assert.Equal(t, "require", q.Get("sslmode"))
	assert.Equal(t, "UTC", q.Get("timezone"))
	assert.Equal(t, "public", q.Get("search_path"))
	assert.Equal(t, "2500", q.Get("statement_timeout"))
	assert.Equal(t, "5000", q.Get("idle_in_transaction_session_timeout"))
}

func TestPostgresDSNOmitsTimeoutsThatAreZero(t *testing.T) {
	// Artisan commands run with 0 so that a long migration is not cancelled.
	u, err := url.Parse(PostgresDSN(baseOptions()))
	require.NoError(t, err)
	assert.False(t, u.Query().Has("statement_timeout"))
	assert.False(t, u.Query().Has("idle_in_transaction_session_timeout"))
}

func TestPostgresDSNEscapesCredentials(t *testing.T) {
	o := baseOptions()
	o.Password = "p@ss/w:rd?x=1&sslmode=disable#"
	o.Username = "user name"

	u, err := url.Parse(PostgresDSN(o))
	require.NoError(t, err)
	pw, _ := u.User.Password()
	assert.Equal(t, o.Password, pw, "the password must come back unchanged")
	assert.Equal(t, o.Username, u.User.Username())
	assert.Equal(t, "db:5432", u.Host, "a reserved character in the password must not move the host")
	assert.Equal(t, "require", u.Query().Get("sslmode"), "a password must not be able to set a parameter")
}
