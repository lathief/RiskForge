package middleware

import (
	"errors"
	"strings"

	"github.com/goravel/framework/contracts/http"

	"github.com/lathief/RiskForge/app/http/auth"
	"github.com/lathief/RiskForge/app/http/ctxkeys"
	"github.com/lathief/RiskForge/app/http/responses"
	"github.com/lathief/RiskForge/app/modules/identity/application"
	"github.com/lathief/RiskForge/app/platform/logging"
)

// Authenticate requires a valid bearer JWT or scoped X-API-Key and attaches the caller to
// the request. Every failure is a 401 with the same body, so the response does not reveal why.
type Authenticate struct {
	service    *application.AuthService
	apiClients *application.APIClientService
}

func NewAuthenticate(service *application.AuthService) *Authenticate {
	return &Authenticate{service: service}
}

// WithAPIClients enables X-API-Key authentication for scoped machine clients (SEC-03).
func (m *Authenticate) WithAPIClients(apiClients *application.APIClientService) *Authenticate {
	m.apiClients = apiClients
	return m
}

func (m *Authenticate) Signature() string {
	return "authenticate"
}

func (m *Authenticate) Handle(ctx http.Context) {
	if token, ok := auth.BearerToken(ctx.Request().Header("Authorization")); ok {
		vt, err := auth.Verify(ctx, token)
		if err != nil {
			_ = responses.Unauthenticated(ctx).Abort()
			return
		}

		principal, err := m.service.PrincipalForToken(ctx.Context(), vt.UserID, vt.TokenID, vt.TokenVersion, vt.IssuedAt)
		switch {
		case errors.Is(err, application.ErrUnauthenticated):
			_ = responses.Unauthenticated(ctx).Abort()
			return
		case err != nil:
			logging.Default().Error(ctx.Context(), "authenticate: resolve principal failed", err)
			_ = responses.Internal(ctx).Abort()
			return
		}

		ctx.WithValue(ctxkeys.Principal, principal)
		ctx.WithValue(ctxkeys.ActorID, principal.UserID)
		ctx.WithValue(ctxkeys.TokenID, vt.TokenID)
		ctx.WithValue(ctxkeys.TokenExpiresAt, vt.ExpiresAt)
		ctx.Request().Next()
		return
	}

	if apiKey := strings.TrimSpace(ctx.Request().Header("X-API-Key")); apiKey != "" && m.apiClients != nil {
		principal, err := m.apiClients.AuthenticateKey(ctx.Context(), apiKey)
		switch {
		case errors.Is(err, application.ErrUnauthenticated):
			_ = responses.Unauthenticated(ctx).Abort()
			return
		case err != nil:
			logging.Default().Error(ctx.Context(), "authenticate: api key lookup failed", err)
			_ = responses.Internal(ctx).Abort()
			return
		}
		ctx.WithValue(ctxkeys.Principal, principal)
		ctx.WithValue(ctxkeys.ActorID, principal.UserID)
		ctx.Request().Next()
		return
	}

	_ = responses.Unauthenticated(ctx).Abort()
}
