package ruleengine_test

import (
	"math/big"
	"testing"

	policydomain "github.com/lathief/RiskForge/app/modules/policy/domain"
	"github.com/lathief/RiskForge/app/modules/ruleengine"
)

func fuzzEnv() ruleengine.Environment {
	return ruleengine.NewEnvironment([]ruleengine.Variable{
		{Code: "age_years", Type: ruleengine.TypeInteger},
		{Code: "monthly_income", Type: ruleengine.TypeDecimal},
		{Code: "existing_installment", Type: ruleengine.TypeDecimal},
		{Code: "employment_tenure_months", Type: ruleengine.TypeInteger},
		{Code: "slik_max_kol", Type: ruleengine.TypeInteger},
		{Code: "is_blacklisted", Type: ruleengine.TypeBoolean},
		{Code: "dsr_ratio", Type: ruleengine.TypeDecimal},
	})
}

func fuzzFacts() ruleengine.Facts {
	return ruleengine.Facts{
		"age_years":                big.NewRat(29, 1),
		"monthly_income":           big.NewRat(12000000, 1),
		"existing_installment":     big.NewRat(2500000, 1),
		"employment_tenure_months": big.NewRat(36, 1),
		"slik_max_kol":             big.NewRat(1, 1),
		"is_blacklisted":           false,
		"dsr_ratio":                big.NewRat(5, 24),
	}
}

func FuzzAnalyze(f *testing.F) {
	seeds := []string{
		"age_years >= 21",
		"is_blacklisted == false && slik_max_kol <= 2",
		"existing_installment / monthly_income <= 0.30",
		"slik_max_kol in [1, 2]",
		"not is_blacklisted and age_years >= 21",
		"age_years == nil || age_years >= 18",
		`age_years > "21"`,
		"len(age_years) > 0",
		"age_years ?? 21",
		"age_years ** 2 > 100",
		"((((age_years + 1) - 1) * 2) / 2) >= 0",
		"",
		"   ",
		"\x00\xff",
		"1 / 0 == 1",
		"age_years in [1, true]",
		"$env",
		"age_years > 21 ? true : false",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	env := fuzzEnv()
	f.Fuzz(func(t *testing.T, expression string) {
		if len(expression) > 2048 {
			return
		}
		a1 := ruleengine.Analyze(expression, env)
		a2 := ruleengine.Analyze(expression, env)
		if a1.OK() != a2.OK() || len(a1.Issues) != len(a2.Issues) || len(a1.Variables) != len(a2.Variables) {
			t.Fatalf("Analyze is not deterministic for %q", expression)
		}
	})
}

func FuzzCompileRules(f *testing.F) {
	seeds := []string{
		"age_years >= 21",
		"existing_installment / monthly_income <= 0.30",
		"slik_max_kol in [1, 2]",
		"age_years / 0 == 1",
		"is_blacklisted == false",
		"!(age_years < 18) && (monthly_income - existing_installment) >= 1000000",
		"unknown_var == 1",
		"1 + 2",
		"age_years % 0 == 0",
		"not (is_blacklisted or slik_max_kol > 3)",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	env := fuzzEnv()
	facts := fuzzFacts()
	f.Fuzz(func(t *testing.T, expression string) {
		if len(expression) > 1024 {
			return
		}
		compiled, err := ruleengine.CompileRules([]ruleengine.Rule{{
			Code:       "RAC_FUZZ",
			ReasonCode: "FUZZ_REASON",
			Expression: expression,
			Action:     ruleengine.ActionReject,
		}}, env)
		if err != nil {
			return
		}
		// Any compiled rule must evaluate without panicking against valid facts (or nil facts).
		_, _ = compiled.Evaluate(facts)
		_, _ = compiled.Evaluate(ruleengine.Facts{
			"age_years":                nil,
			"monthly_income":           big.NewRat(0, 1),
			"existing_installment":     big.NewRat(0, 1),
			"employment_tenure_months": nil,
			"slik_max_kol":             nil,
			"is_blacklisted":           nil,
			"dsr_ratio":                nil,
		})
	})
}

func FuzzParseSnapshot(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{}`),
		[]byte(`{"schema_version":1,"dictionary":{"schema_version":1,"variables":[]},"rac_rules":[],"scorecard":null,"decision_matrix":[]}`),
		[]byte(`{"dictionary":{"schema_version":1,"variables":[{"code":"age_years","data_type":"INTEGER","kind":"INPUT","required":true,"nullable":false,"min_value":"18","max_value":"100"}]},"rac_rules":[{"order":1,"rule_code":"RAC_AGE","reason_code":"AGE_LOW","action":"REJECT","expression":"age_years >= 21"}],"scorecard":{"base_score":"300.00","characteristics":[{"code":"AGE","variable_code":"age_years","bins":[{"order":1,"min_inclusive":"18","max_exclusive":"100","points":"100.00"}]}]},"decision_matrix":[{"order":1,"min_score":"0.00","max_score":"1000.00","risk_grade":"A","decision":"APPROVE"}]}`),
		[]byte(`null`),
		[]byte(`[]`),
		[]byte(`{"rac_rules": "invalid"}`),
		[]byte(`{"scorecard":{"base_score":"9999999999999999999999999999999999999999999.99"}}`),
		[]byte{0xff, 0xfe, 0x00, '{'},
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 65536 {
			return
		}
		snap, err := policydomain.ParseSnapshot(raw)
		if err != nil {
			return
		}
		// Any parsed snapshot must never panic when passed to CompilePolicy.
		_, _ = policydomain.CompilePolicy(snap.Content, snap.Dictionary)
	})
}
