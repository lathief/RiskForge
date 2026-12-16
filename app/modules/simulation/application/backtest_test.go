package application

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	decision "github.com/lathief/RiskForge/app/modules/decision/application"
)

type fakeBacktestPolicy struct {
	fn func(applicant map[string]any) (decision.Outcome, error)
}

func (p fakeBacktestPolicy) Ref() decision.PolicyRef {
	return decision.PolicyRef{VersionID: "v-cand", VersionNumber: 2, ProductCode: "KTA_DEMO", Scope: "DEFAULT"}
}

func (p fakeBacktestPolicy) Evaluate(applicant map[string]any) (decision.Outcome, error) {
	return p.fn(applicant)
}

type fakeBacktestSource struct {
	prepared Prepared
	err      error
}

func (s fakeBacktestSource) Prepare(context.Context, string) (Prepared, error) {
	return s.prepared, s.err
}

type fakeSampleSource struct {
	samples []HistoricalSample
	got     HistoricalSampleFilter
	err     error
}

func (s *fakeSampleSource) LoadSamples(_ context.Context, f HistoricalSampleFilter) ([]HistoricalSample, error) {
	s.got = f
	return s.samples, s.err
}

func TestBacktestComputesConfusionMatrixApprovalRateDeltaAndSkipsIncompatible(t *testing.T) {
	// 20 valid samples (12 APPROVE, 4 REFER, 4 REJECT) + 4 invalid = 24 total.
	var list []HistoricalSample
	for i := range 4 {
		list = append(list,
			HistoricalSample{RunID: fmt.Sprintf("a-%d", i), FinalDecision: "APPROVE", Input: map[string]any{"score_hint": "APPROVE"}},
			HistoricalSample{RunID: fmt.Sprintf("b-%d", i), FinalDecision: "APPROVE", Input: map[string]any{"score_hint": "REFER"}},
			HistoricalSample{RunID: fmt.Sprintf("c-%d", i), FinalDecision: "APPROVE", Input: map[string]any{"score_hint": "REJECT"}},
			HistoricalSample{RunID: fmt.Sprintf("d-%d", i), FinalDecision: "REFER", Input: map[string]any{"score_hint": "APPROVE"}},
			HistoricalSample{RunID: fmt.Sprintf("e-%d", i), FinalDecision: "REJECT", Input: map[string]any{"score_hint": "REJECT"}},
			HistoricalSample{RunID: fmt.Sprintf("f-%d", i), FinalDecision: "APPROVE", Input: map[string]any{"score_hint": "INVALID"}},
		)
	}
	samples := &fakeSampleSource{samples: list}
	src := fakeBacktestSource{
		prepared: Prepared{
			Target: Target{VersionID: "v-2", VersionNumber: 2, Status: "DRAFT", ProductCode: "KTA_DEMO", Scope: "DEFAULT"},
			Policy: fakeBacktestPolicy{fn: func(in map[string]any) (decision.Outcome, error) {
				hint := in["score_hint"].(string)
				if hint == "INVALID" {
					return decision.Outcome{}, &decision.InputError{Issues: []decision.Issue{{Field: "x", Issue: "required"}}}
				}
				return decision.Outcome{FinalDecision: hint}, nil
			}},
		},
	}

	var auditedAction, auditedAggID, auditedActor string
	var auditedData map[string]any
	svc := NewService(src).WithSamples(samples).WithAudit(func(_ context.Context, action, _, aggID, actorID string, data map[string]any) error {
		auditedAction, auditedAggID, auditedActor, auditedData = action, aggID, actorID, data
		return nil
	})
	res, err := svc.Backtest(context.Background(), BacktestRequest{ActorID: "analyst-1", VersionID: "v-2"})
	require.NoError(t, err)

	assert.Equal(t, "KTA_DEMO", samples.got.ProductCode)
	assert.Equal(t, DefaultBacktestLimit, samples.got.Limit)
	assert.Equal(t, 24, res.SampleCount)
	assert.Equal(t, 20, res.EvaluatedCount)
	assert.Equal(t, 4, res.SkippedCount)
	assert.Equal(t, 12, res.ChangedCount)

	// Baseline: 12/20 APPROVE = 60.00%, 4 REFER, 4 REJECT
	assert.Equal(t, DecisionCounts{Approve: 12, Refer: 4, Reject: 4, ApprovalRate: 60}, res.Baseline)
	// Candidate: 8/20 APPROVE = 40.00%, 4 REFER, 8 REJECT
	assert.Equal(t, DecisionCounts{Approve: 8, Refer: 4, Reject: 8, ApprovalRate: 40}, res.Candidate)
	assert.Equal(t, -20.0, res.ApprovalRateDelta)

	assert.Equal(t, map[string]int{"APPROVE": 4, "REFER": 4, "REJECT": 4}, res.ConfusionMatrix.Approve)
	assert.Equal(t, map[string]int{"APPROVE": 4, "REFER": 0, "REJECT": 0}, res.ConfusionMatrix.Refer)
	assert.Equal(t, map[string]int{"APPROVE": 0, "REFER": 0, "REJECT": 4}, res.ConfusionMatrix.Reject)

	assert.Equal(t, "POLICY_BACKTEST_EXECUTED", auditedAction)
	assert.Equal(t, "v-2", auditedAggID)
	assert.Equal(t, "analyst-1", auditedActor)
	assert.Equal(t, "KTA_DEMO", auditedData["product_code"])
	assert.Equal(t, 20, auditedData["evaluated_count"])
}

func TestBacktestValidationProductMismatchAndKAnonymityFloor(t *testing.T) {
	now := time.Now().UTC()
	earlier := now.Add(-time.Hour)
	svc := NewService(fakeBacktestSource{
		prepared: Prepared{Target: Target{VersionID: "v-1", ProductCode: "KTA_DEMO"}, Policy: fakeBacktestPolicy{}},
	}).WithSamples(&fakeSampleSource{})

	_, err := svc.Backtest(context.Background(), BacktestRequest{
		VersionID: "v-1", ProductCode: "bad", From: &now, To: &earlier, SampleLimit: MaxBacktestLimit + 1,
	})
	var inputErr *decision.InputError
	require.ErrorAs(t, err, &inputErr)
	assert.Len(t, inputErr.Issues, 3)

	// sample_limit below k-anonymity floor (20) is rejected.
	_, err = svc.Backtest(context.Background(), BacktestRequest{VersionID: "v-1", SampleLimit: 19})
	require.ErrorAs(t, err, &inputErr)
	assert.Equal(t, "sample_limit", inputErr.Issues[0].Field)
	assert.Equal(t, "must_be_between_20_and_2000", inputErr.Issues[0].Issue)

	// Cross-product backtest request is rejected.
	_, err = svc.Backtest(context.Background(), BacktestRequest{VersionID: "v-1", ProductCode: "OTHER_PRODUCT"})
	require.ErrorAs(t, err, &inputErr)
	assert.Equal(t, "product_code", inputErr.Issues[0].Field)
	assert.Equal(t, "must_match_policy_product", inputErr.Issues[0].Issue)

	// Fewer than 20 evaluated samples is rejected to prevent k-anonymity oracle attacks.
	_, err = svc.Backtest(context.Background(), BacktestRequest{VersionID: "v-1"})
	require.ErrorAs(t, err, &inputErr)
	assert.Equal(t, "evaluated_count", inputErr.Issues[0].Field)
	assert.Equal(t, "below_minimum_sample_size", inputErr.Issues[0].Issue)

	// Not-evaluable draft returns *NotEvaluableError.
	badSvc := NewService(fakeBacktestSource{err: errors.Join(decision.ErrPolicyConfiguration, errors.New("no scorecard"))}).
		WithSamples(&fakeSampleSource{})
	_, err = badSvc.Backtest(context.Background(), BacktestRequest{VersionID: "v-bad"})
	assert.ErrorIs(t, err, ErrNotEvaluable)
}

func TestBacktestReturnsErrBacktestBusyWhenSemaphoreSaturated(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	blockingSamples := &blockingSampleSource{started: started, release: release}
	svc := NewService(fakeBacktestSource{
		prepared: Prepared{Target: Target{VersionID: "v-1", ProductCode: "KTA_DEMO"}, Policy: fakeBacktestPolicy{}},
	}).WithSamples(blockingSamples).WithBacktestConcurrency(1)

	done := make(chan error, 1)
	go func() {
		_, err := svc.Backtest(context.Background(), BacktestRequest{VersionID: "v-1"})
		done <- err
	}()
	<-started

	// Second concurrent backtest fails fast with ErrBacktestBusy (503 SERVICE_BUSY).
	_, err := svc.Backtest(context.Background(), BacktestRequest{VersionID: "v-1"})
	assert.ErrorIs(t, err, ErrBacktestBusy)

	close(release)
	<-done
}

type blockingSampleSource struct {
	started chan struct{}
	release chan struct{}
}

func (b *blockingSampleSource) LoadSamples(_ context.Context, _ HistoricalSampleFilter) ([]HistoricalSample, error) {
	close(b.started)
	<-b.release
	return nil, nil
}
