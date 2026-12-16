package migrations

import (
	"github.com/lathief/RiskForge/app/facades"
)

type M20261216000002GrantLeastPrivilegeAppRole struct{}

// Signature The unique signature for the migration.
func (r *M20261216000002GrantLeastPrivilegeAppRole) Signature() string {
	return "20261216000002_grant_least_privilege_app_role"
}

// Up installs identity.apply_app_role_grants(app_role) and applies least-privilege
// grants to riskforge_app when that role exists:
//   - USAGE on all seven logical schemas (no CREATE / DDL privileges).
//   - SELECT, INSERT, UPDATE, DELETE on mutable schemas (identity, catalog, dictionary, policy, approval).
//   - SELECT, INSERT only (explicitly revoking UPDATE, DELETE, TRUNCATE) on append-only
//     schemas (decision, audit).
func (r *M20261216000002GrantLeastPrivilegeAppRole) Up() error {
	for _, stmt := range []string{
		`CREATE OR REPLACE FUNCTION identity.apply_app_role_grants(app_role text) RETURNS void
		LANGUAGE plpgsql AS $$
		DECLARE
			s TEXT;
		BEGIN
			IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = app_role) THEN
				RAISE EXCEPTION 'role % does not exist', app_role;
			END IF;

			EXECUTE format('REVOKE CREATE ON SCHEMA public FROM %I', app_role);

			FOREACH s IN ARRAY ARRAY['identity', 'catalog', 'dictionary', 'policy', 'approval'] LOOP
				EXECUTE format('REVOKE CREATE ON SCHEMA %I FROM %I', s, app_role);
				EXECUTE format('GRANT USAGE ON SCHEMA %I TO %I', s, app_role);
				EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA %I TO %I', s, app_role);
				EXECUTE format('GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA %I TO %I', s, app_role);
			END LOOP;

			FOREACH s IN ARRAY ARRAY['decision', 'audit'] LOOP
				EXECUTE format('REVOKE CREATE ON SCHEMA %I FROM %I', s, app_role);
				EXECUTE format('GRANT USAGE ON SCHEMA %I TO %I', s, app_role);
				EXECUTE format('REVOKE ALL ON ALL TABLES IN SCHEMA %I FROM %I', s, app_role);
				EXECUTE format('GRANT SELECT, INSERT ON ALL TABLES IN SCHEMA %I TO %I', s, app_role);
				EXECUTE format('GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA %I TO %I', s, app_role);
			END LOOP;
		END
		$$`,
		`DO $$
		BEGIN
			IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'riskforge_app') THEN
				PERFORM identity.apply_app_role_grants('riskforge_app');
			END IF;
		END
		$$`,
	} {
		if err := facades.Schema().Sql(stmt); err != nil {
			return err
		}
	}
	return nil
}

// Down revokes least-privilege grants from riskforge_app (if present) and drops the helper function.
func (r *M20261216000002GrantLeastPrivilegeAppRole) Down() error {
	for _, stmt := range []string{
		`DO $$
		DECLARE
			s TEXT;
		BEGIN
			IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'riskforge_app') THEN
				FOREACH s IN ARRAY ARRAY['identity', 'catalog', 'dictionary', 'policy', 'approval', 'decision', 'audit'] LOOP
					EXECUTE format('REVOKE ALL ON ALL TABLES IN SCHEMA %I FROM riskforge_app', s);
					EXECUTE format('REVOKE ALL ON ALL SEQUENCES IN SCHEMA %I FROM riskforge_app', s);
					EXECUTE format('REVOKE USAGE ON SCHEMA %I FROM riskforge_app', s);
				END LOOP;
			END IF;
		END
		$$`,
		`DROP FUNCTION IF EXISTS identity.apply_app_role_grants(text)`,
	} {
		if err := facades.Schema().Sql(stmt); err != nil {
			return err
		}
	}
	return nil
}
