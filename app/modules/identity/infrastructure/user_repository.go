// Package infrastructure holds the Goravel/PostgreSQL adapters for the identity module.
package infrastructure

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/lathief/RiskForge/app/modules/identity/application"
	"github.com/lathief/RiskForge/app/modules/identity/domain"
	"github.com/lathief/RiskForge/app/platform/database"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// userRow is one user with its roles and approval scopes as JSON arrays of codes.
type userRow struct {
	ID                  string     `db:"id"`
	Username            string     `db:"username"`
	PasswordHash        string     `db:"password_hash"`
	Active              bool       `db:"active"`
	TokenVersion        int64      `db:"token_version"`
	TokensValidAfter    *time.Time `db:"tokens_valid_after"`
	FailedLoginAttempts int        `db:"failed_login_attempts"`
	LockedUntil         *time.Time `db:"locked_until"`
	CreatedAt           time.Time  `db:"created_at"`
	UpdatedAt           time.Time  `db:"updated_at"`
	Roles               string     `db:"roles"`
	Scopes              string     `db:"scopes"`
	TokenRevoked        bool       `db:"token_revoked"`
}

// selectUser loads a user, its roles, and its approval scopes in one statement (REL-08).
const selectUserColumns = `u.id::text AS id, u.username, u.password_hash, u.active,
	u.token_version, u.tokens_valid_after, u.failed_login_attempts, u.locked_until,
	u.created_at, u.updated_at,
	COALESCE((SELECT json_agg(r.role_code ORDER BY r.role_code)
	            FROM identity.user_roles r WHERE r.user_id = u.id)::text, '[]') AS roles,
	COALESCE((SELECT json_agg(s.scope_code ORDER BY s.scope_code)
	            FROM identity.user_approval_scopes s WHERE s.user_id = u.id)::text, '[]') AS scopes`

const selectUser = `SELECT ` + selectUserColumns + `, FALSE AS token_revoked FROM identity.users u`

const selectUserForToken = `SELECT ` + selectUserColumns + `,
	($2::text <> '' AND EXISTS (
		SELECT 1 FROM identity.revoked_tokens rt
		 WHERE rt.token_id = $2::text AND rt.expires_at > now()
	)) AS token_revoked
	FROM identity.users u`

// UserRepository reads and writes identity.users, roles, approval scopes, and sessions.
type UserRepository struct {
	db *database.Manager
}

var (
	_ application.UserRepository      = (*UserRepository)(nil)
	_ application.SessionRepository   = (*UserRepository)(nil)
	_ application.UserAdminRepository = (*UserRepository)(nil)
)

func NewUserRepository(db *database.Manager) *UserRepository {
	return &UserRepository{db: db}
}

func (r *UserRepository) FindByUsername(ctx context.Context, username string) (domain.User, error) {
	var rows []userRow
	err := r.db.Querier(ctx).Select(&rows, selectUser+` WHERE lower(u.username) = lower($1) LIMIT 1`, username)
	return assembleOne(rows, err)
}

func (r *UserRepository) FindByID(ctx context.Context, id string) (domain.User, error) {
	if !uuidPattern.MatchString(id) {
		return domain.User{}, application.ErrUserNotFound
	}
	var rows []userRow
	err := r.db.Querier(ctx).Select(&rows, selectUser+` WHERE u.id = $1::uuid`, id)
	return assembleOne(rows, err)
}

func (r *UserRepository) FindByIDForUpdate(ctx context.Context, id string) (domain.User, error) {
	if !uuidPattern.MatchString(id) {
		return domain.User{}, application.ErrUserNotFound
	}
	var locked []string
	if err := r.db.Querier(ctx).Select(&locked, `SELECT id::text FROM identity.users WHERE id = $1::uuid FOR UPDATE`, id); err != nil {
		return domain.User{}, err
	}
	if len(locked) == 0 {
		return domain.User{}, application.ErrUserNotFound
	}
	return r.FindByID(ctx, id)
}

func (r *UserRepository) IsAPIClientUser(ctx context.Context, userID string) (bool, error) {
	if !uuidPattern.MatchString(userID) {
		return false, nil
	}
	var exists []bool
	if err := r.db.Querier(ctx).Select(&exists,
		`SELECT EXISTS (SELECT 1 FROM identity.api_clients WHERE user_id = $1::uuid)`, userID); err != nil {
		return false, err
	}
	return len(exists) > 0 && exists[0], nil
}

// LockAdmins serializes admin deactivation and demotion across transactions so two
// concurrent admins cannot observe count=2 and both remove ADMIN privileges.
func (r *UserRepository) LockAdmins(ctx context.Context) error {
	var ok []int
	return r.db.Querier(ctx).Select(&ok, `SELECT 1 FROM (SELECT pg_advisory_xact_lock(hashtext('identity.admins'))) _`)
}

// FindForToken loads the user and checks token revocation in a single SQL statement (REL-08).
func (r *UserRepository) FindForToken(ctx context.Context, userID, tokenID string) (domain.User, bool, error) {
	if !uuidPattern.MatchString(userID) {
		return domain.User{}, false, application.ErrUserNotFound
	}
	var rows []userRow
	err := r.db.Querier(ctx).Select(&rows, selectUserForToken+` WHERE u.id = $1::uuid`, userID, tokenID)
	u, err := assembleOne(rows, err)
	if err != nil {
		return domain.User{}, false, err
	}
	return u, rows[0].TokenRevoked, nil
}

type loginFailureRow struct {
	FailedLoginAttempts int        `db:"failed_login_attempts"`
	LockedUntil         *time.Time `db:"locked_until"`
}

func (r *UserRepository) RecordLoginFailure(ctx context.Context, userID string, threshold int, now time.Time, baseDur, maxDur time.Duration) (int, *time.Time, error) {
	baseSec := baseDur.Seconds()
	if baseSec <= 0 {
		baseSec = 30
	}
	maxSec := maxDur.Seconds()
	if maxSec < baseSec {
		maxSec = baseSec
	}
	var rows []loginFailureRow
	err := r.db.Querier(ctx).Select(&rows,
		`UPDATE identity.users
		    SET failed_login_attempts = CASE
		          WHEN locked_until IS NOT NULL AND locked_until > $3::timestamptz THEN failed_login_attempts
		          ELSE failed_login_attempts + 1
		        END,
		        locked_until = CASE
		          WHEN locked_until IS NOT NULL AND locked_until > $3::timestamptz THEN locked_until
		          WHEN $2 > 0 AND failed_login_attempts + 1 >= $2 THEN
		            GREATEST(
		              COALESCE(locked_until, '-infinity'::timestamptz),
		              $3::timestamptz + make_interval(secs => LEAST($5::double precision, $4::double precision * power(2::double precision, LEAST((failed_login_attempts + 1) - $2, 20))))
		            )
		          ELSE locked_until
		        END,
		        updated_at = now()
		  WHERE id = $1::uuid
		  RETURNING failed_login_attempts, locked_until`,
		userID, threshold, now.UTC(), baseSec, maxSec)
	if err != nil {
		return 0, nil, err
	}
	if len(rows) == 0 {
		return 0, nil, application.ErrUserNotFound
	}
	return rows[0].FailedLoginAttempts, rows[0].LockedUntil, nil
}

func (r *UserRepository) ResetLoginFailures(ctx context.Context, userID string) error {
	return r.db.Querier(ctx).Statement(
		`UPDATE identity.users
		    SET failed_login_attempts = 0,
		        locked_until = NULL,
		        updated_at = now()
		  WHERE id = $1::uuid`,
		userID)
}

func (r *UserRepository) RevokeAccessToken(ctx context.Context, tokenID, userID string, expiresAt time.Time) error {
	q := r.db.Querier(ctx)
	if err := q.Statement(
		`INSERT INTO identity.revoked_tokens (token_id, user_id, expires_at)
		 VALUES ($1, $2::uuid, $3)
		 ON CONFLICT (token_id) DO NOTHING`,
		tokenID, userID, expiresAt); err != nil {
		return err
	}
	// Opportunistically purge expired rows to keep the table bounded.
	return q.Statement(`DELETE FROM identity.revoked_tokens WHERE expires_at <= now()`)
}

func (r *UserRepository) InsertRefreshToken(ctx context.Context, userID, tokenHash string, expiresAt time.Time) error {
	return r.db.Querier(ctx).Statement(
		`INSERT INTO identity.refresh_tokens (user_id, token_hash, expires_at)
		 VALUES ($1::uuid, $2, $3)`,
		userID, tokenHash, expiresAt)
}

type refreshTokenRow struct {
	ID        string     `db:"id"`
	UserID    string     `db:"user_id"`
	ExpiresAt time.Time  `db:"expires_at"`
	RevokedAt *time.Time `db:"revoked_at"`
}

func (r *UserRepository) FindRefreshTokenByHashForUpdate(ctx context.Context, tokenHash string) (application.RefreshTokenRecord, error) {
	var rows []refreshTokenRow
	err := r.db.Querier(ctx).Select(&rows,
		`SELECT id::text AS id, user_id::text AS user_id, expires_at, revoked_at
		   FROM identity.refresh_tokens
		  WHERE token_hash = $1
		    FOR UPDATE`,
		tokenHash)
	if err != nil {
		return application.RefreshTokenRecord{}, err
	}
	if len(rows) == 0 {
		return application.RefreshTokenRecord{}, application.ErrUnauthenticated
	}
	row := rows[0]
	return application.RefreshTokenRecord{
		ID: row.ID, UserID: row.UserID, ExpiresAt: row.ExpiresAt, RevokedAt: row.RevokedAt,
	}, nil
}

func (r *UserRepository) RevokeRefreshTokenByID(ctx context.Context, id string) error {
	return r.db.Querier(ctx).Statement(
		`UPDATE identity.refresh_tokens SET revoked_at = now() WHERE id = $1::uuid AND revoked_at IS NULL`, id)
}

func (r *UserRepository) RevokeRefreshTokenByHash(ctx context.Context, userID, tokenHash string) error {
	return r.db.Querier(ctx).Statement(
		`UPDATE identity.refresh_tokens SET revoked_at = now()
		  WHERE user_id = $1::uuid AND token_hash = $2 AND revoked_at IS NULL`,
		userID, tokenHash)
}

func (r *UserRepository) RevokeAllSessions(ctx context.Context, userID string, validAfter time.Time) error {
	q := r.db.Querier(ctx)
	if err := q.Statement(
		`UPDATE identity.users
		    SET token_version = token_version + 1,
		        tokens_valid_after = $2,
		        updated_at = now()
		  WHERE id = $1::uuid`,
		userID, validAfter); err != nil {
		return err
	}
	return q.Statement(
		`UPDATE identity.refresh_tokens SET revoked_at = now() WHERE user_id = $1::uuid AND revoked_at IS NULL`,
		userID)
}

func (r *UserRepository) List(ctx context.Context, f application.UserListFilter) ([]domain.User, int64, error) {
	var (
		activeArg any
		roleArg   any
		searchArg any
	)
	if f.Active != nil {
		activeArg = *f.Active
	}
	if f.Role != nil {
		roleArg = string(*f.Role)
	}
	if f.Search != "" {
		escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(f.Search)
		searchArg = "%" + escaped + "%"
	}
	const where = ` WHERE ($1::boolean IS NULL OR u.active = $1::boolean)
	   AND ($2::text IS NULL OR EXISTS (SELECT 1 FROM identity.user_roles ur WHERE ur.user_id = u.id AND ur.role_code = $2::text))
	   AND ($3::text IS NULL OR u.username ILIKE $3::text ESCAPE '\')`

	q := r.db.Querier(ctx)
	var totals []int64
	if err := q.Select(&totals, `SELECT COUNT(*) FROM identity.users u`+where, activeArg, roleArg, searchArg); err != nil {
		return nil, 0, err
	}
	var rows []userRow
	if err := q.Select(&rows,
		selectUser+where+` ORDER BY lower(u.username) ASC, u.id ASC LIMIT $4 OFFSET $5`,
		activeArg, roleArg, searchArg, f.PerPage, (f.Page-1)*f.PerPage); err != nil {
		return nil, 0, err
	}
	items := make([]domain.User, 0, len(rows))
	for _, row := range rows {
		u, err := rowToUser(row)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, u)
	}
	return items, totals[0], nil
}

func (r *UserRepository) Insert(ctx context.Context, username, passwordHash string, active bool, roles []domain.Role, scopes []domain.ApprovalScope) (domain.User, error) {
	q := r.db.Querier(ctx)
	var ids []string
	if err := q.Select(&ids,
		`INSERT INTO identity.users (username, password_hash, active)
		 VALUES ($1, $2, $3)
		 ON CONFLICT (lower(username)) DO NOTHING
		 RETURNING id::text`,
		username, passwordHash, active); err != nil {
		return domain.User{}, err
	}
	if len(ids) == 0 {
		return domain.User{}, application.ErrUsernameTaken
	}
	id := ids[0]
	for _, role := range roles {
		if err := q.Statement(
			`INSERT INTO identity.user_roles (user_id, role_code) VALUES ($1::uuid, $2)`,
			id, string(role)); err != nil {
			return domain.User{}, err
		}
	}
	for _, scope := range scopes {
		if err := q.Statement(
			`INSERT INTO identity.user_approval_scopes (user_id, scope_code) VALUES ($1::uuid, $2)`,
			id, string(scope)); err != nil {
			return domain.User{}, err
		}
	}
	return r.FindByID(ctx, id)
}

func (r *UserRepository) UpdateLifecycle(ctx context.Context, id string, active bool, passwordHash *string, unlock bool, revokeSessions bool, now time.Time) (domain.User, error) {
	q := r.db.Querier(ctx)
	var (
		pwArg      any
		validAfter any
	)
	if passwordHash != nil {
		pwArg = *passwordHash
	}
	if revokeSessions {
		validAfter = now
	}
	if err := q.Statement(
		`UPDATE identity.users
		    SET active = $2,
		        password_hash = COALESCE($3::text, password_hash),
		        failed_login_attempts = CASE WHEN $4::boolean THEN 0 ELSE failed_login_attempts END,
		        locked_until = CASE WHEN $4::boolean THEN NULL ELSE locked_until END,
		        token_version = CASE WHEN $5::boolean THEN token_version + 1 ELSE token_version END,
		        tokens_valid_after = CASE WHEN $5::boolean THEN $6::timestamptz ELSE tokens_valid_after END,
		        updated_at = now()
		  WHERE id = $1::uuid`,
		id, active, pwArg, unlock, revokeSessions, validAfter); err != nil {
		return domain.User{}, err
	}
	if revokeSessions {
		if err := q.Statement(
			`UPDATE identity.refresh_tokens SET revoked_at = now() WHERE user_id = $1::uuid AND revoked_at IS NULL`,
			id); err != nil {
			return domain.User{}, err
		}
	}
	return r.FindByID(ctx, id)
}

func (r *UserRepository) ReplaceRoles(ctx context.Context, id string, roles []domain.Role, clearScopes bool) (domain.User, error) {
	q := r.db.Querier(ctx)
	if err := q.Statement(`DELETE FROM identity.user_roles WHERE user_id = $1::uuid`, id); err != nil {
		return domain.User{}, err
	}
	for _, role := range roles {
		if err := q.Statement(
			`INSERT INTO identity.user_roles (user_id, role_code) VALUES ($1::uuid, $2)`,
			id, string(role)); err != nil {
			return domain.User{}, err
		}
	}
	if clearScopes {
		if err := q.Statement(`DELETE FROM identity.user_approval_scopes WHERE user_id = $1::uuid`, id); err != nil {
			return domain.User{}, err
		}
	}
	if err := q.Statement(`UPDATE identity.users SET updated_at = now() WHERE id = $1::uuid`, id); err != nil {
		return domain.User{}, err
	}
	return r.FindByID(ctx, id)
}

func (r *UserRepository) ReplaceApprovalScopes(ctx context.Context, id string, scopes []domain.ApprovalScope) (domain.User, error) {
	q := r.db.Querier(ctx)
	if err := q.Statement(`DELETE FROM identity.user_approval_scopes WHERE user_id = $1::uuid`, id); err != nil {
		return domain.User{}, err
	}
	for _, scope := range scopes {
		if err := q.Statement(
			`INSERT INTO identity.user_approval_scopes (user_id, scope_code) VALUES ($1::uuid, $2)`,
			id, string(scope)); err != nil {
			return domain.User{}, err
		}
	}
	if err := q.Statement(`UPDATE identity.users SET updated_at = now() WHERE id = $1::uuid`, id); err != nil {
		return domain.User{}, err
	}
	return r.FindByID(ctx, id)
}

func (r *UserRepository) CountActiveAdmins(ctx context.Context) (int, error) {
	var counts []int
	err := r.db.Querier(ctx).Select(&counts,
		`SELECT COUNT(*)::int
		   FROM identity.users u
		   JOIN identity.user_roles r ON r.user_id = u.id
		  WHERE u.active = TRUE AND r.role_code = 'ADMIN'`)
	if err != nil {
		return 0, err
	}
	if len(counts) == 0 {
		return 0, nil
	}
	return counts[0], nil
}

func assembleOne(rows []userRow, err error) (domain.User, error) {
	if err != nil {
		return domain.User{}, err
	}
	if len(rows) == 0 {
		return domain.User{}, application.ErrUserNotFound
	}
	return rowToUser(rows[0])
}

func rowToUser(row userRow) (domain.User, error) {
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
		ID:                  row.ID,
		Username:            row.Username,
		PasswordHash:        row.PasswordHash,
		Active:              row.Active,
		Roles:               roles,
		ApprovalScopes:      scopes,
		TokenVersion:        row.TokenVersion,
		TokensValidAfter:    row.TokensValidAfter,
		FailedLoginAttempts: row.FailedLoginAttempts,
		LockedUntil:         row.LockedUntil,
		CreatedAt:           row.CreatedAt,
		UpdatedAt:           row.UpdatedAt,
	}, nil
}
