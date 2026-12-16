package routes

import (
	"context"
	"time"

	"github.com/goravel/framework/contracts/route"

	"github.com/lathief/RiskForge/app/facades"
	"github.com/lathief/RiskForge/app/http/controllers"
	"github.com/lathief/RiskForge/app/http/middleware"
	approvalapp "github.com/lathief/RiskForge/app/modules/approval/application"
	approvalinfra "github.com/lathief/RiskForge/app/modules/approval/infrastructure"
	auditapp "github.com/lathief/RiskForge/app/modules/audit/application"
	auditinfra "github.com/lathief/RiskForge/app/modules/audit/infrastructure"
	catalogapp "github.com/lathief/RiskForge/app/modules/catalog/application"
	cataloginfra "github.com/lathief/RiskForge/app/modules/catalog/infrastructure"
	decisionapp "github.com/lathief/RiskForge/app/modules/decision/application"
	decisioninfra "github.com/lathief/RiskForge/app/modules/decision/infrastructure"
	dictionaryapp "github.com/lathief/RiskForge/app/modules/dictionary/application"
	dictionaryinfra "github.com/lathief/RiskForge/app/modules/dictionary/infrastructure"
	identityapp "github.com/lathief/RiskForge/app/modules/identity/application"
	"github.com/lathief/RiskForge/app/modules/identity/domain"
	identityinfra "github.com/lathief/RiskForge/app/modules/identity/infrastructure"
	policyapp "github.com/lathief/RiskForge/app/modules/policy/application"
	policyinfra "github.com/lathief/RiskForge/app/modules/policy/infrastructure"
	simulationapp "github.com/lathief/RiskForge/app/modules/simulation/application"
	simulationinfra "github.com/lathief/RiskForge/app/modules/simulation/infrastructure"
	"github.com/lathief/RiskForge/app/platform/database"
	"github.com/lathief/RiskForge/app/platform/lifecycle"
	"github.com/lathief/RiskForge/app/platform/logging"
	"github.com/lathief/RiskForge/app/platform/metrics"
	"github.com/lathief/RiskForge/app/platform/ratelimit"
	"github.com/lathief/RiskForge/app/support"
)

// Module labels used in every log type.
const (
	moduleIdentity   = "identity"
	moduleCatalog    = "catalog"
	moduleDictionary = "dictionary"
	modulePolicy     = "policy"
	moduleDecision   = "decision"
	moduleSimulation = "simulation"
	moduleApproval   = "approval"
	moduleAudit      = "audit"
	moduleDocs       = "docs"
	moduleMetrics    = "metrics"
)

func Api() {
	// Composition root. Each module's repositories get a manager labelled with the module,
	// so query.log shows which module issued a statement.
	dbManager := database.NewManager(facades.DB())

	health := controllers.NewHealthController(func(ctx context.Context) error {
		var one []int
		return dbManager.WithModule(logging.ModulePlatform).Querier(ctx).Select(&one, "SELECT 1")
	}, lifecycle.Process())
	facades.Route().Get("/health/live", health.Live)
	facades.Route().Get("/health/ready", health.Ready)
	facades.Route().Fallback(middleware.NotFound)

	// Rate limits (RF-023, SEC-02, M4-SEC-04). The limiters are shared per process; each guards
	// the routes named in config/ratelimit.go.
	ratelimit.SetEnabled(facades.Config().GetBool("ratelimit.enabled", true))
	Limiters.ConfigureFrom(facades.Config())
	middleware.SetTrustedProxies(
		facades.Config().GetString("http.proxy_header_env"),
		facades.Config().GetString("http.trusted_proxy_env"),
	)
	middleware.InFlight.SetLimit(facades.Config().GetInt("http.max_in_flight", middleware.DefaultMaxInFlight))
	loginLimit := middleware.NewRateLimit(Limiters.Login, middleware.ByIP)
	decisionLimit := middleware.NewRateLimit(Limiters.Decision, middleware.ByUser).SkipAPIClients()
	analysisLimit := middleware.NewRateLimit(Limiters.Analysis, middleware.ByUser)
	backtestLimit := middleware.NewRateLimit(Limiters.Backtest, middleware.ByUser)

	// DX-001: Swagger UI and the raw contract, local/testing only (enforced at startup).
	// These tooling routes are not part of the API contract and are excluded from the
	// OpenAPI/Postman parity check (tests/feature/api_contract_test.go).
	if support.DocsEnabled(facades.Config().GetString("docs.enabled"), facades.Config().GetString("app.env")) {
		docs := controllers.NewDocsController(
			facades.App().BasePath("api", "openapi", "openapi.yaml"),
			facades.App().PublicPath("swagger"),
		)
		docsModule := middleware.NewModule(moduleDocs)
		facades.Route().Middleware(docsModule).Get("/swagger", docs.Swagger)
		facades.Route().Middleware(docsModule).Get("/swagger/assets/{file}", docs.Asset)
		facades.Route().Middleware(docsModule).Get("/openapi.yaml", docs.Spec)
	}

	auditDB := dbManager.WithModule(moduleAudit)
	auditRecorder := auditapp.NewRecorder(auditinfra.NewEventRepository(auditDB))
	recordAudit := func(ctx context.Context, action, aggregateType, aggregateID, actorID string, data map[string]any) error {
		return auditRecorder.Record(ctx, auditapp.Event{
			Action: action, AggregateType: aggregateType, AggregateID: aggregateID, ActorID: actorID, Data: data,
		})
	}
	middleware.SetAccessDeniedHook(func(ctx context.Context, actorID, method, path, required string) {
		aggID := method + " " + path
		if len(aggID) > 64 {
			aggID = aggID[:64]
		}
		_ = auditRecorder.Record(ctx, auditapp.Event{
			Action: "ACCESS_DENIED", AggregateType: "ACCESS_CONTROL", AggregateID: aggID, ActorID: actorID,
			Data: map[string]any{"method": method, "path": path, "required_permission": required},
		})
	})

	// One shared hasher: its semaphore bounds password hashing across all requests.
	hasher := identityinfra.NewPasswordHasher(
		facades.Hash(),
		facades.Config().GetInt("hashing.limits.max_concurrent", 0),
		time.Duration(facades.Config().GetInt("hashing.limits.queue_timeout_ms", 1000))*time.Millisecond,
	)
	identityDB := dbManager.WithModule(moduleIdentity)
	userRepo := identityinfra.NewUserRepository(identityDB)
	identityAudit := identityinfra.NewAuditLog(auditRecorder)
	authService := identityapp.NewAuthService(userRepo, hasher).
		WithSessions(userRepo, identityDB).
		WithAudit(identityAudit).
		WithErrorLogger(logging.Default().Error).
		WithLockout(identityapp.LockoutConfig{
			Threshold:    facades.Config().GetInt("auth.lockout.threshold", 5),
			BaseDuration: time.Duration(facades.Config().GetInt("auth.lockout.base_seconds", 30)) * time.Second,
			MaxDuration:  time.Duration(facades.Config().GetInt("auth.lockout.max_seconds", 900)) * time.Second,
		})
	authController := controllers.NewAuthController(authService)
	userController := controllers.NewUserController(identityapp.NewUserService(userRepo, hasher, identityDB, identityAudit))
	catalogDB := dbManager.WithModule(moduleCatalog)
	catalogService := catalogapp.NewProductService(cataloginfra.NewProductRepository(catalogDB), catalogDB).WithAudit(recordAudit)
	productController := controllers.NewProductController(catalogService)

	apiClientRepo := identityinfra.NewAPIClientRepository(identityDB)
	apiClientService := identityapp.NewAPIClientService(apiClientRepo, identityinfra.NewCatalogProducts(catalogService), identityDB, identityAudit)
	apiClientController := controllers.NewAPIClientController(apiClientService)
	authenticate := middleware.NewAuthenticate(authService).WithAPIClients(apiClientService)
	dictionaryDB := dbManager.WithModule(moduleDictionary)
	dictionaryService := dictionaryapp.NewVariableService(dictionaryinfra.NewVariableRepository(dictionaryDB), dictionaryDB).WithAudit(recordAudit)
	dictionaryController := controllers.NewDictionaryController(dictionaryService)
	canReadDictionary := middleware.NewRequirePermission(domain.PermDictionaryRead)
	canWriteDictionary := middleware.NewRequirePermission(domain.PermDictionaryWrite)
	policyDB := dbManager.WithModule(modulePolicy)
	policyService := policyapp.NewPolicyService(
		policyinfra.NewPolicyRepository(policyDB),
		policyinfra.NewCatalogProducts(catalogService),
		policyinfra.NewDictionaryVersions(dictionaryService),
		policyDB,
	).WithAudit(recordAudit)
	policyController := controllers.NewPolicyController(policyService)
	// Decision API (RF-014, RF-015): reads the active policy through the policy module and
	// stores decisions in the decision schema, one transaction per request.
	decisionDB := dbManager.WithModule(moduleDecision)
	policyResolver := decisioninfra.NewPolicyResolver(policyService)
	registerCacheMetrics(policyResolver)
	registerDBStatsMetrics()
	decisionHistory := decisionapp.NewHistoryService(decisioninfra.NewDecisionRepository(auditDB))
	decisionController := controllers.NewDecisionController(
		decisionapp.NewEvaluationService(policyResolver,
			decisioninfra.NewDecisionRepository(decisionDB), decisionDB)).
		WithHistory(decisionHistory).
		WithProductLimiter(Limiters.Decision).
		WithAccessDeniedHook(func(ctx context.Context, actorID, apiClientID, productCode string) {
			_ = auditRecorder.Record(ctx, auditapp.Event{
				Action: "ACCESS_DENIED", AggregateType: "PRODUCT_SCOPE", AggregateID: productCode, ActorID: actorID,
				Data: map[string]any{"api_client_id": apiClientID, "product_code": productCode, "reason": "product_scope_denied"},
			})
		})
	// Audit search (RF-022): the auditor reads the event log and the decision history. Both
	// only read, so they share the audit module's database manager.
	auditController := controllers.NewAuditController(
		auditapp.NewSearchService(auditinfra.NewEventSearch(auditDB)),
		decisionHistory)
	// Policy simulator (RF-017) and historical portfolio backtesting (FEAT-02): evaluates any
	// version with the evaluation core of the Decision API and writes nothing.
	simulationDB := dbManager.WithModule(moduleSimulation)
	simulationController := controllers.NewSimulationController(
		simulationapp.NewService(simulationinfra.NewPolicySource(policyService)).
			WithSamples(simulationinfra.NewSampleSource(simulationDB)).
			WithAudit(recordAudit))
	canSimulatePolicies := middleware.NewRequirePermission(domain.PermPolicySimulate)
	// Approval workflow configuration (RF-018): the admin manages it (workflow:manage); the
	// admin, approvers, and auditors read it.
	approvalDB := dbManager.WithModule(moduleApproval)
	workflowController := controllers.NewApprovalWorkflowController(approvalapp.NewWorkflowService(
		approvalinfra.NewWorkflowRepository(approvalDB), approvalinfra.NewCatalogProducts(catalogService),
		approvalinfra.IdentityRoles{}, approvalinfra.NewDatabaseAuditLog(approvalDB), approvalDB))
	// Approval state machine (RF-019): approvers act on the active step; analysts see the
	// status of their submissions.
	requestController := controllers.NewApprovalRequestController(approvalapp.NewRequestService(
		approvalinfra.NewRequestRepository(approvalDB), approvalinfra.NewWorkflowRepository(approvalDB),
		approvalinfra.NewPolicyVersions(policyService),
		approvalinfra.NewAuditLog(auditapp.NewRecorder(auditinfra.NewEventRepository(dbManager.WithModule(moduleAudit)))),
		approvalDB), policyService)
	canActOnApprovals := middleware.NewRequirePermission(domain.PermApprovalAct)
	canReadApprovals := middleware.NewRequireAnyPermission(domain.PermApprovalRead, domain.PermPolicySubmit)
	canManageWorkflows := middleware.NewRequirePermission(domain.PermWorkflowManage)
	canReadWorkflows := middleware.NewRequireAnyPermission(domain.PermWorkflowManage, domain.PermApprovalRead)
	canEvaluateDecisions := middleware.NewRequirePermission(domain.PermDecisionEval)
	canReadDecisions := middleware.NewRequirePermission(domain.PermDecisionRead)
	canReadPolicies := middleware.NewRequirePermission(domain.PermPolicyRead)
	canWritePolicies := middleware.NewRequirePermission(domain.PermPolicyWrite)
	canSubmitPolicies := middleware.NewRequirePermission(domain.PermPolicySubmit)
	canReadAudit := middleware.NewRequirePermission(domain.PermAuditRead)
	canReadMetrics := middleware.NewRequirePermission(domain.PermMetricsRead)
	canManageUsers := middleware.NewRequirePermission(domain.PermUserManage)
	canReadProducts := middleware.NewRequirePermission(domain.PermProductRead)
	canWriteProducts := middleware.NewRequirePermission(domain.PermProductWrite)

	identity := middleware.NewModule(moduleIdentity)
	catalog := middleware.NewModule(moduleCatalog)
	dictionary := middleware.NewModule(moduleDictionary)
	policy := middleware.NewModule(modulePolicy)
	decision := middleware.NewModule(moduleDecision)
	simulation := middleware.NewModule(moduleSimulation)
	approval := middleware.NewModule(moduleApproval)
	audit := middleware.NewModule(moduleAudit)

	// Metrics (RF-023): the operator reads them, with a bearer token and metrics:read.
	metricsController := controllers.NewMetricsController(metrics.Default)
	facades.Route().Middleware(middleware.NewModule(moduleMetrics), authenticate, canReadMetrics).Get("/metrics", metricsController.Show)

	facades.Route().Prefix("/api/v1").Group(func(router route.Router) {
		router.Middleware(identity, loginLimit).Post("/auth/login", authController.Login)
		router.Middleware(identity, loginLimit).Post("/auth/refresh", authController.Refresh)
		router.Middleware(identity, authenticate).Post("/auth/logout", authController.Logout)
		router.Middleware(identity, authenticate).Get("/auth/me", authController.Me)

		router.Middleware(identity, authenticate, canManageUsers).Get("/users", userController.Index)
		router.Middleware(identity, authenticate, canManageUsers).Post("/users", userController.Store)
		router.Middleware(identity, authenticate, canManageUsers).Get("/users/{user_id}", userController.Show)
		router.Middleware(identity, authenticate, canManageUsers).Patch("/users/{user_id}", userController.Update)
		router.Middleware(identity, authenticate, canManageUsers).Put("/users/{user_id}/roles", userController.ReplaceRoles)
		router.Middleware(identity, authenticate, canManageUsers).Put("/users/{user_id}/approval-scopes", userController.ReplaceApprovalScopes)

		router.Middleware(identity, authenticate, canManageUsers).Get("/api-clients", apiClientController.Index)
		router.Middleware(identity, authenticate, canManageUsers).Post("/api-clients", apiClientController.Store)
		router.Middleware(identity, authenticate, canManageUsers).Get("/api-clients/{client_id}", apiClientController.Show)
		router.Middleware(identity, authenticate, canManageUsers).Put("/api-clients/{client_id}/products", apiClientController.ReplaceProducts)
		router.Middleware(identity, authenticate, canManageUsers).Post("/api-clients/{client_id}/rotate-key", apiClientController.RotateKey)
		router.Middleware(identity, authenticate, canManageUsers).Post("/api-clients/{client_id}/revoke", apiClientController.Revoke)

		router.Middleware(catalog, authenticate, canReadProducts).Get("/products", productController.Index)
		router.Middleware(catalog, authenticate, canReadProducts).Get("/products/{code}", productController.Show)
		router.Middleware(catalog, authenticate, canWriteProducts).Post("/products", productController.Store)
		router.Middleware(catalog, authenticate, canWriteProducts).Patch("/products/{code}", productController.Update)
		router.Middleware(dictionary, authenticate, canReadDictionary).Get("/dictionary/variables", dictionaryController.Index)
		router.Middleware(dictionary, authenticate, canReadDictionary).Get("/dictionary/variables/{variable_code}", dictionaryController.Show)
		router.Middleware(dictionary, authenticate, canWriteDictionary).Post("/dictionary/variables", dictionaryController.Store)
		router.Middleware(dictionary, authenticate, canWriteDictionary).Patch("/dictionary/variables/{variable_code}", dictionaryController.Update)
		router.Middleware(policy, authenticate, canReadPolicies).Get("/policies", policyController.Index)
		router.Middleware(policy, authenticate, canWritePolicies).Post("/policies", policyController.Store)
		router.Middleware(policy, authenticate, canReadPolicies).Get("/policies/{policy_id}", policyController.Show)
		router.Middleware(policy, authenticate, canWritePolicies).Post("/policies/{policy_id}/clone", policyController.Clone)
		router.Middleware(policy, authenticate, canReadPolicies).Get("/policy-versions/{version_id}", policyController.ShowVersion)
		router.Middleware(policy, authenticate, canWritePolicies).Patch("/policy-versions/{version_id}", policyController.UpdateVersion)
		router.Middleware(policy, authenticate, canReadPolicies).Get("/policy-versions/{version_id}/rac-rules", policyController.ShowRules)
		router.Middleware(policy, authenticate, canWritePolicies).Put("/policy-versions/{version_id}/rac-rules", policyController.ReplaceRules)
		router.Middleware(policy, authenticate, canReadPolicies).Get("/policy-versions/{version_id}/scorecard", policyController.ShowScorecard)
		router.Middleware(policy, authenticate, canWritePolicies).Put("/policy-versions/{version_id}/scorecard", policyController.ReplaceScorecard)
		router.Middleware(policy, authenticate, canWritePolicies).Delete("/policy-versions/{version_id}/scorecard", policyController.DeleteScorecard)
		router.Middleware(policy, authenticate, canReadPolicies).Get("/policy-versions/{version_id}/decision-matrix", policyController.ShowMatrix)
		router.Middleware(policy, authenticate, canWritePolicies).Put("/policy-versions/{version_id}/decision-matrix", policyController.ReplaceMatrix)
		router.Middleware(policy, authenticate, canWritePolicies).Delete("/policy-versions/{version_id}/decision-matrix", policyController.DeleteMatrix)
		router.Middleware(policy, authenticate, canReadPolicies).Get("/policy-versions/{version_id}/test-cases", policyController.ShowTestCases)
		router.Middleware(policy, authenticate, canWritePolicies).Put("/policy-versions/{version_id}/test-cases", policyController.ReplaceTestCases)
		router.Middleware(policy, authenticate, analysisLimit, canSubmitPolicies).Post("/policy-versions/{version_id}/validate", policyController.ValidateVersion)
		// Submit freezes the draft and opens its approval request in one transaction (RF-019).
		router.Middleware(approval, authenticate, canSubmitPolicies).Post("/policy-versions/{version_id}/submit", requestController.Submit)
		router.Middleware(simulation, authenticate, analysisLimit, canSimulatePolicies).Post("/policy-versions/{version_id}/simulate", simulationController.Simulate)
		router.Middleware(simulation, authenticate, backtestLimit, canSimulatePolicies).Post("/policy-versions/{version_id}/backtest", simulationController.Backtest)
		router.Middleware(approval, authenticate, canReadWorkflows).Get("/approval-workflows", workflowController.Index)
		router.Middleware(approval, authenticate, canManageWorkflows).Post("/approval-workflows", workflowController.Store)
		router.Middleware(approval, authenticate, canReadWorkflows).Get("/approval-workflows/{workflow_id}", workflowController.Show)
		router.Middleware(approval, authenticate, canManageWorkflows).Post("/approval-workflows/{workflow_id}/versions", workflowController.StoreVersion)
		router.Middleware(approval, authenticate, canReadWorkflows).Get("/approval-workflow-versions/{workflow_version_id}", workflowController.ShowVersion)
		router.Middleware(approval, authenticate, canReadApprovals).Get("/approval-requests", requestController.Index)
		router.Middleware(approval, authenticate, canReadApprovals).Get("/approval-requests/{request_id}", requestController.Show)
		router.Middleware(approval, authenticate, canActOnApprovals).Post("/approval-requests/{request_id}/actions", requestController.Act)
		router.Middleware(approval, authenticate, analysisLimit, canReadApprovals).Get("/approval-requests/{request_id}/review", requestController.Review)
		router.Middleware(policy, authenticate, analysisLimit, canReadPolicies).Get("/policy-versions/{version_id}/diff", policyController.Diff)
		router.Middleware(decision, authenticate, decisionLimit, canEvaluateDecisions).Post("/decisions/evaluate", decisionController.Evaluate)
		router.Middleware(decision, authenticate, canReadDecisions).Get("/decisions", decisionController.Index)
		router.Middleware(decision, authenticate, canReadDecisions).Get("/decisions/{decision_id}", decisionController.Show)
		router.Middleware(audit, authenticate, canReadAudit).Get("/audit/events", auditController.Events)
		router.Middleware(audit, authenticate, canReadAudit).Get("/audit/decisions", auditController.Decisions)
	})
}
