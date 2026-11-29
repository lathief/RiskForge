// Package infrastructure holds the Goravel/PostgreSQL adapters for the identity module.
package infrastructure

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/lathief/RiskForge/app/modules/identity/application"
	"github.com/lathief/RiskForge/app/modules/identity/domain"
	"github.com/lathief/RiskForge/app/platform/database"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// userRow is one user with its roles and approval scopes as JSON arrays of codes.
type userRow struct {
	ID           string `db:"id"`
	Username     string `db:"username"`
	PasswordHash string `db:"password_hash"`
	Active       bool   `db:"active"`
	Roles        string `db:"roles"`
	Scopes       string `db:"scopes"`
}

// selectUser loads a user, its roles, and its approval scopes in one statement (REL-08): the
// caller is loaded on every authenticated request, and three sequential round trips were most of
// the cost of a cheap request. The roles and scopes are aggregated in subqueries, so the user row
// is never multiplied, and as JSON, so no code can be confused with a separator. The statement
// reads the current rows every time: a role change or a disabled account applies to the next
// request (ADR 0020), exactly as before.
const selectUser = `SELECT u.id::text AS id, u.username, u.password_hash, u.active,
	COALESCE((SELECT json_agg(r.role_code ORDER BY r.role_code)
	            FROM identity.user_roles r WHERE r.user_id = u.id)::text, '[]') AS roles,
	COALESCE((SELECT json_agg(s.scope_code ORDER BY s.scope_code)
	            FROM identity.user_approval_scopes s WHERE s.user_id = u.id)::text, '[]') AS scopes
	FROM identity.users u`

// UserRepository reads identity.users, identity.user_roles, and identity.user_approval_scopes.
type UserRepository struct {
	db *database.Manager
}

var _ application.UserRepository = (*UserRepository)(nil)

func NewUserRepository(db *database.Manager) *UserRepository {
	return &UserRepository{db: db}
}

func (r *UserRepository) FindByUsername(ctx context.Context, username string) (domain.User, error) {
	var rows []userRow
	err := r.db.Querier(ctx).Select(&rows, selectUser+` WHERE lower(u.username) = lower($1) LIMIT 1`, username)
	return assemble(rows, err)
}

func (r *UserRepository) FindByID(ctx context.Context, id string) (domain.User, error) {
	if !uuidPattern.MatchString(id) {
		return domain.User{}, application.ErrUserNotFound
	}
	var rows []userRow
	err := r.db.Querier(ctx).Select(&rows, selectUser+` WHERE u.id = $1::uuid`, id)
	return assemble(rows, err)
}

func assemble(rows []userRow, err error) (domain.User, error) {
	if err != nil {
		return domain.User{}, err
	}
	if len(rows) == 0 {
		return domain.User{}, application.ErrUserNotFound
	}
	row := rows[0]

	var codes []string
	if err := json.Unmarshal([]byte(row.Roles), &codes); err != nil {
		return domain.User{}, fmt.Errorf("user %s: roles: %w", row.ID, err)
	}
	roles := make([]domain.Role, 0, len(codes))
	for _, code := range codes {
		role, err := domain.ParseRole(code)
		if err != nil {
			return domain.User{}, fmt.Errorf("user %s: %w", row.ID, err)
		}
		roles = append(roles, role)
	}

	var scopeCodes []string
	if err := json.Unmarshal([]byte(row.Scopes), &scopeCodes); err != nil {
		return domain.User{}, fmt.Errorf("user %s: approval scopes: %w", row.ID, err)
	}
	scopes := make([]domain.ApprovalScope, 0, len(scopeCodes))
	for _, code := range scopeCodes {
		scope, ok := domain.ParseApprovalScope(code)
		if !ok {
			return domain.User{}, fmt.Errorf("user %s: unknown approval scope %q", row.ID, code)
		}
		scopes = append(scopes, scope)
	}
	return domain.User{
		ID:             row.ID,
		Username:       row.Username,
		PasswordHash:   row.PasswordHash,
		Active:         row.Active,
		Roles:          roles,
		ApprovalScopes: scopes,
	}, nil
}
