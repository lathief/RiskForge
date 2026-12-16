// Package support contains small framework-agnostic helpers.
package support

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

// appKeyLength is the key size Goravel's crypt and session features expect.
const appKeyLength = 32

// minJWTSecretLength is the shortest HS256 signing secret accepted (32 bytes).
const minJWTSecretLength = 32

// intRange is an inclusive bound for an integer setting.
type intRange struct {
	key      string
	min, max int
	reason   string
}

// boundedSettings are integer settings whose unsafe values the framework would accept silently.
var boundedSettings = []intRange{
	// Below 10 is too cheap to resist offline guessing; above 14 a single login takes
	// seconds and exceeds the request timeout.
	{"hashing.bcrypt.rounds", 10, 14, "bcrypt cost"},
	// The Goravel JWT guard turns 0 into a 100-year token and accepts negative values.
	{"jwt.ttl", 1, 1440, "access token lifetime in minutes"},
	// Refresh tokens are bounded between 1 hour and 30 days so 0 never yields an infinite session.
	{"jwt.refresh_ttl", 60, 43200, "refresh token lifetime in minutes"},
	// Per-account login lockout (SEC-18). 0 disables lockout in local/testing only.
	{"auth.lockout.threshold", 0, 100, "consecutive failed logins before account lockout"},
	{"auth.lockout.base_seconds", 1, 3600, "initial account lockout duration in seconds"},
	{"auth.lockout.max_seconds", 1, 86400, "maximum account lockout duration in seconds"},
	// 0 means "number of CPUs".
	{"hashing.limits.max_concurrent", 0, 64, "concurrent password hashes"},
	// Must leave time for the hash itself inside the 3s request timeout.
	{"hashing.limits.queue_timeout_ms", 1, 2500, "wait for a hashing slot in milliseconds"},
	// Rate limits (RF-023). 0 would refuse every request and a huge value is no limit at all.
	// 0 switches the limit off; above 10000 the limit protects nothing.
	{"http.max_in_flight", 0, 10000, "requests handled at once before 503 SERVICE_BUSY"},
	{"ratelimit.login.per_minute", 1, 100000, "login requests per minute per client address"},
	{"ratelimit.login.burst", 1, 10000, "login burst per client address"},
	{"ratelimit.decision.per_minute", 1, 100000, "decision requests per minute per caller"},
	{"ratelimit.decision.burst", 1, 10000, "decision burst per caller"},
	{"ratelimit.analysis.per_minute", 1, 100000, "simulate, validate, diff, and review requests per minute per caller"},
	{"ratelimit.analysis.burst", 1, 10000, "analysis burst per caller"},
	{"ratelimit.backtest.per_minute", 1, 100000, "backtest requests per minute per caller"},
	{"ratelimit.backtest.burst", 1, 10000, "backtest burst per caller"},
	// Database pool and session timeouts (REL-13). PostgreSQL allows 100 connections by default;
	// 90 leaves room for a second tool or a migration. The statement timeout must stay below the
	// 3 s request budget, or the database keeps working for a caller that has gone.
	{"database.pool.max_open_conns", 1, 90, "open database connections per instance"},
	{"database.pool.max_idle_conns", 0, 90, "idle database connections kept per instance"},
	{"database.statement_timeout_ms", 100, 2900, "database statement timeout in milliseconds"},
	{"database.idle_in_transaction_timeout_ms", 1000, 60000, "database idle-in-transaction timeout in milliseconds"},
	// Log rotation (REL-07). 0 MB turns it off; above 1024 MB a file is too big to open.
	{"logging.structured.max_file_mb", 0, 1024, "size in MB at which a structured log file is rotated"},
	{"logging.structured.max_files", 0, 20, "rotated structured log files kept per type"},
	// Shutdown drain (REL-12). 10 s plus the 3 s request timeout still fits the 15 s stop grace
	// period of compose.yaml; a longer wait would be cut by SIGKILL.
	{"http.shutdown_drain_ms", 0, 10000, "milliseconds between SIGTERM and the HTTP server stopping"},
}

// plainTextSSLModes are PostgreSQL sslmode values that can send the connection unencrypted.
var plainTextSSLModes = map[string]bool{"disable": true, "allow": true, "prefer": true}

// knownSSLModes are all values the driver accepts.
var knownSSLModes = map[string]bool{
	"disable": true, "allow": true, "prefer": true, "require": true, "verify-ca": true, "verify-full": true,
}

// validateDatabaseTLS refuses an unknown sslmode, and one that may send the connection in clear
// text outside the disposable local and testing environments.
func validateDatabaseTLS(sslmode, env string) error {
	mode := strings.TrimSpace(sslmode)
	if !knownSSLModes[mode] {
		return fmt.Errorf("invalid configuration, database sslmode (DB_SSLMODE) must be one of disable, allow, prefer, require, verify-ca, verify-full")
	}
	if plainTextSSLModes[mode] && !LocalOrTesting(env) {
		return fmt.Errorf("invalid configuration, DB_SSLMODE=%s may send data unencrypted; outside local and testing use require, verify-ca, or verify-full", mode)
	}
	return nil
}

// DocsAllowedIn reports whether Swagger UI and /openapi.yaml may be served in env.
// The docs expose the full API surface and a try-it-out console, so they are a
// development aid only (SYSTEM_DESIGN.md 5.6.1).
func DocsAllowedIn(env string) bool { return LocalOrTesting(env) }

// LocalOrTesting reports whether env is one of the disposable environments (local, testing),
// where development aids and an unencrypted database connection are acceptable.
func LocalOrTesting(env string) bool {
	switch strings.TrimSpace(env) {
	case "local", "testing":
		return true
	}
	return false
}

// DocsRequested parses DOCS_ENABLED. Startup validation and route registration both use it,
// so a value such as "1" cannot pass one check and fail the other.
func DocsRequested(raw string) bool {
	v, err := strconv.ParseBool(strings.TrimSpace(raw))
	return err == nil && v
}

// DocsEnabled reports whether the docs routes are registered.
func DocsEnabled(raw, env string) bool {
	return DocsRequested(raw) && DocsAllowedIn(env)
}

// requiredConfigKeys are the settings the API cannot run without.
// They are config keys as registered in the config/ package.
var requiredConfigKeys = []string{
	"app.key",
	"jwt.secret",
	"database.connections.postgres.host",
	"database.connections.postgres.port",
	"database.connections.postgres.database",
	"database.connections.postgres.username",
	"database.connections.postgres.password",
}

// validateProxy refuses a proxy header without trusted proxies: the header is then set by the
// client, so the address that rate limiting and logs rely on is whatever the client says. The
// proxies must be addresses or CIDR prefixes.
func validateProxy(header, trusted string) error {
	header, trusted = strings.TrimSpace(header), strings.TrimSpace(trusted)
	if header == "" {
		if trusted != "" {
			return fmt.Errorf("invalid configuration, http.trusted_proxies (HTTP_TRUSTED_PROXIES) has no effect without HTTP_PROXY_HEADER")
		}
		return nil
	}
	for _, r := range header {
		if r != '-' && (r < '0' || r > '9') && (r < 'A' || r > 'Z') && (r < 'a' || r > 'z') {
			return fmt.Errorf("invalid configuration, http.proxy_header (HTTP_PROXY_HEADER) must be a header name")
		}
	}
	if trusted == "" {
		return fmt.Errorf("invalid configuration, HTTP_PROXY_HEADER needs HTTP_TRUSTED_PROXIES: without them any client could choose its own address")
	}
	for _, p := range strings.Split(trusted, ",") {
		p = strings.TrimSpace(p)
		if _, err := netip.ParsePrefix(p); err == nil {
			continue
		}
		if _, err := netip.ParseAddr(p); err != nil {
			return fmt.Errorf("invalid configuration, HTTP_TRUSTED_PROXIES must list addresses or CIDR prefixes")
		}
	}
	return nil
}

// validateCORS refuses wildcard "*" outside local/testing and rejects malformed origins.
func validateCORS(originsRaw, env string) error {
	raw := strings.TrimSpace(originsRaw)
	if raw == "" {
		return nil
	}
	for _, entry := range strings.Split(raw, ",") {
		o := strings.TrimSpace(entry)
		if o == "" {
			return fmt.Errorf("invalid configuration, CORS_ALLOWED_ORIGINS contains an empty entry")
		}
		if o == "*" {
			if !LocalOrTesting(env) {
				return fmt.Errorf("invalid configuration, CORS_ALLOWED_ORIGINS must not contain wildcard '*' outside local and testing")
			}
			continue
		}
		if (!strings.HasPrefix(o, "http://") && !strings.HasPrefix(o, "https://")) ||
			strings.ContainsAny(o, " \t\r\n") || strings.HasSuffix(o, "/") {
			return fmt.Errorf("invalid configuration, CORS_ALLOWED_ORIGINS entries must be valid http(s) origins without a trailing slash")
		}
	}
	return nil
}

// ValidateConfig returns an error describing the first class of invalid settings.
// get resolves a config key to its string value. Values are never included in the error.
func ValidateConfig(get func(key string) string) error {
	var missing []string
	for _, key := range requiredConfigKeys {
		if strings.TrimSpace(get(key)) == "" {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("invalid configuration, missing required keys: %s", strings.Join(missing, ", "))
	}
	if len(get("app.key")) != appKeyLength {
		return fmt.Errorf("invalid configuration, app.key must be %d characters", appKeyLength)
	}
	if len(get("jwt.secret")) < minJWTSecretLength {
		return fmt.Errorf("invalid configuration, jwt.secret must be at least %d characters", minJWTSecretLength)
	}
	if DocsRequested(get("docs.enabled")) && !DocsAllowedIn(get("app.env")) {
		return fmt.Errorf("invalid configuration, docs.enabled (DOCS_ENABLED) may only be true when APP_ENV is local or testing")
	}
	if rawDebug := strings.TrimSpace(get("app.debug")); rawDebug != "" {
		debug, err := strconv.ParseBool(rawDebug)
		if err != nil {
			return fmt.Errorf("invalid configuration, app.debug (APP_DEBUG) must be true or false")
		}
		if debug && !LocalOrTesting(get("app.env")) {
			return fmt.Errorf("invalid configuration, app.debug (APP_DEBUG) must be false outside local and testing")
		}
	}
	if rlEnabled, err := strconv.ParseBool(strings.TrimSpace(get("ratelimit.enabled"))); err != nil {
		return fmt.Errorf("invalid configuration, ratelimit.enabled (RATE_LIMIT_ENABLED) must be true or false")
	} else if !rlEnabled && !LocalOrTesting(get("app.env")) {
		return fmt.Errorf("invalid configuration, ratelimit.enabled (RATE_LIMIT_ENABLED) must be true outside local and testing")
	}
	if err := validateProxy(get("http.proxy_header_env"), get("http.trusted_proxy_env")); err != nil {
		return err
	}
	if err := validateCORS(get("cors.allowed_origins_env"), get("app.env")); err != nil {
		return err
	}
	if err := validateDatabaseTLS(get("database.connections.postgres.sslmode"), get("app.env")); err != nil {
		return err
	}
	if bodies, err := strconv.ParseBool(strings.TrimSpace(get("logging.structured.http_bodies"))); err != nil {
		return fmt.Errorf("invalid configuration, logging.structured.http_bodies (LOG_HTTP_BODIES) must be true or false")
	} else if bodies && !LocalOrTesting(get("app.env")) {
		return fmt.Errorf("invalid configuration, LOG_HTTP_BODIES=true is only allowed when APP_ENV is local or testing: bodies may hold personal data")
	}
	for _, s := range boundedSettings {
		n, err := strconv.Atoi(strings.TrimSpace(get(s.key)))
		if err != nil || n < s.min || n > s.max {
			return fmt.Errorf("invalid configuration, %s (%s) must be an integer between %d and %d",
				s.key, s.reason, s.min, s.max)
		}
	}
	lockoutThreshold, _ := strconv.Atoi(strings.TrimSpace(get("auth.lockout.threshold")))
	if lockoutThreshold == 0 && !LocalOrTesting(get("app.env")) {
		return fmt.Errorf("invalid configuration, auth.lockout.threshold (AUTH_LOCKOUT_THRESHOLD) must be at least 1 outside local and testing")
	}
	lockoutBase, _ := strconv.Atoi(strings.TrimSpace(get("auth.lockout.base_seconds")))
	lockoutMax, _ := strconv.Atoi(strings.TrimSpace(get("auth.lockout.max_seconds")))
	if lockoutMax < lockoutBase {
		return fmt.Errorf("invalid configuration, auth.lockout.max_seconds (AUTH_LOCKOUT_MAX_SECONDS) must not be less than auth.lockout.base_seconds (AUTH_LOCKOUT_BASE_SECONDS)")
	}
	// The pool silently lowers the idle count to the open count; refuse the contradiction
	// instead, so the configured numbers are the ones in effect.
	idle, _ := strconv.Atoi(strings.TrimSpace(get("database.pool.max_idle_conns")))
	open, _ := strconv.Atoi(strings.TrimSpace(get("database.pool.max_open_conns")))
	if idle > open {
		return fmt.Errorf("invalid configuration, database.pool.max_idle_conns (DB_MAX_IDLE_CONNS) must not exceed database.pool.max_open_conns (DB_MAX_OPEN_CONNS)")
	}
	return nil
}
