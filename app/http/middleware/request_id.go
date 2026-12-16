package middleware

import (
	"crypto/rand"
	"encoding/hex"
	"regexp"
	"strings"

	"github.com/goravel/framework/contracts/http"

	"github.com/lathief/RiskForge/app/http/ctxkeys"
)

const (
	// RequestIDHeader is the header used to receive and return the correlation ID.
	RequestIDHeader = "X-Request-ID"
	// TraceparentHeader is the W3C Trace Context propagation header.
	TraceparentHeader = "traceparent"
)

// A client-supplied ID is accepted only if it is short and made of safe characters,
// which prevents log injection through the header.
var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{8,64}$`)

// validTraceparent matches W3C Trace Context version 00: 00-<32-hex-trace-id>-<16-hex-span-id>-<2-hex-flags>.
var validTraceparent = regexp.MustCompile(`^00-([0-9a-f]{32})-([0-9a-f]{16})-[0-9a-f]{2}$`)

const (
	zeroTraceID = "00000000000000000000000000000000"
	zeroSpanID  = "0000000000000000"
)

// ParseTraceparent validates a W3C traceparent header value and extracts lowercase trace_id and span_id.
func ParseTraceparent(raw string) (traceID, spanID string, ok bool) {
	m := validTraceparent.FindStringSubmatch(strings.ToLower(strings.TrimSpace(raw)))
	if m == nil || m[1] == zeroTraceID || m[2] == zeroSpanID {
		return "", "", false
	}
	return m[1], m[2], true
}

type RequestID struct{}

func NewRequestID() *RequestID {
	return &RequestID{}
}

func (r *RequestID) Signature() string {
	return "request_id"
}

func (r *RequestID) Handle(ctx http.Context) {
	id := ctx.Request().Header(RequestIDHeader)
	if !validRequestID.MatchString(id) {
		id = newRequestID()
	}

	ctx.WithValue(ctxkeys.RequestID, id)
	if traceID, spanID, ok := ParseTraceparent(ctx.Request().Header(TraceparentHeader)); ok {
		ctx.WithValue(ctxkeys.TraceID, traceID)
		ctx.WithValue(ctxkeys.SpanID, spanID)
	}
	ctx.Response().Header(RequestIDHeader, id)
	ctx.Request().Next()
}

func newRequestID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
