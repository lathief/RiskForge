package support

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func validValues() map[string]string {
	values := map[string]string{}
	for _, k := range requiredConfigKeys {
		values[k] = "x"
	}
	values["app.env"] = "production"
	values["app.debug"] = "false"
	values["app.key"] = strings.Repeat("k", appKeyLength)
	values["jwt.secret"] = strings.Repeat("s", minJWTSecretLength)
	values["hashing.bcrypt.rounds"] = "12"
	values["jwt.ttl"] = "60"
	values["jwt.refresh_ttl"] = "20160"
	values["auth.lockout.threshold"] = "5"
	values["auth.lockout.base_seconds"] = "30"
	values["auth.lockout.max_seconds"] = "900"
	values["hashing.limits.max_concurrent"] = "0"
	values["hashing.limits.queue_timeout_ms"] = "1000"
	values["ratelimit.enabled"] = "true"
	values["http.max_in_flight"] = "64"
	values["database.connections.postgres.sslmode"] = "require"
	values["database.pool.max_open_conns"] = "64"
	values["database.pool.max_idle_conns"] = "10"
	values["database.statement_timeout_ms"] = "2500"
	values["database.idle_in_transaction_timeout_ms"] = "5000"
	values["logging.structured.max_file_mb"] = "20"
	values["logging.structured.max_files"] = "3"
	values["http.shutdown_drain_ms"] = "0"
	values["logging.structured.http_bodies"] = "false"
	for _, k := range []string{"login", "decision", "analysis", "backtest"} {
		values["ratelimit."+k+".per_minute"] = "60"
		values["ratelimit."+k+".burst"] = "10"
	}
	return values
}

func TestValidateConfigAcceptsValidValues(t *testing.T) {
	values := validValues()
	assert.NoError(t, ValidateConfig(func(k string) string { return values[k] }))
}

func TestValidateConfigRequiredKeys(t *testing.T) {
	values := validValues()
	delete(values, "app.key")
	values["database.connections.postgres.password"] = "   "

	err := ValidateConfig(func(k string) string { return values[k] })
	assert.ErrorContains(t, err, "app.key")
	assert.ErrorContains(t, err, "postgres.password")
	assert.NotContains(t, err.Error(), "postgres.host")
}

func TestValidateConfigSecretsNeverEchoed(t *testing.T) {
	values := validValues()
	values["app.key"] = "short-secret"
	err := ValidateConfig(func(k string) string { return values[k] })
	assert.ErrorContains(t, err, "app.key must be 32 characters")
	assert.NotContains(t, err.Error(), "short-secret")

	values = validValues()
	values["jwt.secret"] = "weak-secret"
	err = ValidateConfig(func(k string) string { return values[k] })
	assert.ErrorContains(t, err, "jwt.secret must be at least 32 characters")
	assert.NotContains(t, err.Error(), "weak-secret")
}

func TestDocsOnlyInLocalOrTesting(t *testing.T) {
	assert.True(t, DocsAllowedIn("local"))
	assert.True(t, DocsAllowedIn("testing"))
	for _, env := range []string{"production", "staging", "", "LOCAL"} {
		assert.False(t, DocsAllowedIn(env), env)
	}

	values := validValues()
	values["docs.enabled"] = "true"
	values["app.env"] = "production"
	err := ValidateConfig(func(k string) string { return values[k] })
	assert.ErrorContains(t, err, "DOCS_ENABLED")

	values["app.env"] = "local"
	assert.NoError(t, ValidateConfig(func(k string) string { return values[k] }))

	values["app.env"] = "production"
	values["docs.enabled"] = "false"
	assert.NoError(t, ValidateConfig(func(k string) string { return values[k] }))

	// Every spelling that turns the docs on must also be rejected in production.
	for _, on := range []string{"1", "TRUE", "True", "t", " true "} {
		values["docs.enabled"] = on
		assert.ErrorContains(t, ValidateConfig(func(k string) string { return values[k] }), "DOCS_ENABLED", on)
		assert.True(t, DocsRequested(on), on)
	}
	for _, off := range []string{"", "false", "0", "no", "yes"} {
		assert.False(t, DocsRequested(off), off)
	}
}

// The docs routes are registered only when requested AND the environment allows it. This is
// the "docs disabled" guarantee: with any off value, or in any other environment, /swagger
// and /openapi.yaml are never registered (so they return 404).
func TestDocsEnabledGate(t *testing.T) {
	assert.True(t, DocsEnabled("true", "local"))
	assert.True(t, DocsEnabled("1", "testing"))
	assert.False(t, DocsEnabled("false", "local"))
	assert.False(t, DocsEnabled("", "local"))
	assert.False(t, DocsEnabled("true", "production"))
	assert.False(t, DocsEnabled("true", ""))
}

func TestValidateConfigRateLimitSwitch(t *testing.T) {
	for _, v := range []string{"true", "false", "1", "0", " TRUE "} {
		values := validValues()
		values["app.env"] = "local"
		values["ratelimit.enabled"] = v
		assert.NoError(t, ValidateConfig(func(k string) string { return values[k] }), "%q", v)
	}
	for _, v := range []string{"false", "0"} {
		values := validValues()
		values["app.env"] = "production"
		values["ratelimit.enabled"] = v
		assert.ErrorContains(t, ValidateConfig(func(k string) string { return values[k] }), "RATE_LIMIT_ENABLED", "%q", v)
	}
	for _, v := range []string{"", "yes", "off"} {
		values := validValues()
		values["ratelimit.enabled"] = v
		assert.ErrorContains(t, ValidateConfig(func(k string) string { return values[k] }), "ratelimit.enabled", "%q", v)
	}
}

func TestValidateConfigProductionGuardrails(t *testing.T) {
	// APP_DEBUG=true refused outside local/testing.
	values := validValues()
	values["app.env"] = "production"
	values["app.debug"] = "true"
	assert.ErrorContains(t, ValidateConfig(func(k string) string { return values[k] }), "APP_DEBUG")
	values["app.env"] = "local"
	assert.NoError(t, ValidateConfig(func(k string) string { return values[k] }))

	// AUTH_LOCKOUT_THRESHOLD=0 refused outside local/testing.
	values = validValues()
	values["app.env"] = "production"
	values["auth.lockout.threshold"] = "0"
	assert.ErrorContains(t, ValidateConfig(func(k string) string { return values[k] }), "AUTH_LOCKOUT_THRESHOLD")
	values["app.env"] = "testing"
	assert.NoError(t, ValidateConfig(func(k string) string { return values[k] }))

	// Lockout max_seconds < base_seconds refused everywhere.
	values = validValues()
	values["auth.lockout.base_seconds"] = "120"
	values["auth.lockout.max_seconds"] = "60"
	assert.ErrorContains(t, ValidateConfig(func(k string) string { return values[k] }), "AUTH_LOCKOUT_MAX_SECONDS")

	// JWT_REFRESH_TTL bounds enforced.
	for _, bad := range []string{"0", "59", "43201", "-1", ""} {
		values = validValues()
		values["jwt.refresh_ttl"] = bad
		assert.ErrorContains(t, ValidateConfig(func(k string) string { return values[k] }), "jwt.refresh_ttl", bad)
	}
}

func TestValidateConfigProxy(t *testing.T) {
	check := func(header, trusted string) error {
		values := validValues()
		values["http.proxy_header_env"] = header
		values["http.trusted_proxy_env"] = trusted
		return ValidateConfig(func(k string) string { return values[k] })
	}
	assert.NoError(t, check("", ""), "no proxy is the default")
	assert.NoError(t, check("X-Forwarded-For", "10.0.0.0/8"))
	assert.NoError(t, check("X-Real-IP", "10.0.0.5, 2001:db8::/32"))
	assert.ErrorContains(t, check("X-Forwarded-For", ""), "HTTP_TRUSTED_PROXIES", "a header nobody vouches for is client controlled")
	assert.ErrorContains(t, check("", "10.0.0.1"), "no effect", "trusted proxies without a header are a typo")
	assert.ErrorContains(t, check("X-Forwarded-For", "proxy.internal"), "addresses or CIDR")
	assert.ErrorContains(t, check("X-Forwarded-For", "10.0.0.1,,not-an-ip"), "addresses or CIDR")
	assert.ErrorContains(t, check("X Forwarded", "10.0.0.1"), "header name")
	assert.ErrorContains(t, check("X-Fwd\r\nSet-Cookie: a", "10.0.0.1"), "header name")
}

func TestValidateConfigBounds(t *testing.T) {
	cases := map[string][]string{
		"hashing.bcrypt.rounds":           {"9", "15", "", "abc"},
		"jwt.ttl":                         {"0", "-5", "1441", ""},
		"hashing.limits.max_concurrent":   {"-1", "65"},
		"hashing.limits.queue_timeout_ms": {"0", "2501"},
		"http.max_in_flight":              {"-1", "10001", "", "many"},
		"ratelimit.login.per_minute":      {"0", "100001", "", "x"},
		"ratelimit.login.burst":           {"0", "10001"},
		"ratelimit.decision.per_minute":   {"0", "-1"},
		"ratelimit.decision.burst":        {"0"},
		"ratelimit.analysis.per_minute":   {"0"},
		"ratelimit.analysis.burst":        {"", "0"},
	}
	for key, bad := range cases {
		for _, v := range bad {
			values := validValues()
			values[key] = v
			err := ValidateConfig(func(k string) string { return values[k] })
			assert.ErrorContains(t, err, key, "%s=%q must be rejected", key, v)
		}
	}

	for key, good := range map[string][]string{
		"hashing.bcrypt.rounds":         {"10", "14"},
		"jwt.ttl":                       {"1", "1440"},
		"hashing.limits.max_concurrent": {"0", "64"},
		"ratelimit.login.per_minute":    {"1", "100000"},
		"ratelimit.analysis.burst":      {"1", "10000"},
	} {
		for _, v := range good {
			values := validValues()
			values[key] = v
			assert.NoError(t, ValidateConfig(func(k string) string { return values[k] }), "%s=%q", key, v)
		}
	}
}

func TestValidateConfigDatabaseBounds(t *testing.T) {
	cases := map[string][]string{
		"database.pool.max_open_conns":            {"0", "91", "", "many"},
		"database.pool.max_idle_conns":            {"-1", "91", ""},
		"database.statement_timeout_ms":           {"99", "2901", "", "slow"},
		"database.idle_in_transaction_timeout_ms": {"999", "60001", ""},
		"logging.structured.max_file_mb":          {"-1", "1025", "", "big"},
		"logging.structured.max_files":            {"-1", "21", ""},
		"http.shutdown_drain_ms":                  {"-1", "10001", "", "5s"},
	}
	for key, bad := range cases {
		for _, v := range bad {
			values := validValues()
			values[key] = v
			err := ValidateConfig(func(k string) string { return values[k] })
			assert.ErrorContains(t, err, key, "%s=%q must be rejected", key, v)
		}
	}

	values := validValues()
	values["database.pool.max_open_conns"] = "5"
	values["database.pool.max_idle_conns"] = "10"
	assert.ErrorContains(t, ValidateConfig(func(k string) string { return values[k] }), "DB_MAX_IDLE_CONNS",
		"an idle count above the open count would be lowered silently by the pool")
	values["database.pool.max_idle_conns"] = "5"
	assert.NoError(t, ValidateConfig(func(k string) string { return values[k] }))
}

func TestValidateConfigDatabaseTLS(t *testing.T) {
	check := func(env, mode string) error {
		values := validValues()
		values["app.env"] = env
		values["database.connections.postgres.sslmode"] = mode
		return ValidateConfig(func(k string) string { return values[k] })
	}
	// Disposable environments may use a container without TLS.
	for _, env := range []string{"local", "testing"} {
		for _, mode := range []string{"disable", "prefer", "require", "verify-full"} {
			assert.NoError(t, check(env, mode), "%s %s", env, mode)
		}
	}
	// Anywhere else a mode that can fall back to clear text is refused, and the message names it.
	for _, env := range []string{"production", "staging", ""} {
		for _, mode := range []string{"disable", "allow", "prefer"} {
			err := check(env, mode)
			assert.ErrorContains(t, err, "DB_SSLMODE="+mode, "%q %s", env, mode)
		}
		for _, mode := range []string{"require", "verify-ca", "verify-full"} {
			assert.NoError(t, check(env, mode), "%q %s", env, mode)
		}
	}
	// A typo is not silently treated as a mode.
	for _, mode := range []string{"", "required", "TRUE", "verify_full"} {
		assert.ErrorContains(t, check("local", mode), "DB_SSLMODE", "%q", mode)
	}
}

func TestValidateConfigLogRotationMayBeSwitchedOff(t *testing.T) {
	values := validValues()
	values["logging.structured.max_file_mb"] = "0"
	values["logging.structured.max_files"] = "0"
	assert.NoError(t, ValidateConfig(func(k string) string { return values[k] }),
		"0 is a valid value: no rotation, and no backups")
}

func TestValidateConfigHTTPBodiesOnlyInLocalOrTesting(t *testing.T) {
	check := func(env, bodies string) error {
		values := validValues()
		values["app.env"] = env
		values["logging.structured.http_bodies"] = bodies
		return ValidateConfig(func(k string) string { return values[k] })
	}
	assert.NoError(t, check("local", "true"))
	assert.NoError(t, check("testing", "true"))
	assert.NoError(t, check("production", "false"))
	assert.ErrorContains(t, check("production", "true"), "LOG_HTTP_BODIES")
	assert.ErrorContains(t, check("", "1"), "LOG_HTTP_BODIES")
	assert.ErrorContains(t, check("local", "yes"), "LOG_HTTP_BODIES", "a typo is not silently read as off")
}

func TestValidateConfigCORS(t *testing.T) {
	check := func(env, origins string) error {
		values := validValues()
		values["app.env"] = env
		values["cors.allowed_origins_env"] = origins
		return ValidateConfig(func(k string) string { return values[k] })
	}
	assert.NoError(t, check("production", ""), "empty allowlist is closed by default")
	assert.NoError(t, check("production", "https://console.riskforge.local,https://ops.riskforge.local"))
	assert.NoError(t, check("local", "*"))
	assert.ErrorContains(t, check("production", "*"), "CORS_ALLOWED_ORIGINS")
	assert.ErrorContains(t, check("staging", "https://app.example.com,*"), "CORS_ALLOWED_ORIGINS")
	assert.ErrorContains(t, check("production", "console.example.com"), "CORS_ALLOWED_ORIGINS")
	assert.ErrorContains(t, check("production", "https://app.example.com/"), "CORS_ALLOWED_ORIGINS")
}
