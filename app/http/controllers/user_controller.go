package controllers

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/goravel/framework/contracts/http"

	"github.com/lathief/RiskForge/app/http/responses"
	"github.com/lathief/RiskForge/app/modules/identity/application"
	"github.com/lathief/RiskForge/app/modules/identity/domain"
	"github.com/lathief/RiskForge/app/platform/logging"
)

const (
	codeUserNotFound           = "USER_NOT_FOUND"
	codeUsernameTaken          = "USERNAME_TAKEN"
	codeRoleSoDConflict        = "ROLE_SOD_CONFLICT"
	codeUserSelfModification   = "USER_SELF_MODIFICATION"
	codeLastAdminProtected     = "LAST_ADMIN_PROTECTED"
	codeUserManagedByAPIClient = "USER_MANAGED_BY_API_CLIENT"
)

// UserController serves ADMIN user, role, and approval-scope management (FEAT-01).
type UserController struct {
	service *application.UserService
}

func NewUserController(service *application.UserService) *UserController {
	return &UserController{service: service}
}

type userResponse struct {
	ID                  string   `json:"id"`
	Username            string   `json:"username"`
	Active              bool     `json:"active"`
	Roles               []string `json:"roles"`
	ApprovalScopes      []string `json:"approval_scopes"`
	FailedLoginAttempts int      `json:"failed_login_attempts"`
	LockedUntil         *string  `json:"locked_until"`
	CreatedAt           string   `json:"created_at"`
	UpdatedAt           string   `json:"updated_at"`
}

func toUserResponse(u domain.User) userResponse {
	var lockedUntil *string
	if u.LockedUntil != nil {
		s := u.LockedUntil.UTC().Format(time.RFC3339)
		lockedUntil = &s
	}
	return userResponse{
		ID:                  u.ID,
		Username:            u.Username,
		Active:              u.Active,
		Roles:               roleCodes(u.Roles),
		ApprovalScopes:      scopeCodes(u.ApprovalScopes),
		FailedLoginAttempts: u.FailedLoginAttempts,
		LockedUntil:         lockedUntil,
		CreatedAt:           u.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:           u.UpdatedAt.UTC().Format(time.RFC3339),
	}
}

// Index lists users: ?page=1&per_page=20&active=true&role=RISK_ANALYST&search=demo
func (c *UserController) Index(ctx http.Context) http.Response {
	var details []responses.Detail
	filter := application.UserListFilter{}
	var ok bool
	if filter.Page, ok = queryInt(ctx, "page", 1); !ok || filter.Page > application.MaxPage {
		details = append(details, responses.Detail{Field: "page", Issue: "must_be_between_1_and_10000"})
	}
	if filter.PerPage, ok = queryInt(ctx, "per_page", application.DefaultPerPage); !ok || filter.PerPage > application.MaxPerPage {
		details = append(details, responses.Detail{Field: "per_page", Issue: "must_be_between_1_and_100"})
	}
	if raw := ctx.Request().Query("active"); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			details = append(details, responses.Detail{Field: "active", Issue: "must_be_boolean"})
		} else {
			filter.Active = &b
		}
	}
	if raw := ctx.Request().Query("role"); raw != "" {
		r, err := domain.ParseRole(raw)
		if err != nil {
			details = append(details, responses.Detail{Field: "role", Issue: "invalid_value"})
		} else {
			filter.Role = &r
		}
	}
	if raw := ctx.Request().Query("search"); raw != "" {
		if len(raw) > maxUsernameLength || strings.ContainsRune(raw, '\x00') {
			details = append(details, responses.Detail{Field: "search", Issue: "invalid_format"})
		} else {
			filter.Search = raw
		}
	}
	if len(details) > 0 {
		return responses.ValidationError(ctx, "invalid query parameters", details...)
	}

	page, err := c.service.List(ctx.Context(), filter)
	if err != nil {
		logging.Default().Error(ctx.Context(), "users: list failed", err)
		return responses.Internal(ctx)
	}
	data := make([]userResponse, 0, len(page.Items))
	for _, u := range page.Items {
		data = append(data, toUserResponse(u))
	}
	return ctx.Response().Json(http.StatusOK, http.Json{
		"data": data,
		"meta": http.Json{"page": page.Page, "per_page": page.PerPage, "total": page.Total},
	})
}

// Store creates a new user with roles and optional approval scopes.
func (c *UserController) Store(ctx http.Context) http.Response {
	body, resp := bindObject(ctx, map[string]bool{
		"username": true, "password": true, "active": true, "roles": true, "approval_scopes": true,
	})
	if resp != nil {
		return resp
	}
	var details []responses.Detail
	username, _ := stringField(body, "username", &details)
	password, _ := stringField(body, "password", &details)
	active := true
	if b := boolField(body, "active", &details); b != nil {
		active = *b
	}
	roles, _ := stringSliceField(body, "roles", &details)
	scopes, _ := stringSliceField(body, "approval_scopes", &details)
	if len(details) > 0 {
		return responses.ValidationError(ctx, "invalid user", details...)
	}

	created, err := c.service.Create(ctx.Context(), actorID(ctx), application.CreateUserInput{
		Username:       username,
		Password:       password,
		Active:         active,
		Roles:          roles,
		ApprovalScopes: scopes,
	})
	if err != nil {
		return c.serviceError(ctx, "create", err)
	}
	ctx.Response().Header("Location", "/api/v1/users/"+created.ID)
	return ctx.Response().Json(http.StatusCreated, toUserResponse(created))
}

// Show returns a single user by ID.
func (c *UserController) Show(ctx http.Context) http.Response {
	u, err := c.service.Get(ctx.Context(), ctx.Request().Route("user_id"))
	if err != nil {
		return c.serviceError(ctx, "show", err)
	}
	return ctx.Response().Json(http.StatusOK, toUserResponse(u))
}

// Update modifies a user's active status, password, lockout state, or revokes all active sessions.
func (c *UserController) Update(ctx http.Context) http.Response {
	body, resp := bindObject(ctx, map[string]bool{
		"active": true, "password": true, "unlock": true, "revoke_sessions": true,
	})
	if resp != nil {
		return resp
	}
	var details []responses.Detail
	in := application.UpdateUserInput{
		Active: boolField(body, "active", &details),
	}
	if pw, ok := stringField(body, "password", &details); ok {
		in.Password = &pw
	}
	if b := boolField(body, "unlock", &details); b != nil {
		in.Unlock = *b
	}
	if b := boolField(body, "revoke_sessions", &details); b != nil {
		in.RevokeSessions = *b
	}
	if len(details) > 0 {
		return responses.ValidationError(ctx, "invalid user update", details...)
	}

	updated, err := c.service.Update(ctx.Context(), actorID(ctx), ctx.Request().Route("user_id"), in)
	if err != nil {
		return c.serviceError(ctx, "update", err)
	}
	return ctx.Response().Json(http.StatusOK, toUserResponse(updated))
}

// ReplaceRoles replaces the user's role assignments while enforcing Segregation of Duties.
func (c *UserController) ReplaceRoles(ctx http.Context) http.Response {
	body, resp := bindObject(ctx, map[string]bool{"roles": true})
	if resp != nil {
		return resp
	}
	var details []responses.Detail
	roles, present := stringSliceField(body, "roles", &details)
	if !present && len(details) == 0 {
		details = append(details, responses.Detail{Field: "roles", Issue: "required"})
	}
	if len(details) > 0 {
		return responses.ValidationError(ctx, "invalid role assignment", details...)
	}

	updated, err := c.service.ReplaceRoles(ctx.Context(), actorID(ctx), ctx.Request().Route("user_id"), roles)
	if err != nil {
		return c.serviceError(ctx, "replace_roles", err)
	}
	return ctx.Response().Json(http.StatusOK, toUserResponse(updated))
}

// ReplaceApprovalScopes replaces the user's approval scopes (requires RISK_APPROVER role).
func (c *UserController) ReplaceApprovalScopes(ctx http.Context) http.Response {
	body, resp := bindObject(ctx, map[string]bool{"approval_scopes": true})
	if resp != nil {
		return resp
	}
	var details []responses.Detail
	scopes, present := stringSliceField(body, "approval_scopes", &details)
	if !present && len(details) == 0 {
		details = append(details, responses.Detail{Field: "approval_scopes", Issue: "required"})
	}
	if len(details) > 0 {
		return responses.ValidationError(ctx, "invalid approval scopes", details...)
	}

	updated, err := c.service.ReplaceApprovalScopes(ctx.Context(), actorID(ctx), ctx.Request().Route("user_id"), scopes)
	if err != nil {
		return c.serviceError(ctx, "replace_approval_scopes", err)
	}
	return ctx.Response().Json(http.StatusOK, toUserResponse(updated))
}

func (c *UserController) serviceError(ctx http.Context, op string, err error) http.Response {
	var (
		verr *domain.ValidationError
		sod  *domain.SoDConflictError
	)
	switch {
	case errors.As(err, &verr):
		details := make([]responses.Detail, 0, len(verr.Fields))
		for _, f := range verr.Fields {
			details = append(details, responses.Detail{Field: f.Field, Issue: f.Issue, Message: f.Message})
		}
		return responses.ValidationError(ctx, "invalid user request", details...)
	case errors.As(err, &sod):
		return responses.Conflict(ctx, codeRoleSoDConflict, sod.Message)
	case errors.Is(err, application.ErrUserNotFound):
		return responses.NotFound(ctx, codeUserNotFound, "user not found")
	case errors.Is(err, application.ErrUsernameTaken):
		return responses.Conflict(ctx, codeUsernameTaken, "a user with this username already exists")
	case errors.Is(err, application.ErrSelfModification):
		return responses.Conflict(ctx, codeUserSelfModification, err.Error())
	case errors.Is(err, application.ErrLastAdmin):
		return responses.Conflict(ctx, codeLastAdminProtected, err.Error())
	case errors.Is(err, application.ErrServiceUserManagedByAPIClient):
		return responses.Conflict(ctx, codeUserManagedByAPIClient, err.Error())
	case errors.Is(err, application.ErrBusy):
		return responses.ServiceBusy(ctx, "1")
	default:
		logging.Default().Error(ctx.Context(), "users: "+op+" failed", err)
		return responses.Internal(ctx)
	}
}

func stringSliceField(body map[string]any, key string, details *[]responses.Detail) ([]string, bool) {
	raw, present := body[key]
	if !present || raw == nil {
		return nil, false
	}
	arr, ok := raw.([]any)
	if !ok {
		*details = append(*details, responses.Detail{Field: key, Issue: "must_be_array"})
		return nil, true
	}
	out := make([]string, 0, len(arr))
	for i, elem := range arr {
		s, ok := elem.(string)
		if !ok {
			*details = append(*details, responses.Detail{Field: fmt.Sprintf("%s[%d]", key, i), Issue: "must_be_string"})
			continue
		}
		out = append(out, s)
	}
	return out, true
}
