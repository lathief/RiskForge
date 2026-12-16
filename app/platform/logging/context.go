package logging

import "context"

// Keys of request-scoped values. They are plain strings because the Goravel HTTP context
// stores values by key and exposes them through ctx.Context(); app/http/ctxkeys reuses them.
const (
	RequestIDKey = "request_id"
	TraceIDKey   = "trace_id"
	SpanIDKey    = "span_id"
	ModuleKey    = "module"
	ActorIDKey   = "actor_id"
)

// ModulePlatform labels framework-level traffic (health, 404, startup) and unlabelled queries.
const ModulePlatform = "platform"

// RequestIDFrom returns the correlation ID carried by ctx, or "".
func RequestIDFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(RequestIDKey).(string)
	return id
}

// ModuleFrom returns the module label carried by ctx, or ModulePlatform.
func ModuleFrom(ctx context.Context) string {
	if ctx == nil {
		return ModulePlatform
	}
	if m, ok := ctx.Value(ModuleKey).(string); ok && m != "" {
		return m
	}
	return ModulePlatform
}

// ActorIDFrom returns the authenticated user ID carried by ctx, or "".
func ActorIDFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(ActorIDKey).(string)
	return id
}

// TraceIDFrom returns the W3C traceparent trace ID carried by ctx, or "".
func TraceIDFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(TraceIDKey).(string)
	return id
}

// SpanIDFrom returns the W3C traceparent span ID carried by ctx, or "".
func SpanIDFrom(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(SpanIDKey).(string)
	return id
}
