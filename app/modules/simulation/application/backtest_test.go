package application

import (
	"context"
	"errors"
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
	samples := &fakeSampleSource{
		samples: []HistoricalSample{
			{RunID: "1", FinalDecision: "APPROVE", Input: map[string]any{"score_hint": "APPROVE"}},
			{RunID: "2", FinalDecision: "APPROVE", Input: map[string]any{"score_hint": "REFER"}},
			{RunID: "3", FinalDecision: "APPROVE", Input: map[string]any{"score_hint": "REJECT"}},
			{RunID: "4", FinalDecision: "REFER", Input: map[string]any{"score_hint": "APPROVE"}},
			{RunID: "5", FinalDecision: "REJECT", Input: map[string]any{"score_hint": "REJECT"}},
			{RunID: "6", FinalDecision: "APPROVE", Input: map[string]any{"score_hint": "INVALID"}},
		},
	}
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

	svc := NewService(src).WithSamples(samples)
	res, err := svc.Backtest(context.Background(), BacktestRequest{VersionID: "v-2"})
	require.NoError(t, err)

	assert.Equal(t, "KTA_DEMO", samples.got.ProductCode)
	assert.Equal(t, DefaultBacktestLimit, samples.got.Limit)
	assert.Equal(t, 6, res.SampleCount)
	assert.Equal(t, 5, res.EvaluatedCount)
	assert.Equal(t, 1, res.SkippedCount)
	assert.Equal(t, 3, res.ChangedCount)

	// Baseline: 3/5 APPROVE = 60.00%, 1 REFER, 1 REJECT
	assert.Equal(t, DecisionCounts{Approve: 3, Refer: 1, Reject: 1, ApprovalRate: 60}, res.Baseline)
	// Candidate: 2/5 APPROVE = 40.00%, 1 REFER, 2 REJECT
	assert.Equal(t, DecisionCounts{Approve: 2, Refer: 1, Reject: 2, ApprovalRate: 40}, res.Candidate)
	assert.Equal(t, -20.0, res.ApprovalRateDelta)

	assert.Equal(t, map[string]int{"APPROVE": 1, "REFER": 1, "REJECT": 1}, res.ConfusionMatrix.Approve)
	assert.Equal(t, map[string]int{"APPROVE": 1, "REFER": 0, "REJECT": 0}, res.ConfusionMatrix.Refer)
	assert.Equal(t, map[string]int{"APPROVE": 0, "REFER": 0, "REJECT": 1}, res.ConfusionMatrix.Reject)
}

func TestBacktestValidationAndEmptySampleSlice(t *testing.T) {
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

	// Empty samples yields zero rates cleanly (no divide-by-zero).
	res, err := svc.Backtest(context.Background(), BacktestRequest{VersionID: "v-1"})
	require.NoError(t, err)
	assert.Zero(t, res.SampleCount)
	assert.Zero(t, res.ApprovalRateDelta)

	// Not-evaluable draft returns *NotEvaluableError.
	badSvc := NewService(fakeBacktestSource{err: errors.Join(decision.ErrPolicyConfiguration, errors.New("no scorecard"))}).
		WithSamples(&fakeSampleSource{})
	_, err = badSvc.Backtest(context.Background(), BacktestRequest{VersionID: "v-bad"})
	assert.ErrorIs(t, err, ErrNotEvaluable)
}
