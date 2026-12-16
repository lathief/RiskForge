package feature

import (
	"fmt"
	"strings"

	"github.com/goravel/framework/contracts/http"

	"github.com/lathief/RiskForge/app/facades"
)

func (s *PolicyTestSuite) TestAdverseActionReasonCodesOnMatrixReferAndReject() {
	s.activate()

	// Matrix REFER (all RAC rules pass, low score 510 -> Grade B REFER):
	// age_years=50 (60/85, shortfall 25), monthly_income=10M + existing_installment=4M -> dsr=0.40 (70/150, shortfall 80),
	// employment_tenure_months=6 (30/100, shortfall 70).
	referBody := evaluateBody(
		`"age_years":29`, `"age_years":50`,
		`"existing_installment":"2500000.00"`, `"existing_installment":"4800000.00"`,
		`"employment_tenure_months":36`, `"employment_tenure_months":6`,
	)
	referResp := s.json(s.evaluate("demo_loan_application", referBody).AssertOk())
	s.Equal("REFER", referResp["final_decision"])
	s.Equal("B", referResp["risk_grade"])
	s.Equal([]any{
		"SCORE_FACTOR_DSR_BAND",
		"SCORE_FACTOR_EMPLOYMENT_TENURE",
		"SCORE_FACTOR_AGE_GROUP",
	}, referResp["reason_codes"], "matrix REFER must return deterministically ranked adverse action reason codes")

	// Matrix REJECT (all RAC rules pass, very low score 420 -> Grade D REJECT):
	// age_years=22 (40/85, shortfall 45), dsr=0.60 (0/150, shortfall 150), tenure=6 (30/100, shortfall 70).
	rejectBody := evaluateBody(
		`"age_years":29`, `"age_years":22`,
		`"existing_installment":"2500000.00"`, `"existing_installment":"7200000.00"`,
		`"employment_tenure_months":36`, `"employment_tenure_months":6`,
	)
	rejectResp := s.json(s.evaluate("demo_loan_application", rejectBody).AssertOk())
	s.Equal("REJECT", rejectResp["final_decision"])
	s.Equal("D", rejectResp["risk_grade"])
	s.Equal([]any{
		"SCORE_FACTOR_DSR_BAND",
		"SCORE_FACTOR_EMPLOYMENT_TENURE",
		"SCORE_FACTOR_AGE_GROUP",
	}, rejectResp["reason_codes"], "matrix REJECT must return deterministically ranked adverse action reason codes")
}

func (s *PolicyTestSuite) TestHistoricalBacktestingComputesConfusionMatrixWithoutMutatingProductionData() {
	s.activate()
	policyID, _ := s.activeIDs()

	// Create 20 historical decisions under v1 (min age 21):
	// 10 APPROVED (5 age 25, 5 age 35), 5 REFER (slik_max_kol=3), 5 REJECT (age 19).
	for i := range 5 {
		s.evaluateKey("demo_loan_application", fmt.Sprintf("bt-1-%d", i), strings.Replace(evaluateBody(`"age_years":29`, `"age_years":25`), "LOAN-APP-DEMO-0001", fmt.Sprintf("BT-APP-1-%d", i), 1)).AssertOk()
		s.evaluateKey("demo_loan_application", fmt.Sprintf("bt-2-%d", i), strings.Replace(evaluateBody(`"age_years":29`, `"age_years":35`), "LOAN-APP-DEMO-0001", fmt.Sprintf("BT-APP-2-%d", i), 1)).AssertOk()
		s.evaluateKey("demo_loan_application", fmt.Sprintf("bt-3-%d", i), strings.Replace(evaluateBody(`"slik_max_kol":1`, `"slik_max_kol":3`), "LOAN-APP-DEMO-0001", fmt.Sprintf("BT-APP-3-%d", i), 1)).AssertOk()
		s.evaluateKey("demo_loan_application", fmt.Sprintf("bt-4-%d", i), strings.Replace(evaluateBody(`"age_years":29`, `"age_years":19`), "LOAN-APP-DEMO-0001", fmt.Sprintf("BT-APP-4-%d", i), 1)).AssertOk()
	}

	// Create a stricter draft v2 raising minimum age from 21 to 30:
	// 5 BT-APP-1-* (age 25, previously APPROVE) transition to REJECT!
	// 5 BT-APP-3-* (age 29, previously REFER) transition to REJECT!
	v2 := s.stricterDraft(policyID, "", 30)

	runsBefore := s.rows("decision.runs")
	requestsBefore := s.rows("decision.requests")

	// Only policy:simulate callers (RISK_ANALYST) may backtest.
	s.send("demo_auditor", "POST", versionsPath+"/"+v2+"/backtest", `{}`).AssertForbidden()
	s.send("demo_loan_application", "POST", versionsPath+"/"+v2+"/backtest", `{}`).AssertForbidden()

	// Cross-product and below-k-anonymity-floor requests are rejected with 422.
	s.send("demo_analyst", "POST", versionsPath+"/"+v2+"/backtest", `{"product_code":"OTHER_PRODUCT"}`).AssertStatus(http.StatusUnprocessableEntity)
	s.send("demo_analyst", "POST", versionsPath+"/"+v2+"/backtest", `{"sample_limit":5}`).AssertStatus(http.StatusUnprocessableEntity)

	resp := s.send("demo_analyst", "POST", versionsPath+"/"+v2+"/backtest", `{"sample_limit":100}`)
	resp.AssertOk()
	body := s.json(resp)

	s.Equal("BACKTESTED", body["status"])
	s.Equal(false, body["stored"])
	s.Equal("KTA_DEMO", body["product_code"])
	s.Equal(float64(20), body["sample_count"])
	s.Equal(float64(20), body["evaluated_count"])
	s.Equal(float64(0), body["skipped_count"])
	s.Equal(float64(10), body["changed_count"])

	// Baseline: 10/20 APPROVE (50%), 5 REFER, 5 REJECT. Candidate: 5/20 APPROVE (25%), 0 REFER, 15 REJECT.
	s.Equal(map[string]any{"approve": float64(10), "refer": float64(5), "reject": float64(5), "approval_rate": float64(50)}, body["baseline"])
	s.Equal(map[string]any{"approve": float64(5), "refer": float64(0), "reject": float64(15), "approval_rate": float64(25)}, body["candidate"])
	s.Equal(float64(-25), body["approval_rate_delta"])

	cm := body["confusion_matrix"].(map[string]any)
	s.Equal(map[string]any{"APPROVE": float64(5), "REFER": float64(0), "REJECT": float64(5)}, cm["APPROVE"])
	s.Equal(map[string]any{"APPROVE": float64(0), "REFER": float64(0), "REJECT": float64(5)}, cm["REFER"])
	s.Equal(map[string]any{"APPROVE": float64(0), "REFER": float64(0), "REJECT": float64(5)}, cm["REJECT"])

	// Backtest execution is recorded in append-only audit.events.
	var auditCount []int
	s.Require().NoError(facades.DB().Select(&auditCount,
		`SELECT COUNT(*) FROM audit.events WHERE action = 'POLICY_BACKTEST_EXECUTED' AND aggregate_id = $1`, v2))
	s.Equal(1, auditCount[0])

	// Production decision tables are completely untouched.
	s.Equal(runsBefore, s.rows("decision.runs"))
	s.Equal(requestsBefore, s.rows("decision.requests"))
}
