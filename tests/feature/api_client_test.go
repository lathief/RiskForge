package feature

import (
	"strings"

	"github.com/goravel/framework/contracts/http"

	"github.com/lathief/RiskForge/app/facades"
	"github.com/lathief/RiskForge/app/platform/ratelimit"
	"github.com/lathief/RiskForge/routes"
)

func (s *PolicyTestSuite) TestScopedAPIClientIsolationDualKeyRotationAndDecisionHistory() {
	s.activate()
	// Create a second active product to verify per-product isolation.
	s.Require().NoError(facades.DB().Statement(
		`INSERT INTO catalog.products (code, name, status) VALUES ('KTA_OTHER', 'Other product', 'ACTIVE') ON CONFLICT (code) DO NOTHING`))
	s.T().Cleanup(func() {
		_ = facades.DB().Statement(`TRUNCATE TABLE audit.events, decision.rule_traces, decision.runs, decision.requests`)
		_ = facades.DB().Statement(`DELETE FROM identity.api_clients`)
		_ = facades.DB().Statement(`DELETE FROM identity.users WHERE username LIKE 'svc_client_%'`)
		_ = facades.DB().Statement(`DELETE FROM catalog.products WHERE code = 'KTA_OTHER'`)
	})

	// Non-admin cannot manage API clients.
	s.send("demo_analyst", "POST", "/api/v1/api-clients", `{"name":"x","product_codes":["KTA_DEMO"]}`).AssertForbidden()

	// Admin provisions an API client scoped strictly to KTA_DEMO with custom per-client rate limit.
	createResp := s.send("demo_admin", "POST", "/api/v1/api-clients",
		`{"name":"KTA Origination","product_codes":["KTA_DEMO"],"rate_limit_per_min":60,"rate_limit_burst":3}`)
	createResp.AssertCreated().AssertHeader("Cache-Control", "no-store")
	created := s.json(createResp)
	clientID := created["id"].(string)
	key1 := created["api_key"].(string)
	s.True(strings.HasPrefix(key1, "rfk_"))
	s.Equal([]any{"KTA_DEMO"}, created["product_codes"])

	// Show never reveals the raw key.
	shown := s.json(s.send("demo_admin", "GET", "/api/v1/api-clients/"+clientID, "").AssertOk())
	s.NotContains(shown, "api_key")
	s.Equal(created["key_prefix"], shown["key_prefix"])

	callWithKey := func(apiKey, method, path, idempKey, body string) map[string]any {
		req := s.Http(s.T()).WithHeader("Content-Type", "application/json").WithHeader("X-API-Key", apiKey)
		if idempKey != "" {
			req = req.WithHeader("Idempotency-Key", idempKey)
		}
		switch method {
		case "POST":
			r, err := req.Post(path, strings.NewReader(body))
			s.Require().NoError(err)
			r.AssertOk()
			return s.json(r)
		default:
			r, err := req.Get(path)
			s.Require().NoError(err)
			r.AssertOk()
			return s.json(r)
		}
	}

	// API client can evaluate KTA_DEMO.
	dec1 := callWithKey(key1, "POST", evaluatePath, "api-cli-eval-1", evaluateBody())
	decisionID := dec1["decision_id"].(string)
	s.Equal("APPROVE", dec1["final_decision"])

	// API client is FORBIDDEN on another product (KTA_OTHER) and on non-decision routes (/api/v1/policies).
	forbiddenProd, err := s.Http(s.T()).WithHeader("Content-Type", "application/json").
		WithHeader("X-API-Key", key1).WithHeader("Idempotency-Key", "api-cli-other-1").
		Post(evaluatePath, strings.NewReader(strings.Replace(evaluateBody(), `"product_code":"KTA_DEMO"`, `"product_code":"KTA_OTHER"`, 1)))
	s.Require().NoError(err)
	forbiddenProd.AssertForbidden()

	forbiddenPolicy, err := s.Http(s.T()).WithHeader("X-API-Key", key1).Get("/api/v1/policies")
	s.Require().NoError(err)
	forbiddenPolicy.AssertForbidden()

	// Another consumer makes a decision; our API client's GET /api/v1/decisions sees ONLY its own decision.
	otherDec := s.json(s.evaluateKey("demo_loan_application", "jwt-consumer-1", evaluateBody()).AssertOk())
	listResp := callWithKey(key1, "GET", "/api/v1/decisions", "", "")
	items := dataOf(listResp)
	s.Require().Len(items, 1)
	s.Equal(decisionID, items[0]["decision_id"])

	// Reading the other consumer's decision by ID returns 404.
	otherRead, err := s.Http(s.T()).WithHeader("X-API-Key", key1).Get("/api/v1/decisions/" + otherDec["decision_id"].(string))
	s.Require().NoError(err)
	otherRead.AssertNotFound()

	// Dual-key zero-downtime rotation: both key1 (secondary) and key2 (primary) work during grace period.
	rotResp := s.send("demo_admin", "POST", "/api/v1/api-clients/"+clientID+"/rotate-key", `{"grace_period_seconds":3600}`)
	rotResp.AssertOk().AssertHeader("Cache-Control", "no-store")
	rotated := s.json(rotResp)
	key2 := rotated["api_key"].(string)
	s.NotEqual(key1, key2)
	s.NotNil(rotated["secondary_key_prefix"])

	callWithKey(key1, "GET", "/api/v1/decisions/"+decisionID, "", "")
	callWithKey(key2, "GET", "/api/v1/decisions/"+decisionID, "", "")

	// Per-client custom rate limit (burst=3) enforces 429 on 4th evaluate when rate limiting is enabled.
	ratelimit.SetEnabled(true)
	routes.Limiters.ResetAll()
	s.T().Cleanup(func() {
		ratelimit.SetEnabled(false)
		routes.Limiters.ResetAll()
	})
	for i := range 3 {
		r, err := s.Http(s.T()).WithHeader("Content-Type", "application/json").
			WithHeader("X-API-Key", key2).
			WithHeader("Idempotency-Key", "api-cli-rl-"+string(rune('a'+i))).
			Post(evaluatePath, strings.NewReader(evaluateBody()))
		s.Require().NoError(err)
		r.AssertOk()
	}
	r4, err := s.Http(s.T()).WithHeader("Content-Type", "application/json").
		WithHeader("X-API-Key", key2).
		WithHeader("Idempotency-Key", "api-cli-rl-d").
		Post(evaluatePath, strings.NewReader(evaluateBody()))
	s.Require().NoError(err)
	r4.AssertStatus(http.StatusTooManyRequests)
	ratelimit.SetEnabled(false)

	// Revoking the API client invalidates both keys immediately.
	s.send("demo_admin", "POST", "/api/v1/api-clients/"+clientID+"/revoke", `{}`).AssertOk()
	for _, k := range []string{key1, key2} {
		r, err := s.Http(s.T()).WithHeader("X-API-Key", k).Get("/api/v1/decisions")
		s.Require().NoError(err)
		r.AssertUnauthorized()
	}
}
