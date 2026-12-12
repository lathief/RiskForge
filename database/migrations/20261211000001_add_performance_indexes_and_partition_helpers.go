package migrations

import (
	"github.com/lathief/RiskForge/app/facades"
)

type M20261211000001AddPerformanceIndexesAndPartitionHelpers struct{}

// Signature The unique signature for the migration.
func (r *M20261211000001AddPerformanceIndexesAndPartitionHelpers) Signature() string {
	return "20261211000001_add_performance_indexes_and_partition_helpers"
}

// Up adds composite indexes for audit/decision search and keyset pagination, plus monthly
// range-partitioning helpers and append-only archive tables for long-term retention.
func (r *M20261211000001AddPerformanceIndexesAndPartitionHelpers) Up() error {
	for _, stmt := range []string{
		// Composite indexes for audit decision filters and O(1) keyset seek.
		`CREATE INDEX decision_runs_product_created_idx ON decision.runs (product_code, created_at DESC)`,
		`CREATE INDEX decision_runs_decision_created_idx ON decision.runs (final_decision, created_at DESC)`,
		`CREATE INDEX decision_runs_created_id_idx ON decision.runs (created_at DESC, id DESC)`,

		// Composite indexes for audit event filters and O(1) keyset seek.
		`CREATE INDEX events_action_occurred_idx ON audit.events (action, occurred_at DESC)`,
		`CREATE INDEX events_occurred_seq_idx ON audit.events (occurred_at DESC, seq DESC)`,

		// Helper function to provision monthly UTC range partitions on any partitioned append-only table.
		`CREATE FUNCTION audit.ensure_monthly_partition(target_table regclass, month_start date) RETURNS text
		LANGUAGE plpgsql AS $$
		DECLARE
			schema_name TEXT;
			table_name  TEXT;
			part_name   TEXT;
			range_start TIMESTAMPTZ;
			range_end   TIMESTAMPTZ;
		BEGIN
			SELECT n.nspname, c.relname INTO schema_name, table_name
			  FROM pg_class c
			  JOIN pg_namespace n ON n.oid = c.relnamespace
			 WHERE c.oid = target_table AND c.relkind = 'p';
			IF NOT FOUND THEN
				RAISE EXCEPTION 'target % is not a partitioned table', target_table;
			END IF;
			range_start := (date_trunc('month', month_start)::timestamp AT TIME ZONE 'UTC');
			range_end   := ((date_trunc('month', month_start) + interval '1 month')::timestamp AT TIME ZONE 'UTC');
			part_name   := format('%s_y%sm%s', table_name, to_char(range_start AT TIME ZONE 'UTC', 'YYYY'), to_char(range_start AT TIME ZONE 'UTC', 'MM'));
			EXECUTE format(
				'CREATE TABLE IF NOT EXISTS %I.%I PARTITION OF %I.%I FOR VALUES FROM (%L) TO (%L)',
				schema_name, part_name, schema_name, table_name, range_start, range_end
			);
			RETURN schema_name || '.' || part_name;
		END
		$$`,

		// Monthly range-partitioned append-only archive structures ready for retention rollover.
		`CREATE TABLE audit.events_archive (
			id             UUID NOT NULL,
			seq            BIGINT NOT NULL,
			occurred_at    TIMESTAMPTZ NOT NULL,
			action         TEXT NOT NULL,
			aggregate_type TEXT NOT NULL,
			aggregate_id   TEXT NOT NULL,
			actor_id       UUID,
			data           JSONB NOT NULL,
			PRIMARY KEY (occurred_at, id)
		) PARTITION BY RANGE (occurred_at)`,
		`CREATE TABLE audit.events_archive_default PARTITION OF audit.events_archive DEFAULT`,
		`CREATE TRIGGER events_archive_append_only BEFORE UPDATE OR DELETE ON audit.events_archive
			FOR EACH ROW EXECUTE FUNCTION audit.reject_event_change()`,

		`CREATE TABLE decision.runs_archive (
			id                UUID NOT NULL,
			request_id        UUID NOT NULL,
			client_id         UUID NOT NULL,
			application_id    TEXT NOT NULL,
			product_code      TEXT NOT NULL,
			policy_version_id UUID NOT NULL,
			policy_checksum   TEXT NOT NULL,
			input_snapshot    JSONB NOT NULL,
			status            TEXT NOT NULL,
			final_decision    TEXT NOT NULL,
			risk_grade        TEXT,
			total_score       NUMERIC(12,2),
			reason_codes      JSONB NOT NULL,
			outcome           JSONB NOT NULL,
			created_at        TIMESTAMPTZ NOT NULL,
			PRIMARY KEY (created_at, id)
		) PARTITION BY RANGE (created_at)`,
		`CREATE TABLE decision.runs_archive_default PARTITION OF decision.runs_archive DEFAULT`,
		`CREATE TRIGGER decision_runs_archive_append_only BEFORE UPDATE OR DELETE ON decision.runs_archive
			FOR EACH ROW EXECUTE FUNCTION decision.reject_change()`,
	} {
		if err := facades.Schema().Sql(stmt); err != nil {
			return err
		}
	}
	return nil
}

// Down removes the composite indexes, partition helper, and partitioned archive structures.
func (r *M20261211000001AddPerformanceIndexesAndPartitionHelpers) Down() error {
	for _, stmt := range []string{
		`DROP TABLE IF EXISTS decision.runs_archive`,
		`DROP TABLE IF EXISTS audit.events_archive`,
		`DROP FUNCTION IF EXISTS audit.ensure_monthly_partition(regclass, date)`,
		`DROP INDEX IF EXISTS audit.events_occurred_seq_idx`,
		`DROP INDEX IF EXISTS audit.events_action_occurred_idx`,
		`DROP INDEX IF EXISTS decision.decision_runs_created_id_idx`,
		`DROP INDEX IF EXISTS decision.decision_runs_decision_created_idx`,
		`DROP INDEX IF EXISTS decision.decision_runs_product_created_idx`,
	} {
		if err := facades.Schema().Sql(stmt); err != nil {
			return err
		}
	}
	return nil
}
