// Package ctxkeys defines the keys under which request-scoped values are stored on the Goravel context.
package ctxkeys

import "github.com/lathief/RiskForge/app/platform/logging"

const (
	// RequestID holds the correlation ID (string). Shared with the logging package so
	// that log entries written from ctx.Context() carry it.
	RequestID = logging.RequestIDKey
	// TraceID and SpanID hold W3C traceparent correlation identifiers when present.
	TraceID = logging.TraceIDKey
	SpanID  = logging.SpanIDKey
	// Module holds the module label (string) of the route that handles the request.
	Module = logging.ModuleKey
	// Principal holds the authenticated caller (domain.Principal).
	Principal = "principal"
	// ActorID holds the authenticated user ID (string) for cross-cutting audit trails.
	ActorID = logging.ActorIDKey
	// TokenID holds the verified access token identifier (jti or hash) for revocation.
	TokenID = "token_id"
	// TokenExpiresAt holds the expiry timestamp (time.Time) of the verified access token.
	TokenExpiresAt = "token_expires_at"
)
