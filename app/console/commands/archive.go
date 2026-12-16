package commands

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/goravel/framework/contracts/console"
	"github.com/goravel/framework/contracts/console/command"

	"github.com/lathief/RiskForge/app/facades"
	"github.com/lathief/RiskForge/app/platform/database"
	"github.com/lathief/RiskForge/app/platform/tx"
)

// ArchiveSummary reports how many rows qualify for or were moved by riskforge:archive.
type ArchiveSummary struct {
	Cutoff               time.Time
	DryRun               bool
	AuditEventsEligible  int64
	DecisionRunsEligible int64
	PartitionsEnsured    int
}

// ArchiveStore abstracts the PostgreSQL retention queries so ArchiveOldRecords can be unit tested.
type ArchiveStore interface {
	CountEligible(ctx context.Context, cutoff time.Time) (auditCount, decisionCount int64, err error)
	DistinctMonths(ctx context.Context, cutoff time.Time) (auditMonths, decisionMonths []string, err error)
	EnsureMonthlyPartition(ctx context.Context, targetTable, monthStart string) error
	ArchiveAndPurge(ctx context.Context, cutoff time.Time) error
}

// ParseArchiveCutoff parses a YYYY-MM-DD UTC date strictly before today's UTC midnight.
func ParseArchiveCutoff(raw string, now time.Time) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, errors.New("--before=YYYY-MM-DD is required")
	}
	cutoff, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid --before date %q (expected YYYY-MM-DD): %w", raw, err)
	}
	cutoff = cutoff.UTC()
	today := now.UTC().Truncate(24 * time.Hour)
	if !cutoff.Before(today) {
		return time.Time{}, fmt.Errorf("--before date %s must be strictly before today (%s UTC)", raw, today.Format("2006-01-02"))
	}
	return cutoff, nil
}

// ArchiveOldRecords provisions monthly partitions for eligible audit.events and decision.runs
// rows strictly older than cutoff, copies them to the append-only *_archive tables, and purges
// the archived hot-table rows inside a single transaction (requires table-owner / migrator role).
func ArchiveOldRecords(ctx context.Context, store ArchiveStore, txm tx.Manager, cutoff time.Time, dryRun bool) (ArchiveSummary, error) {
	auditCount, decisionCount, err := store.CountEligible(ctx, cutoff)
	if err != nil {
		return ArchiveSummary{}, err
	}
	summary := ArchiveSummary{
		Cutoff:               cutoff,
		DryRun:               dryRun,
		AuditEventsEligible:  auditCount,
		DecisionRunsEligible: decisionCount,
	}
	if dryRun || (auditCount == 0 && decisionCount == 0) {
		return summary, nil
	}

	err = txm.WithinTransaction(ctx, func(ctx context.Context) error {
		auditMonths, decisionMonths, err := store.DistinctMonths(ctx, cutoff)
		if err != nil {
			return err
		}
		for _, m := range auditMonths {
			if err := store.EnsureMonthlyPartition(ctx, "audit.events_archive", m); err != nil {
				return err
			}
			summary.PartitionsEnsured++
		}
		for _, m := range decisionMonths {
			if err := store.EnsureMonthlyPartition(ctx, "decision.runs_archive", m); err != nil {
				return err
			}
			summary.PartitionsEnsured++
		}
		return store.ArchiveAndPurge(ctx, cutoff)
	})
	return summary, err
}

type pgArchiveStore struct {
	db *database.Manager
}

func (s *pgArchiveStore) CountEligible(ctx context.Context, cutoff time.Time) (int64, int64, error) {
	q := s.db.Querier(ctx)
	var auditCounts, decisionCounts []int64
	if err := q.Select(&auditCounts, `SELECT COUNT(*) FROM audit.events WHERE occurred_at < $1`, cutoff); err != nil {
		return 0, 0, err
	}
	if err := q.Select(&decisionCounts, `SELECT COUNT(*) FROM decision.runs WHERE created_at < $1`, cutoff); err != nil {
		return 0, 0, err
	}
	var a, d int64
	if len(auditCounts) > 0 {
		a = auditCounts[0]
	}
	if len(decisionCounts) > 0 {
		d = decisionCounts[0]
	}
	return a, d, nil
}

func (s *pgArchiveStore) DistinctMonths(ctx context.Context, cutoff time.Time) ([]string, []string, error) {
	q := s.db.Querier(ctx)
	var auditMonths, decisionMonths []string
	if err := q.Select(&auditMonths,
		`SELECT DISTINCT to_char(date_trunc('month', occurred_at AT TIME ZONE 'UTC'), 'YYYY-MM-DD')
		   FROM audit.events
		  WHERE occurred_at < $1
		  ORDER BY 1`, cutoff); err != nil {
		return nil, nil, err
	}
	if err := q.Select(&decisionMonths,
		`SELECT DISTINCT to_char(date_trunc('month', created_at AT TIME ZONE 'UTC'), 'YYYY-MM-DD')
		   FROM decision.runs
		  WHERE created_at < $1
		  ORDER BY 1`, cutoff); err != nil {
		return nil, nil, err
	}
	return auditMonths, decisionMonths, nil
}

func (s *pgArchiveStore) EnsureMonthlyPartition(ctx context.Context, targetTable, monthStart string) error {
	var parts []string
	return s.db.Querier(ctx).Select(&parts,
		`SELECT audit.ensure_monthly_partition($1::regclass, $2::date)`, targetTable, monthStart)
}

func (s *pgArchiveStore) ArchiveAndPurge(ctx context.Context, cutoff time.Time) error {
	q := s.db.Querier(ctx)
	// Copy eligible rows into monthly-partitioned append-only archive tables first.
	if err := q.Statement(
		`INSERT INTO audit.events_archive (id, seq, occurred_at, action, aggregate_type, aggregate_id, actor_id, data)
		 SELECT id, seq, occurred_at, action, aggregate_type, aggregate_id, actor_id, data
		   FROM audit.events
		  WHERE occurred_at < $1
		 ON CONFLICT (occurred_at, id) DO NOTHING`, cutoff); err != nil {
		return err
	}
	if err := q.Statement(
		`INSERT INTO decision.runs_archive (
			id, request_id, client_id, application_id, product_code, policy_version_id, policy_checksum,
			input_snapshot, status, final_decision, risk_grade, total_score, reason_codes, outcome, created_at
		)
		 SELECT id, request_id, client_id, application_id, product_code, policy_version_id, policy_checksum,
		        input_snapshot, status, final_decision, risk_grade, total_score, reason_codes, outcome, created_at
		   FROM decision.runs
		  WHERE created_at < $1
		 ON CONFLICT (created_at, id) DO NOTHING`, cutoff); err != nil {
		return err
	}

	// Temporarily disable append-only triggers inside this transaction (requires table ownership /
	// migrator role; rolls back atomically on any failure) to purge archived hot-table rows.
	disableStmts := []string{
		`ALTER TABLE audit.events DISABLE TRIGGER events_append_only`,
		`ALTER TABLE decision.rule_traces DISABLE TRIGGER decision_rule_traces_append_only`,
		`ALTER TABLE decision.runs DISABLE TRIGGER decision_runs_append_only`,
		`ALTER TABLE decision.requests DISABLE TRIGGER decision_requests_append_only`,
	}
	for _, stmt := range disableStmts {
		if err := q.Statement(stmt); err != nil {
			return err
		}
	}

	if err := q.Statement(`DELETE FROM audit.events WHERE occurred_at < $1`, cutoff); err != nil {
		return err
	}
	if err := q.Statement(
		`DELETE FROM decision.rule_traces
		  WHERE run_id IN (SELECT id FROM decision.runs WHERE created_at < $1)`, cutoff); err != nil {
		return err
	}
	if err := q.Statement(`DELETE FROM decision.runs WHERE created_at < $1`, cutoff); err != nil {
		return err
	}
	if err := q.Statement(
		`DELETE FROM decision.requests req
		  WHERE req.created_at < $1
		    AND NOT EXISTS (SELECT 1 FROM decision.runs r WHERE r.request_id = req.id)`, cutoff); err != nil {
		return err
	}

	enableStmts := []string{
		`ALTER TABLE audit.events ENABLE TRIGGER events_append_only`,
		`ALTER TABLE decision.rule_traces ENABLE TRIGGER decision_rule_traces_append_only`,
		`ALTER TABLE decision.runs ENABLE TRIGGER decision_runs_append_only`,
		`ALTER TABLE decision.requests ENABLE TRIGGER decision_requests_append_only`,
	}
	for _, stmt := range enableStmts {
		if err := q.Statement(stmt); err != nil {
			return err
		}
	}
	return nil
}

// ArchiveCommand implements `./artisan riskforge:archive --before=YYYY-MM-DD [--dry-run]`.
type ArchiveCommand struct{}

func NewArchiveCommand() *ArchiveCommand { return &ArchiveCommand{} }

func (c *ArchiveCommand) Signature() string { return "riskforge:archive" }

func (c *ArchiveCommand) Description() string {
	return "Archive and purge append-only audit.events and decision.runs strictly before a UTC date (requires migrator/owner role)"
}

func (c *ArchiveCommand) Extend() command.Extend {
	return command.Extend{
		Category: "riskforge",
		Flags: []command.Flag{
			&command.StringFlag{
				Name:  "before",
				Usage: "Exclusive UTC cutoff date in YYYY-MM-DD format (must be strictly before today UTC)",
			},
			&command.BoolFlag{
				Name:  "dry-run",
				Usage: "Report eligible row counts without provisioning partitions or modifying rows",
			},
		},
	}
}

func (c *ArchiveCommand) Handle(ctx console.Context) error {
	cutoff, err := ParseArchiveCutoff(ctx.Option("before"), time.Now())
	if err != nil {
		ctx.Error(err.Error())
		return err
	}
	dryRun := ctx.OptionBool("dry-run")

	db := database.NewManager(facades.DB()).WithModule("archive")
	store := &pgArchiveStore{db: db}
	summary, err := ArchiveOldRecords(ctx, store, db, cutoff, dryRun)
	if err != nil {
		ctx.Error(err.Error())
		return err
	}
	if dryRun {
		ctx.Info(fmt.Sprintf("dry-run before %s UTC: %d audit.events and %d decision.runs eligible",
			summary.Cutoff.Format("2006-01-02"), summary.AuditEventsEligible, summary.DecisionRunsEligible))
		return nil
	}
	ctx.Success(fmt.Sprintf("archived rows before %s UTC: %d audit.events, %d decision.runs (%d partitions ensured)",
		summary.Cutoff.Format("2006-01-02"), summary.AuditEventsEligible, summary.DecisionRunsEligible, summary.PartitionsEnsured))
	return nil
}
