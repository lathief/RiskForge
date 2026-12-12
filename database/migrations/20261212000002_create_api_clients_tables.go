package migrations

import (
	"github.com/lathief/RiskForge/app/facades"
)

type M20261212000002CreateAPIClientsTables struct{}

func (r *M20261212000002CreateAPIClientsTables) Signature() string {
	return "20261212000002_create_api_clients_tables"
}

// Up creates identity.api_clients and identity.api_client_products for scoped API key
// authentication, dual active key zero-downtime rotation, and per-product isolation (SEC-03).
func (r *M20261212000002CreateAPIClientsTables) Up() error {
	statements := []string{
		`CREATE TABLE identity.api_clients (
			id                       UUID PRIMARY KEY DEFAULT gen_random_uuid(),
			user_id                  UUID NOT NULL UNIQUE REFERENCES identity.users (id) ON DELETE CASCADE,
			name                     TEXT NOT NULL,
			active                   BOOLEAN NOT NULL DEFAULT TRUE,
			primary_key_prefix       TEXT NOT NULL UNIQUE,
			primary_key_hash         TEXT NOT NULL,
			secondary_key_prefix     TEXT,
			secondary_key_hash       TEXT,
			secondary_key_expires_at TIMESTAMPTZ,
			rate_limit_per_min       INTEGER,
			rate_limit_burst         INTEGER,
			created_by               UUID REFERENCES identity.users (id),
			created_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
			updated_at               TIMESTAMPTZ NOT NULL DEFAULT now(),
			revoked_at               TIMESTAMPTZ,
			CONSTRAINT api_clients_name_length CHECK (char_length(name) BETWEEN 1 AND 100),
			CONSTRAINT api_clients_primary_hash_format CHECK (primary_key_hash ~ '^[0-9a-f]{64}$'),
			CONSTRAINT api_clients_secondary_hash_format CHECK (secondary_key_hash IS NULL OR secondary_key_hash ~ '^[0-9a-f]{64}$'),
			CONSTRAINT api_clients_secondary_pair CHECK ((secondary_key_prefix IS NULL) = (secondary_key_hash IS NULL)),
			CONSTRAINT api_clients_rate_limit_per_min_positive CHECK (rate_limit_per_min IS NULL OR rate_limit_per_min > 0),
			CONSTRAINT api_clients_rate_limit_burst_positive CHECK (rate_limit_burst IS NULL OR rate_limit_burst > 0)
		)`,
		`CREATE UNIQUE INDEX api_clients_secondary_prefix_key ON identity.api_clients (secondary_key_prefix) WHERE secondary_key_prefix IS NOT NULL`,
		`CREATE TABLE identity.api_client_products (
			api_client_id UUID NOT NULL REFERENCES identity.api_clients (id) ON DELETE CASCADE,
			product_code  TEXT NOT NULL,
			PRIMARY KEY (api_client_id, product_code),
			CONSTRAINT api_client_products_code_format CHECK (product_code ~ '^[A-Z][A-Z0-9_]{2,31}$')
		)`,
		`CREATE INDEX api_client_products_product_idx ON identity.api_client_products (product_code)`,
	}
	for _, stmt := range statements {
		if err := facades.Schema().Sql(stmt); err != nil {
			return err
		}
	}
	return nil
}

func (r *M20261212000002CreateAPIClientsTables) Down() error {
	for _, stmt := range []string{
		`DROP TABLE IF EXISTS identity.api_client_products`,
		`DROP TABLE IF EXISTS identity.api_clients`,
	} {
		if err := facades.Schema().Sql(stmt); err != nil {
			return err
		}
	}
	return nil
}
