package migrations

import (
	"github.com/lathief/RiskForge/app/facades"
)

type M20261211000002AddMetricsScraperRole struct{}

// Signature The unique signature for the migration.
func (r *M20261211000002AddMetricsScraperRole) Signature() string {
	return "20261211000002_add_metrics_scraper_role"
}

// Up inserts the least-privilege METRICS_SCRAPER role and adds a CHECK constraint mirroring
// domain.AllRoles so invalid role codes cannot enter identity.roles.
func (r *M20261211000002AddMetricsScraperRole) Up() error {
	for _, stmt := range []string{
		`INSERT INTO identity.roles (code, description)
		 VALUES ('METRICS_SCRAPER', 'Scrapes Prometheus metrics without administrative access')
		 ON CONFLICT (code) DO NOTHING`,
		`ALTER TABLE identity.roles
		   ADD CONSTRAINT roles_code_known CHECK (code IN ('ADMIN', 'RISK_ANALYST', 'RISK_APPROVER', 'AUDITOR', 'API_CONSUMER', 'METRICS_SCRAPER'))`,
	} {
		if err := facades.Schema().Sql(stmt); err != nil {
			return err
		}
	}
	return nil
}

// Down removes the constraint and the METRICS_SCRAPER role.
func (r *M20261211000002AddMetricsScraperRole) Down() error {
	for _, stmt := range []string{
		`ALTER TABLE identity.roles DROP CONSTRAINT IF EXISTS roles_code_known`,
		`DELETE FROM identity.user_roles WHERE role_code = 'METRICS_SCRAPER'`,
		`DELETE FROM identity.roles WHERE code = 'METRICS_SCRAPER'`,
	} {
		if err := facades.Schema().Sql(stmt); err != nil {
			return err
		}
	}
	return nil
}
