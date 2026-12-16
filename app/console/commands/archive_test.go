package commands

import (
	"context"
	"reflect"
	"testing"
	"time"
)

type fakeArchiveStore struct {
	auditCount     int64
	decisionCount  int64
	auditMonths    []string
	decisionMonths []string
	ensured        []string
	purged         bool
}

func (f *fakeArchiveStore) CountEligible(context.Context, time.Time) (int64, int64, error) {
	return f.auditCount, f.decisionCount, nil
}

func (f *fakeArchiveStore) DistinctMonths(context.Context, time.Time) ([]string, []string, error) {
	return f.auditMonths, f.decisionMonths, nil
}

func (f *fakeArchiveStore) EnsureMonthlyPartition(_ context.Context, targetTable, monthStart string) error {
	f.ensured = append(f.ensured, targetTable+":"+monthStart)
	return nil
}

func (f *fakeArchiveStore) ArchiveAndPurge(context.Context, time.Time) error {
	f.purged = true
	return nil
}

func TestParseArchiveCutoff(t *testing.T) {
	now := time.Date(2026, 12, 16, 14, 30, 0, 0, time.UTC)

	got, err := ParseArchiveCutoff("2026-11-01", now)
	if err != nil {
		t.Fatalf("expected valid past date, got %v", err)
	}
	want := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	if !got.Equal(want) {
		t.Fatalf("cutoff = %v, want %v", got, want)
	}

	for _, bad := range []string{"", "not-a-date", "2026/11/01", "2026-12-16", "2026-12-17"} {
		if _, err := ParseArchiveCutoff(bad, now); err == nil {
			t.Fatalf("expected error for --before=%q", bad)
		}
	}
}

func TestArchiveOldRecords_DryRunAndLive(t *testing.T) {
	cutoff := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

	t.Run("dry run skips mutations", func(t *testing.T) {
		store := &fakeArchiveStore{auditCount: 12, decisionCount: 4}
		summary, err := ArchiveOldRecords(context.Background(), store, fakeTx{}, cutoff, true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if summary.AuditEventsEligible != 12 || summary.DecisionRunsEligible != 4 || summary.PartitionsEnsured != 0 {
			t.Fatalf("unexpected dry-run summary: %+v", summary)
		}
		if store.purged || len(store.ensured) != 0 {
			t.Fatalf("dry-run must not ensure partitions or purge rows")
		}
	})

	t.Run("zero eligible rows skips transaction", func(t *testing.T) {
		store := &fakeArchiveStore{}
		summary, err := ArchiveOldRecords(context.Background(), store, fakeTx{}, cutoff, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if store.purged || summary.PartitionsEnsured != 0 {
			t.Fatalf("expected no-op when 0 rows eligible")
		}
	})

	t.Run("live run ensures partitions then archives and purges", func(t *testing.T) {
		store := &fakeArchiveStore{
			auditCount:     50,
			decisionCount:  20,
			auditMonths:    []string{"2026-09-01", "2026-10-01"},
			decisionMonths: []string{"2026-10-01"},
		}
		summary, err := ArchiveOldRecords(context.Background(), store, fakeTx{}, cutoff, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !store.purged || summary.PartitionsEnsured != 3 {
			t.Fatalf("unexpected live summary: %+v, purged=%v", summary, store.purged)
		}
		want := []string{
			"audit.events_archive:2026-09-01",
			"audit.events_archive:2026-10-01",
			"decision.runs_archive:2026-10-01",
		}
		if !reflect.DeepEqual(store.ensured, want) {
			t.Fatalf("partitions = %v, want %v", store.ensured, want)
		}
	})
}
