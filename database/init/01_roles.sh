#!/usr/bin/env bash
# Provision the least-privilege runtime database role (riskforge_app) during
# PostgreSQL container initialization. Migrations and maintenance jobs run as
# the owner role (DB_MIGRATOR_USERNAME / POSTGRES_USER); runtime API instances
# can connect as DB_APP_USERNAME with SELECT/INSERT-only access on audit.* and
# decision.* once migration 20261216000002_grant_least_privilege_app_role runs.
set -euo pipefail

app_user="${DB_APP_USERNAME:-riskforge_app}"
app_pass="${DB_APP_PASSWORD:-${POSTGRES_PASSWORD:-}}"

if [ -n "${app_user}" ] && [ "${app_user}" != "${POSTGRES_USER}" ]; then
  psql -v ON_ERROR_STOP=1 --username "${POSTGRES_USER}" --dbname "${POSTGRES_DB}" \
    -v app_user="${app_user}" -v app_pass="${app_pass}" -v db_name="${POSTGRES_DB}" <<'EOSQL'
SELECT set_config('riskforge.app_user', :'app_user', false);
SELECT set_config('riskforge.app_pass', :'app_pass', false);
SELECT set_config('riskforge.db_name',  :'db_name',  false);

DO $$
DECLARE
  v_user TEXT := current_setting('riskforge.app_user');
  v_pass TEXT := current_setting('riskforge.app_pass');
  v_db   TEXT := current_setting('riskforge.db_name');
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = v_user) THEN
    EXECUTE format(
      'CREATE ROLE %I LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD %L',
      v_user, v_pass
    );
  END IF;
  EXECUTE format('GRANT CONNECT ON DATABASE %I TO %I', v_db, v_user);
  EXECUTE format('REVOKE CREATE ON SCHEMA public FROM %I', v_user);
END $$;
EOSQL
fi
