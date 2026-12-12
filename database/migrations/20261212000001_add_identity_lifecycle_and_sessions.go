package migrations

import (
	"github.com/lathief/RiskForge/app/facades"
)

type M20261212000001AddIdentityLifecycleAndSessions struct{}

func (r *M20261212000001AddIdentityLifecycleAndSessions) Signature() string {
	return "20261212000001_add_identity_lifecycle_and_sessions"
}

// Up adds session revocation (token_version, tokens_valid_after, revoked_tokens, refresh_tokens)
// and per-account lockout tracking (failed_login_attempts, locked_until) to the identity schema.
func (r *M20261212000001AddIdentityLifecycleAndSessions) Up() error {
	statements := []string{
		`ALTER TABLE identity.users
			ADD COLUMN token_version BIGINT NOT NULL DEFAULT 1,
			ADD COLUMN tokens_valid_after TIMESTAMPTZ,
			ADD COLUMN failed_login_attempts INTEGER NOT NULL DEFAULT 0,
			ADD COLUMN locked_until TIMESTAMPTZ,
			ADD CONSTRAINT users_token_version_positive CHECK (token_version >= 1),
			ADD CONSTRAINT users_failed_login_attempts_non_negative CHECK (failed_login_attempts >= 0)`,
		`CREATE TABLE identity.revoked_tokens (
			token_id   TEXT PRIMARY KEY,
			user_id    UUID NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
			expires_at TIMESTAMPTZ NOT NULL,
			revoked_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX revoked_tokens_expires_at_idx ON identity.revoked_tokens (expires_at)`,
		`CREATE TABLE identity.refresh_tokens (
			id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id    UUID NOT NULL REFERENCES identity.users (id) ON DELETE CASCADE,
			token_hash TEXT NOT NULL UNIQUE,
			expires_at TIMESTAMPTZ NOT NULL,
			revoked_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`,
		`CREATE INDEX refresh_tokens_user_active_idx ON identity.refresh_tokens (user_id) WHERE revoked_at IS NULL`,
	}
	for _, stmt := range statements {
		if err := facades.Schema().Sql(stmt); err != nil {
			return err
		}
	}
	return nil
}

// Down reverses the identity lifecycle and session tables/columns.
func (r *M20261212000001AddIdentityLifecycleAndSessions) Down() error {
	statements := []string{
		`DROP TABLE IF EXISTS identity.refresh_tokens`,
		`DROP TABLE IF EXISTS identity.revoked_tokens`,
		`ALTER TABLE identity.users
			DROP CONSTRAINT IF EXISTS users_failed_login_attempts_non_negative,
			DROP CONSTRAINT IF EXISTS users_token_version_positive,
			DROP COLUMN IF EXISTS locked_until,
			DROP COLUMN IF EXISTS failed_login_attempts,
			DROP COLUMN IF EXISTS tokens_valid_after,
			DROP COLUMN IF EXISTS token_version`,
	}
	for _, stmt := range statements {
		if err := facades.Schema().Sql(stmt); err != nil {
			return err
		}
	}
	return nil
}
