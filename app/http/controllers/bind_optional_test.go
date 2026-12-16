package controllers

import (
	"encoding/json"
	"io"
	nethttp "net/http"
	"strings"
	"testing"

	"github.com/goravel/framework/contracts/http"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lathief/RiskForge/app/http/ctxkeys"
	identityapp "github.com/lathief/RiskForge/app/modules/identity/application"
	identitydomain "github.com/lathief/RiskForge/app/modules/identity/domain"
	simapp "github.com/lathief/RiskForge/app/modules/simulation/application"
)

type bodyStubRequest struct {
	stubRequest
	origin *nethttp.Request
}

func (r *bodyStubRequest) Origin() *nethttp.Request { return r.origin }

type fullStubResponse struct {
	stubResponse
	headers map[string]string
}

func (r *fullStubResponse) Header(key, value string) http.ContextResponse {
	if r.headers == nil {
		r.headers = map[string]string{}
	}
	r.headers[key] = value
	return r
}

func (r *fullStubResponse) NoContent(code ...int) http.AbortableResponse {
	if len(code) > 0 {
		r.status = code[0]
	} else {
		r.status = http.StatusNoContent
	}
	return stubAbortableResponse{}
}

type bodyStubContext struct {
	*stubHTTPContext
	bodyReq  *bodyStubRequest
	bodyResp *fullStubResponse
}

func newBodyStubContext(routes map[string]string, rawBody string, principal identitydomain.Principal) *bodyStubContext {
	base := newStubHTTPContext(routes)
	base.values[ctxkeys.Principal] = principal
	var body io.ReadCloser
	if rawBody != "<nil>" {
		body = io.NopCloser(strings.NewReader(rawBody))
	}
	origin := &nethttp.Request{Body: body}
	return &bodyStubContext{
		stubHTTPContext: base,
		bodyReq:         &bodyStubRequest{stubRequest: stubRequest{routes: routes}, origin: origin},
		bodyResp:        &fullStubResponse{},
	}
}

func (c *bodyStubContext) Request() http.ContextRequest   { return c.bodyReq }
func (c *bodyStubContext) Response() http.ContextResponse { return c.bodyResp }

func TestBindOptionalObjectBehavior(t *testing.T) {
	allowed := map[string]bool{"grace_period_seconds": true}

	for name, payload := range map[string]string{
		"nil body":        "<nil>",
		"empty body":      "",
		"whitespace body": "   \t\r\n  ",
		"empty object":    "{}",
	} {
		ctx := newBodyStubContext(nil, payload, identitydomain.Principal{UserID: "u-1"})
		body, resp := bindOptionalObject(ctx, allowed)
		assert.Nil(t, resp, name)
		assert.Empty(t, body, name)
	}

	for name, payload := range map[string]string{
		"truncated json": `{"grace_period_seconds":0`,
		"json array":     `[1,2]`,
		"json scalar":    `"hello"`,
		"json null":      `null`,
		"unknown field":  `{"unknown":1}`,
	} {
		ctx := newBodyStubContext(nil, payload, identitydomain.Principal{UserID: "u-1"})
		body, resp := bindOptionalObject(ctx, allowed)
		assert.Nil(t, body, name)
		assert.NotNil(t, resp, name)
		assert.Equal(t, http.StatusUnprocessableEntity, ctx.bodyResp.status, name)
	}
}

func TestSecuritySensitiveEndpointsFailClosedOnMalformedOptionalJSON(t *testing.T) {
	principal := identitydomain.Principal{UserID: "u-1", Username: "admin"}

	t.Run("RotateKey rejects malformed JSON with 422", func(t *testing.T) {
		ctrl := NewAPIClientController(identityapp.NewAPIClientService(nil, nil, noopTx{}, nil))
		ctx := newBodyStubContext(map[string]string{"client_id": "c-1"}, `{"grace_period_seconds":0`, principal)
		ctrl.RotateKey(ctx)
		assert.Equal(t, http.StatusUnprocessableEntity, ctx.bodyResp.status)
		assertErrorCode(t, ctx.bodyResp.body, "INPUT_VALIDATION_ERROR")
	})

	t.Run("Logout rejects malformed JSON with 422", func(t *testing.T) {
		ctrl := NewAuthController(identityapp.NewAuthService(nil, nil))
		ctx := newBodyStubContext(nil, `{"all_sessions":true`, principal)
		ctrl.Logout(ctx)
		assert.Equal(t, http.StatusUnprocessableEntity, ctx.bodyResp.status)
		assertErrorCode(t, ctx.bodyResp.body, "INPUT_VALIDATION_ERROR")
	})

	t.Run("Logout accepts empty and whitespace body", func(t *testing.T) {
		ctrl := NewAuthController(identityapp.NewAuthService(nil, nil))
		ctx := newBodyStubContext(nil, "   \n ", principal)
		ctrl.Logout(ctx)
		assert.Equal(t, http.StatusNoContent, ctx.bodyResp.status)
	})

	t.Run("Logout rejects API client callers with 403", func(t *testing.T) {
		ctrl := NewAuthController(identityapp.NewAuthService(nil, nil))
		apiPrincipal := identitydomain.Principal{UserID: "svc-1", Username: "svc_client_abc", APIClientID: "client-1"}
		ctx := newBodyStubContext(nil, `{}`, apiPrincipal)
		ctrl.Logout(ctx)
		assert.Equal(t, http.StatusForbidden, ctx.bodyResp.status)
		assertErrorCode(t, ctx.bodyResp.body, "FORBIDDEN")
	})

	t.Run("Backtest rejects malformed JSON with 422", func(t *testing.T) {
		ctrl := NewSimulationController(simapp.NewService(nil))
		ctx := newBodyStubContext(map[string]string{"version_id": "v-1"}, `{"sample_limit":50`, principal)
		ctrl.Backtest(ctx)
		assert.Equal(t, http.StatusUnprocessableEntity, ctx.bodyResp.status)
		assertErrorCode(t, ctx.bodyResp.body, "INPUT_VALIDATION_ERROR")
	})
}

func TestCustomLimitsMapReusesSingleEntryPerClientID(t *testing.T) {
	ctrl := NewDecisionController(nil)
	p := identitydomain.Principal{APIClientID: "client-1", RateLimitPerMin: 60, RateLimitBurst: 2}

	_, limited := ctrl.checkClientProductRateLimit(p, "KTA_DEMO")
	assert.False(t, limited)
	_, limited = ctrl.checkClientProductRateLimit(p, "KTA_DEMO")
	assert.False(t, limited)
	_, limited = ctrl.checkClientProductRateLimit(p, "KTA_DEMO")
	assert.True(t, limited, "burst of 2 exhausted")

	// Updating rate limit settings must reconfigure the same map entry rather than leaking a new key.
	p.RateLimitPerMin = 120
	p.RateLimitBurst = 5
	_, _ = ctrl.checkClientProductRateLimit(p, "KTA_DEMO")

	entries := 0
	ctrl.customLimits.Range(func(_, _ any) bool {
		entries++
		return true
	})
	assert.Equal(t, 1, entries, "customLimits must hold strictly one entry per clientID")
}

func assertErrorCode(t *testing.T, raw []byte, want string) {
	t.Helper()
	var got struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, want, got.Error.Code)
}
