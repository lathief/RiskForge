package feature

import (
	"strings"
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

	// Create 4 historical decisions under v1 (min age 21):
	// 2 APPROVED (age 25 and 35), 1 REFER (slik_max_kol=3), 1 REJECT (age 19).
	s.evaluateKey("demo_loan_application", "bt-1", strings.Replace(evaluateBody(`"age_years":29`, `"age_years":25`), "LOAN-APP-DEMO-0001", "BT-APP-1", 1)).AssertOk()
	s.evaluateKey("demo_loan_application", "bt-2", strings.Replace(evaluateBody(`"age_years":29`, `"age_years":35`), "LOAN-APP-DEMO-0001", "BT-APP-2", 1)).AssertOk()
	s.evaluateKey("demo_loan_application", "bt-3", strings.Replace(evaluateBody(`"slik_max_kol":1`, `"slik_max_kol":3`), "LOAN-APP-DEMO-0001", "BT-APP-3", 1)).AssertOk()
	s.evaluateKey("demo_loan_application", "bt-4", strings.Replace(evaluateBody(`"age_years":29`, `"age_years":19`), "LOAN-APP-DEMO-0001", "BT-APP-4", 1)).AssertOk()

	// Create a stricter draft v2 raising minimum age from 21 to 30:
	// BT-APP-1 (age 25, previously APPROVE) transitions to REJECT!
	// BT-APP-3 (age 29, previously REFER) transitions to REJECT!
	v2 := s.stricterDraft(policyID, "", 30)

	runsBefore := s.rows("decision.runs")
	requestsBefore := s.rows("decision.requests")

	// Only policy:simulate callers (RISK_ANALYST) may backtest.
	s.send("demo_auditor", "POST", versionsPath+"/"+v2+"/backtest", `{}`).AssertForbidden()
	s.send("demo_loan_application", "POST", versionsPath+"/"+v2+"/backtest", `{}`).AssertForbidden()

	resp := s.send("demo_analyst", "POST", versionsPath+"/"+v2+"/backtest", `{"sample_limit":100}`)
	resp.AssertOk()
	body := s.json(resp)

	s.Equal("BACKTESTED", body["status"])
	s.Equal(false, body["stored"])
	s.Equal("KTA_DEMO", body["product_code"])
	s.Equal(float64(4), body["sample_count"])
	s.Equal(float64(4), body["evaluated_count"])
	s.Equal(float64(0), body["skipped_count"])
	s.Equal(float64(2), body["changed_count"])

	// Baseline: 2/4 APPROVE (50%), 1 REFER, 1 REJECT. Candidate: 1/4 APPROVE (25%), 0 REFER, 3 REJECT.
	s.Equal(map[string]any{"approve": float64(2), "refer": float64(1), "reject": float64(1), "approval_rate": float64(50)}, body["baseline"])
	s.Equal(map[string]any{"approve": float64(1), "refer": float64(0), "reject": float64(3), "approval_rate": float64(25)}, body["candidate"])
	s.Equal(float64(-25), body["approval_rate_delta"])

	cm := body["confusion_matrix"].(map[string]any)
	s.Equal(map[string]any{"APPROVE": float64(1), "REFER": float64(0), "REJECT": float64(1)}, cm["APPROVE"])
	s.Equal(map[string]any{"APPROVE": float64(0), "REFER": float64(0), "REJECT": float64(1)}, cm["REFER"])
	s.Equal(map[string]any{"APPROVE": float64(0), "REFER": float64(0), "REJECT": float64(1)}, cm["REJECT"])

	// Production decision tables are completely untouched.
	s.Equal(runsBefore, s.rows("decision.runs"))
	s.Equal(requestsBefore, s.rows("decision.requests"))
}
