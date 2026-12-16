package controllers

import (
	"errors"
	"sort"
	"time"

	"github.com/goravel/framework/contracts/http"

	"github.com/lathief/RiskForge/app/http/responses"
	decision "github.com/lathief/RiskForge/app/modules/decision/application"
	"github.com/lathief/RiskForge/app/modules/simulation/application"
	"github.com/lathief/RiskForge/app/platform/logging"
)

// SimulationController is the HTTP adapter of the policy simulator (RF-017).
type SimulationController struct {
	service *application.Service
}

func NewSimulationController(service *application.Service) *SimulationController {
	return &SimulationController{service: service}
}

type simulatedPolicyVersion struct {
	ID          string  `json:"id"`
	Number      int     `json:"number"`
	Status      string  `json:"status"`
	ProductCode string  `json:"product_code"`
	Scope       string  `json:"scope"`
	Checksum    *string `json:"checksum"`
}

// simulationResponse has the trace fields of a decision and none of its identity: there is no
// decision id, no creation time, and no application id, because nothing is stored.
type simulationResponse struct {
	Status        string                 `json:"status"`
	Stored        bool                   `json:"stored"`
	PolicyVersion simulatedPolicyVersion `json:"policy_version"`
	outcomeResponse
}

// Simulate evaluates one applicant against a policy version of any status and returns the full
// trace (SYSTEM_DESIGN.md 12): {"applicant": {...}}. It stores nothing and never changes the
// active policy. Invalid applicant data is a 422, and a draft that cannot be evaluated yet (for
// example no scorecard) is a 422 POLICY_NOT_EVALUABLE; neither is a decision.
func (c *SimulationController) Simulate(ctx http.Context) http.Response {
	body, resp := bindObject(ctx, map[string]bool{"applicant": true})
	if resp != nil {
		return resp
	}
	raw, present := body["applicant"]
	if !present || raw == nil {
		return responses.ValidationError(ctx, "invalid simulation request", responses.Detail{Field: "applicant", Issue: "required"})
	}
	applicant, ok := raw.(map[string]any)
	if !ok {
		return responses.ValidationError(ctx, "invalid simulation request", responses.Detail{Field: "applicant", Issue: "must_be_object"})
	}

	result, err := c.service.Simulate(ctx.Context(), application.Request{
		VersionID: ctx.Request().Route("version_id"), Applicant: applicant,
	})
	if err != nil {
		return c.fail(ctx, err)
	}
	t := result.Target
	return ctx.Response().Json(http.StatusOK, simulationResponse{
		Status: "SIMULATED", Stored: false,
		PolicyVersion: simulatedPolicyVersion{
			ID: t.VersionID, Number: t.VersionNumber, Status: t.Status, ProductCode: t.ProductCode, Scope: t.Scope,
			Checksum: nonEmpty(t.Checksum),
		},
		outcomeResponse: toOutcomeResponse(result.Outcome),
	})
}

type backtestCountsResponse struct {
	Approve      int     `json:"approve"`
	Refer        int     `json:"refer"`
	Reject       int     `json:"reject"`
	ApprovalRate float64 `json:"approval_rate"`
}

type backtestConfusionMatrixResponse struct {
	Approve map[string]int `json:"APPROVE"`
	Refer   map[string]int `json:"REFER"`
	Reject  map[string]int `json:"REJECT"`
}

type backtestResponse struct {
	Status            string                          `json:"status"`
	Stored            bool                            `json:"stored"`
	PolicyVersion     simulatedPolicyVersion          `json:"policy_version"`
	ProductCode       string                          `json:"product_code"`
	SampleCount       int                             `json:"sample_count"`
	EvaluatedCount    int                             `json:"evaluated_count"`
	SkippedCount      int                             `json:"skipped_count"`
	ChangedCount      int                             `json:"changed_count"`
	Baseline          backtestCountsResponse          `json:"baseline"`
	Candidate         backtestCountsResponse          `json:"candidate"`
	ApprovalRateDelta float64                         `json:"approval_rate_delta"`
	ConfusionMatrix   backtestConfusionMatrixResponse `json:"confusion_matrix"`
	DurationMS        int64                           `json:"duration_ms"`
}

// Backtest replays a slice of historical decision.runs against a candidate policy version
// without mutating production data (FEAT-02): {"product_code"?, "from"?, "to"?, "sample_limit"?}.
func (c *SimulationController) Backtest(ctx http.Context) http.Response {
	req := application.BacktestRequest{
		ActorID:   actorID(ctx),
		VersionID: ctx.Request().Route("version_id"),
	}
	if ctx.Request().Origin().Body != nil {
		var body map[string]any
		if err := ctx.Request().Bind(&body); err == nil && body != nil {
			var details []responses.Detail
			for k := range body {
				switch k {
				case "product_code", "from", "to", "sample_limit":
				default:
					details = append(details, responses.Detail{Field: k, Issue: "not_allowed"})
				}
			}
			if v, ok := stringField(body, "product_code", &details); ok {
				req.ProductCode = v
			}
			if raw, ok := stringField(body, "from", &details); ok && raw != "" {
				t, err := time.Parse(time.RFC3339, raw)
				if err != nil {
					details = append(details, responses.Detail{Field: "from", Issue: "invalid_format"})
				} else {
					req.From = &t
				}
			}
			if raw, ok := stringField(body, "to", &details); ok && raw != "" {
				t, err := time.Parse(time.RFC3339, raw)
				if err != nil {
					details = append(details, responses.Detail{Field: "to", Issue: "invalid_format"})
				} else {
					req.To = &t
				}
			}
			if lim := intField(body, "sample_limit", &details); lim != nil {
				if *lim < application.MinBacktestSampleSize || *lim > application.MaxBacktestLimit {
					details = append(details, responses.Detail{Field: "sample_limit", Issue: "must_be_between_20_and_2000"})
				} else {
					req.SampleLimit = *lim
				}
			}
			if len(details) > 0 {
				sort.SliceStable(details, func(i, j int) bool { return details[i].Field < details[j].Field })
				return responses.ValidationError(ctx, "invalid backtest request", details...)
			}
		}
	}

	result, err := c.service.Backtest(ctx.Context(), req)
	if err != nil {
		return c.fail(ctx, err)
	}
	t := result.Target
	return ctx.Response().Json(http.StatusOK, backtestResponse{
		Status: "BACKTESTED",
		Stored: false,
		PolicyVersion: simulatedPolicyVersion{
			ID: t.VersionID, Number: t.VersionNumber, Status: t.Status, ProductCode: t.ProductCode, Scope: t.Scope,
			Checksum: nonEmpty(t.Checksum),
		},
		ProductCode:       result.ProductCode,
		SampleCount:       result.SampleCount,
		EvaluatedCount:    result.EvaluatedCount,
		SkippedCount:      result.SkippedCount,
		ChangedCount:      result.ChangedCount,
		Baseline:          backtestCountsResponse(result.Baseline),
		Candidate:         backtestCountsResponse(result.Candidate),
		ApprovalRateDelta: result.ApprovalRateDelta,
		ConfusionMatrix: backtestConfusionMatrixResponse{
			Approve: result.ConfusionMatrix.Approve,
			Refer:   result.ConfusionMatrix.Refer,
			Reject:  result.ConfusionMatrix.Reject,
		},
		DurationMS: result.DurationMS,
	})
}

// fail maps an error to the standard envelope. The reason a version cannot be evaluated is
// returned: it describes the analyst's own draft, not data of another party.
func (c *SimulationController) fail(ctx http.Context, err error) http.Response {
	var invalid *decision.InputError
	var notEvaluable *application.NotEvaluableError
	switch {
	case errors.As(err, &invalid):
		details := make([]responses.Detail, 0, len(invalid.Issues))
		for _, i := range invalid.Issues {
			details = append(details, responses.Detail{Field: i.Field, Issue: i.Issue, Message: i.Message})
		}
		sort.SliceStable(details, func(i, j int) bool { return details[i].Field < details[j].Field })
		return responses.ValidationError(ctx, "the applicant data is invalid", details...)
	case errors.As(err, &notEvaluable):
		return responses.Error(ctx, http.StatusUnprocessableEntity, responses.CodePolicyNotEvaluable,
			"the policy version cannot be evaluated as it is; "+notEvaluable.Reason)
	case errors.Is(err, application.ErrVersionNotFound):
		return responses.NotFound(ctx, codePolicyVersionNotFound, "policy version not found")
	default:
		logging.Default().Error(ctx.Context(), "simulation: request failed", err)
		return responses.Internal(ctx)
	}
}
