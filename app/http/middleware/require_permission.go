package middleware

import (
	"context"
	"strings"
	"sync"

	"github.com/goravel/framework/contracts/http"

	"github.com/lathief/RiskForge/app/http/auth"
	"github.com/lathief/RiskForge/app/http/responses"
	"github.com/lathief/RiskForge/app/modules/identity/domain"
)

// AccessDeniedHook is invoked on every 403 Forbidden decision (SEC-18) so authorization
// denials are recorded in the append-only audit log.
type AccessDeniedHook func(ctx context.Context, actorID, method, path, requiredPermission string)

var (
	accessDeniedMu   sync.RWMutex
	accessDeniedHook AccessDeniedHook
)

// SetAccessDeniedHook registers the audit hook called on 403 authorization denials.
func SetAccessDeniedHook(fn AccessDeniedHook) {
	accessDeniedMu.Lock()
	defer accessDeniedMu.Unlock()
	accessDeniedHook = fn
}

func recordAccessDenied(ctx http.Context, principal domain.Principal, required string) {
	accessDeniedMu.RLock()
	fn := accessDeniedHook
	accessDeniedMu.RUnlock()
	if fn == nil {
		return
	}
	fn(ctx.Context(), principal.UserID, ctx.Request().Method(), ctx.Request().Path(), required)
}

// RequirePermission allows the request only if the caller holds the permission.
// It must run after Authenticate; a request without a principal is treated as unauthenticated
// (fail closed), so a misconfigured route can never be open.
type RequirePermission struct {
	permission domain.Permission
}

func NewRequirePermission(p domain.Permission) *RequirePermission {
	return &RequirePermission{permission: p}
}

func (m *RequirePermission) Signature() string {
	return "require_permission:" + string(m.permission)
}

func (m *RequirePermission) Handle(ctx http.Context) {
	principal, ok := auth.PrincipalFrom(ctx)
	if !ok {
		_ = responses.Unauthenticated(ctx).Abort()
		return
	}
	if !principal.Can(m.permission) {
		recordAccessDenied(ctx, principal, string(m.permission))
		_ = responses.Forbidden(ctx).Abort()
		return
	}
	ctx.Request().Next()
}

// RequireAnyPermission allows the request if the caller holds at least one of the permissions.
// It is for reads that several duties need, such as an approval workflow, which the admin who
// configures it (workflow:manage) and the approvers and auditors (approval:read) all read.
type RequireAnyPermission struct {
	permissions []domain.Permission
}

func NewRequireAnyPermission(ps ...domain.Permission) *RequireAnyPermission {
	return &RequireAnyPermission{permissions: ps}
}

func (m *RequireAnyPermission) Signature() string {
	sig := "require_any_permission"
	for _, p := range m.permissions {
		sig += ":" + string(p)
	}
	return sig
}

func (m *RequireAnyPermission) Handle(ctx http.Context) {
	principal, ok := auth.PrincipalFrom(ctx)
	if !ok {
		_ = responses.Unauthenticated(ctx).Abort()
		return
	}
	for _, p := range m.permissions {
		if principal.Can(p) {
			ctx.Request().Next()
			return
		}
	}
	perms := make([]string, 0, len(m.permissions))
	for _, p := range m.permissions {
		perms = append(perms, string(p))
	}
	recordAccessDenied(ctx, principal, strings.Join(perms, ","))
	_ = responses.Forbidden(ctx).Abort()
}
