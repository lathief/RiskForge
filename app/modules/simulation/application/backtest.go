package application

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"runtime"
	"sync"
	"time"

	decision "github.com/lathief/RiskForge/app/modules/decision/application"
)

const (
	MinBacktestSampleSize         = 20
	DefaultBacktestLimit          = 500
	MaxBacktestLimit              = 2000
	MaxBacktestWorkers            = 8
	DefaultMaxConcurrentBacktests = 4
)

// ErrBacktestBusy is returned when all concurrent backtest slots are in use (503 SERVICE_BUSY).
var ErrBacktestBusy = errors.New("backtest concurrency capacity exhausted")

var backtestProductPattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{2,31}$`)

// HistoricalSample is one past decision run loaded read-only from decision.runs for backtesting.
type HistoricalSample struct {
	RunID         string
	ApplicationID string
	ProductCode   string
	FinalDecision string
	Input         map[string]any
}

// HistoricalSampleFilter bounds which historical decision runs are replayed.
type HistoricalSampleFilter struct {
	ProductCode string
	From        *time.Time
	To          *time.Time
	Limit       int
}

// SampleSource reads historical decision runs without mutating production tables.
type SampleSource interface {
	LoadSamples(ctx context.Context, f HistoricalSampleFilter) ([]HistoricalSample, error)
}

// BacktestRequest selects the candidate policy version and the historical sample slice.
type BacktestRequest struct {
	ActorID     string
	VersionID   string
	ProductCode string // optional; when set must match the candidate policy version's product
	From        *time.Time
	To          *time.Time
	SampleLimit int // 0 -> DefaultBacktestLimit; otherwise [MinBacktestSampleSize, MaxBacktestLimit]
}

// DecisionCounts holds counts and approval rate (%) across APPROVE, REFER, and REJECT.
type DecisionCounts struct {
	Approve      int
	Refer        int
	Reject       int
	ApprovalRate float64 // percentage 0..100 rounded to 2 decimal places
}

// ConfusionMatrix records transition counts indexed by [baseline][candidate] across
// APPROVE, REFER, and REJECT.
type ConfusionMatrix struct {
	Approve map[string]int
	Refer   map[string]int
	Reject  map[string]int
}

func newConfusionMatrix() ConfusionMatrix {
	zeroRow := func() map[string]int {
		return map[string]int{"APPROVE": 0, "REFER": 0, "REJECT": 0}
	}
	return ConfusionMatrix{Approve: zeroRow(), Refer: zeroRow(), Reject: zeroRow()}
}

func (m *ConfusionMatrix) add(baseline, candidate string) {
	switch baseline {
	case "APPROVE":
		m.Approve[candidate]++
	case "REFER":
		m.Refer[candidate]++
	case "REJECT":
		m.Reject[candidate]++
	}
}

func (m *ConfusionMatrix) merge(other ConfusionMatrix) {
	for _, k := range []string{"APPROVE", "REFER", "REJECT"} {
		m.Approve[k] += other.Approve[k]
		m.Refer[k] += other.Refer[k]
		m.Reject[k] += other.Reject[k]
	}
}

// BacktestResult summarizes how a candidate policy version performs against historical runs.
type BacktestResult struct {
	Target            Target
	ProductCode       string
	SampleCount       int
	EvaluatedCount    int
	SkippedCount      int
	ChangedCount      int
	Baseline          DecisionCounts
	Candidate         DecisionCounts
	ApprovalRateDelta float64
	ConfusionMatrix   ConfusionMatrix
	DurationMS        int64
}

// WithSamples attaches the read-only historical decision sample loader for backtesting.
func (s *Service) WithSamples(samples SampleSource) *Service {
	s.samples = samples
	return s
}

// WithAudit attaches an append-only audit sink for backtest executions.
func (s *Service) WithAudit(fn AuditFunc) *Service {
	s.audit = fn
	return s
}

// WithBacktestConcurrency sets the maximum number of synchronous backtests allowed at once.
func (s *Service) WithBacktestConcurrency(max int) *Service {
	if max < 1 {
		max = 1
	}
	s.backtestSem = make(chan struct{}, max)
	return s
}

// Backtest replays up to SampleLimit historical decision.runs against the candidate policy
// version using a bounded worker pool without writing to production tables (FEAT-02).
func (s *Service) Backtest(ctx context.Context, req BacktestRequest) (BacktestResult, error) {
	start := time.Now()
	if err := validateBacktestRequest(req); err != nil {
		return BacktestResult{}, err
	}
	if s.samples == nil {
		return BacktestResult{}, fmt.Errorf("backtest sample source is not configured")
	}
	if s.backtestSem != nil {
		select {
		case s.backtestSem <- struct{}{}:
			defer func() { <-s.backtestSem }()
		default:
			return BacktestResult{}, ErrBacktestBusy
		}
	}

	prepared, err := s.source.Prepare(ctx, req.VersionID)
	switch {
	case errors.Is(err, ErrVersionNotFound):
		return BacktestResult{}, ErrVersionNotFound
	case errors.Is(err, decision.ErrPolicyConfiguration):
		return BacktestResult{}, &NotEvaluableError{Reason: err.Error()}
	case err != nil:
		return BacktestResult{}, err
	}

	productCode := prepared.Target.ProductCode
	if req.ProductCode != "" && req.ProductCode != productCode {
		return BacktestResult{}, &decision.InputError{
			Issues: []decision.Issue{{Field: "product_code", Issue: "must_match_policy_product"}},
		}
	}
	limit := req.SampleLimit
	if limit == 0 {
		limit = DefaultBacktestLimit
	}

	samples, err := s.samples.LoadSamples(ctx, HistoricalSampleFilter{
		ProductCode: productCode,
		From:        req.From,
		To:          req.To,
		Limit:       limit,
	})
	if err != nil {
		return BacktestResult{}, fmt.Errorf("load backtest samples: %w", err)
	}

	workers := runtime.GOMAXPROCS(0)
	if workers > MaxBacktestWorkers {
		workers = MaxBacktestWorkers
	}
	if workers < 1 {
		workers = 1
	}
	if len(samples) < workers {
		workers = len(samples)
	}

	type workerAcc struct {
		evaluated int
		skipped   int
		changed   int
		baseline  DecisionCounts
		candidate DecisionCounts
		matrix    ConfusionMatrix
	}

	totalMatrix := newConfusionMatrix()
	var (
		evaluatedCount int
		skippedCount   int
		changedCount   int
		baseline       DecisionCounts
		candidate      DecisionCounts
	)

	if len(samples) > 0 {
		jobs := make(chan int, len(samples))
		for i := range samples {
			jobs <- i
		}
		close(jobs)

		accs := make([]workerAcc, workers)
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			accs[w].matrix = newConfusionMatrix()
			wg.Add(1)
			go func(acc *workerAcc) {
				defer wg.Done()
				for idx := range jobs {
					if ctx.Err() != nil {
						return
					}
					sample := samples[idx]
					outcome, err := prepared.Policy.Evaluate(sample.Input)
					if err != nil {
						acc.skipped++
						continue
					}
					acc.evaluated++
					baseDec := sample.FinalDecision
					candDec := outcome.FinalDecision
					countDecision(&acc.baseline, baseDec)
					countDecision(&acc.candidate, candDec)
					acc.matrix.add(baseDec, candDec)
					if baseDec != candDec {
						acc.changed++
					}
				}
			}(&accs[w])
		}
		wg.Wait()
		if err := ctx.Err(); err != nil {
			return BacktestResult{}, err
		}

		for _, acc := range accs {
			evaluatedCount += acc.evaluated
			skippedCount += acc.skipped
			changedCount += acc.changed
			baseline.Approve += acc.baseline.Approve
			baseline.Refer += acc.baseline.Refer
			baseline.Reject += acc.baseline.Reject
			candidate.Approve += acc.candidate.Approve
			candidate.Refer += acc.candidate.Refer
			candidate.Reject += acc.candidate.Reject
			totalMatrix.merge(acc.matrix)
		}
	}

	if evaluatedCount < MinBacktestSampleSize {
		return BacktestResult{}, &decision.InputError{
			Issues: []decision.Issue{{
				Field:   "evaluated_count",
				Issue:   "below_minimum_sample_size",
				Message: fmt.Sprintf("at least %d evaluated historical runs are required", MinBacktestSampleSize),
			}},
		}
	}

	baseline.ApprovalRate = round2(float64(baseline.Approve) * 100 / float64(evaluatedCount))
	candidate.ApprovalRate = round2(float64(candidate.Approve) * 100 / float64(evaluatedCount))
	delta := round2(candidate.ApprovalRate - baseline.ApprovalRate)

	if s.audit != nil {
		var fromVal, toVal any
		if req.From != nil {
			fromVal = req.From.UTC().Format(time.RFC3339)
		}
		if req.To != nil {
			toVal = req.To.UTC().Format(time.RFC3339)
		}
		if err := s.audit(ctx, "POLICY_BACKTEST_EXECUTED", "POLICY_VERSION", prepared.Target.VersionID, req.ActorID, map[string]any{
			"policy_version_id": prepared.Target.VersionID,
			"product_code":      productCode,
			"from":              fromVal,
			"to":                toVal,
			"evaluated_count":   evaluatedCount,
			"sample_count":      len(samples),
		}); err != nil {
			return BacktestResult{}, fmt.Errorf("record backtest audit: %w", err)
		}
	}

	return BacktestResult{
		Target:            prepared.Target,
		ProductCode:       productCode,
		SampleCount:       len(samples),
		EvaluatedCount:    evaluatedCount,
		SkippedCount:      skippedCount,
		ChangedCount:      changedCount,
		Baseline:          baseline,
		Candidate:         candidate,
		ApprovalRateDelta: delta,
		ConfusionMatrix:   totalMatrix,
		DurationMS:        time.Since(start).Milliseconds(),
	}, nil
}

func validateBacktestRequest(req BacktestRequest) error {
	var issues []decision.Issue
	if req.ProductCode != "" && !backtestProductPattern.MatchString(req.ProductCode) {
		issues = append(issues, decision.Issue{Field: "product_code", Issue: "invalid_format"})
	}
	if req.From != nil && req.To != nil && !req.From.Before(*req.To) {
		issues = append(issues, decision.Issue{Field: "to", Issue: "must_be_after_from"})
	}
	if req.SampleLimit < 0 || (req.SampleLimit > 0 && req.SampleLimit < MinBacktestSampleSize) || req.SampleLimit > MaxBacktestLimit {
		issues = append(issues, decision.Issue{Field: "sample_limit", Issue: "must_be_between_20_and_2000"})
	}
	if len(issues) > 0 {
		return &decision.InputError{Issues: issues}
	}
	return nil
}

func countDecision(c *DecisionCounts, d string) {
	switch d {
	case "APPROVE":
		c.Approve++
	case "REFER":
		c.Refer++
	case "REJECT":
		c.Reject++
	}
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}
