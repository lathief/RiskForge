package controllers

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/goravel/framework/contracts/http"

	"github.com/lathief/RiskForge/app/http/auth"
	"github.com/lathief/RiskForge/app/http/ctxkeys"
	"github.com/lathief/RiskForge/app/http/responses"
	"github.com/lathief/RiskForge/app/modules/identity/application"
	"github.com/lathief/RiskForge/app/modules/identity/domain"
	"github.com/lathief/RiskForge/app/platform/logging"
)

const (
	maxUsernameLength = 64
	maxPasswordLength = 72 // bcrypt rejects longer input; also bounds hashing work
)

type AuthController struct {
	service *application.AuthService
}

func NewAuthController(service *application.AuthService) *AuthController {
	return &AuthController{service: service}
}

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// Login exchanges username and password for a bearer access token and an opaque refresh token.
func (c *AuthController) Login(ctx http.Context) http.Response {
	var req loginRequest
	if err := ctx.Request().Bind(&req); err != nil {
		return responses.ValidationError(ctx, "request body must be valid JSON")
	}
	if details := validateLogin(req); len(details) > 0 {
		return responses.ValidationError(ctx, "username and password are required", details...)
	}

	principal, err := c.service.Authenticate(ctx.Context(), req.Username, req.Password)
	switch {
	case errors.Is(err, application.ErrInvalidCredentials):
		return responses.InvalidCredentials(ctx)
	case errors.Is(err, application.ErrBusy):
		// Hashing capacity is exhausted. Overload is never reported as wrong credentials.
		logging.Default().Warn(ctx.Context(), "login rejected: password hashing saturated", err)
		return responses.ServiceBusy(ctx, "1")
	case errors.Is(err, context.DeadlineExceeded):
		// The request deadline passed (while waiting for a hashing slot or in the database);
		// the driver has already answered the client with 408.
		logging.Default().Warn(ctx.Context(), "login aborted: request deadline exceeded", err)
		return responses.ServiceBusy(ctx, "1")
	case errors.Is(err, context.Canceled):
		logging.Default().Warn(ctx.Context(), "login aborted: request cancelled", err)
		return responses.ServiceBusy(ctx, "1")
	case err != nil:
		logging.Default().Error(ctx.Context(), "login: authenticate failed", err)
		return responses.Internal(ctx)
	}

	token, ttl, err := auth.Issue(ctx, principal.UserID, principal.TokenVersion)
	if err != nil {
		logging.Default().Error(ctx.Context(), "login: issue token failed", err)
		return responses.Internal(ctx)
	}
	refreshTTL := auth.RefreshTTL()
	refreshToken, err := c.service.IssueRefreshToken(ctx.Context(), principal.UserID, refreshTTL)
	if err != nil {
		logging.Default().Error(ctx.Context(), "login: issue refresh token failed", err)
		return responses.Internal(ctx)
	}

	ctx.Response().Header("Cache-Control", "no-store")
	payload := http.Json{
		"access_token": token,
		"token_type":   "Bearer",
		"expires_in":   int(ttl.Seconds()),
	}
	if refreshToken != "" {
		payload["refresh_token"] = refreshToken
		payload["refresh_expires_in"] = int(refreshTTL.Seconds())
	}
	return ctx.Response().Json(http.StatusOK, payload)
}

// Refresh rotates a valid refresh token and issues a fresh access token pair.
func (c *AuthController) Refresh(ctx http.Context) http.Response {
	body, resp := bindObject(ctx, map[string]bool{"refresh_token": true})
	if resp != nil {
		return resp
	}
	var details []responses.Detail
	rawToken, ok := stringField(body, "refresh_token", &details)
	if len(details) > 0 {
		return responses.ValidationError(ctx, "invalid refresh request", details...)
	}
	if !ok || strings.TrimSpace(rawToken) == "" {
		return responses.ValidationError(ctx, "refresh_token is required",
			responses.Detail{Field: "refresh_token", Issue: "required"})
	}

	refreshTTL := auth.RefreshTTL()
	principal, newRefresh, err := c.service.Refresh(ctx.Context(), rawToken, refreshTTL)
	switch {
	case errors.Is(err, application.ErrUnauthenticated):
		return responses.Unauthenticated(ctx)
	case err != nil:
		logging.Default().Error(ctx.Context(), "refresh: failed", err)
		return responses.Internal(ctx)
	}

	accessToken, ttl, err := auth.Issue(ctx, principal.UserID, principal.TokenVersion)
	if err != nil {
		logging.Default().Error(ctx.Context(), "refresh: issue token failed", err)
		return responses.Internal(ctx)
	}

	ctx.Response().Header("Cache-Control", "no-store")
	return ctx.Response().Json(http.StatusOK, http.Json{
		"access_token":       accessToken,
		"refresh_token":      newRefresh,
		"token_type":         "Bearer",
		"expires_in":         int(ttl.Seconds()),
		"refresh_expires_in": int(refreshTTL.Seconds()),
	})
}

// Logout revokes the caller's current access token (and optional refresh token),
// or all active sessions when {"all_sessions": true} is passed.
func (c *AuthController) Logout(ctx http.Context) http.Response {
	principal, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return responses.Unauthenticated(ctx)
	}
	var (
		refreshToken string
		allSessions  bool
	)
	if raw := ctx.Request().Origin().Body; raw != nil {
		// Allow an empty body; when a body is present, validate its JSON shape strictly.
		var body map[string]any
		if err := ctx.Request().Bind(&body); err == nil && body != nil {
			var details []responses.Detail
			for k := range body {
				if k != "refresh_token" && k != "all_sessions" {
					details = append(details, responses.Detail{Field: k, Issue: "not_allowed"})
				}
			}
			if rt, has := stringField(body, "refresh_token", &details); has {
				refreshToken = rt
			}
			if b := boolField(body, "all_sessions", &details); b != nil {
				allSessions = *b
			}
			if len(details) > 0 {
				return responses.ValidationError(ctx, "invalid logout request", details...)
			}
		}
	}

	tokenID, _ := ctx.Value(ctxkeys.TokenID).(string)
	expiresAt, _ := ctx.Value(ctxkeys.TokenExpiresAt).(time.Time)
	if err := c.service.Logout(ctx.Context(), principal.UserID, tokenID, expiresAt, refreshToken, allSessions); err != nil {
		logging.Default().Error(ctx.Context(), "logout: failed", err)
		return responses.Internal(ctx)
	}

	ctx.Response().Header("Cache-Control", "no-store")
	return ctx.Response().NoContent()
}

// Me returns the authenticated caller with the roles and permissions currently in effect.
func (c *AuthController) Me(ctx http.Context) http.Response {
	principal, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return responses.Unauthenticated(ctx)
	}
	return ctx.Response().Json(http.StatusOK, http.Json{
		"user_id":         principal.UserID,
		"username":        principal.Username,
		"roles":           roleCodes(principal.Roles),
		"permissions":     permissionCodes(principal.Permissions()),
		"approval_scopes": scopeCodes(principal.ApprovalScopes),
	})
}

func validateLogin(req loginRequest) []responses.Detail {
	var details []responses.Detail
	switch u := strings.TrimSpace(req.Username); {
	case u == "":
		details = append(details, responses.Detail{Field: "username", Issue: "required"})
	case len(u) > maxUsernameLength:
		details = append(details, responses.Detail{Field: "username", Issue: "too_long"})
	}
	switch {
	case req.Password == "":
		details = append(details, responses.Detail{Field: "password", Issue: "required"})
	case len(req.Password) > maxPasswordLength:
		details = append(details, responses.Detail{Field: "password", Issue: "too_long"})
	}
	return details
}

func roleCodes(roles []domain.Role) []string {
	out := make([]string, 0, len(roles))
	for _, r := range roles {
		out = append(out, string(r))
	}
	return out
}

func scopeCodes(scopes []domain.ApprovalScope) []string {
	out := make([]string, 0, len(scopes))
	for _, s := range scopes {
		out = append(out, string(s))
	}
	return out
}

func permissionCodes(perms []domain.Permission) []string {
	out := make([]string, 0, len(perms))
	for _, p := range perms {
		out = append(out, string(p))
	}
	return out
}
