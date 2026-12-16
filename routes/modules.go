package routes

import (
	"context"
	"time"

	"github.com/goravel/framework/contracts/http"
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
	"github.com/lathief/RiskForge/app/platform/logging"
	"github.com/lathief/RiskForge/app/platform/metrics"
)

func buildCatalogService(deps *routeDeps) *catalogapp.ProductService {
	db := deps.dbManager.WithModule(moduleCatalog)
	return catalogapp.NewProductService(cataloginfra.NewProductRepository(db), db).WithAudit(deps.recordAudit)
}

func buildDictionaryService(deps *routeDeps) *dictionaryapp.VariableService {
	db := deps.dbManager.WithModule(moduleDictionary)
	return dictionaryapp.NewVariableService(dictionaryinfra.NewVariableRepository(db), db).WithAudit(deps.recordAudit)
}

func buildPolicyService(deps *routeDeps, catalogSvc *catalogapp.ProductService, dictSvc *dictionaryapp.VariableService) *policyapp.PolicyService {
	db := deps.dbManager.WithModule(modulePolicy)
	return policyapp.NewPolicyService(
		policyinfra.NewPolicyRepository(db),
		policyinfra.NewCatalogProducts(catalogSvc),
		policyinfra.NewDictionaryVersions(dictSvc),
		db,
	).WithAudit(deps.recordAudit)
}

func buildIdentityModule(deps *routeDeps, catalogSvc *catalogapp.ProductService) (
	*controllers.AuthController,
	*controllers.UserController,
	*controllers.APIClientController,
	http.Middleware,
) {
	hasher := identityinfra.NewPasswordHasher(
		facades.Hash(),
		facades.Config().GetInt("hashing.limits.max_concurrent", 0),
		time.Duration(facades.Config().GetInt("hashing.limits.queue_timeout_ms", 1000))*time.Millisecond,
	)
	identityDB := deps.dbManager.WithModule(moduleIdentity)
	userRepo := identityinfra.NewUserRepository(identityDB)
	identityAudit := identityinfra.NewAuditLog(deps.auditRecorder)
	authSvc := identityapp.NewAuthService(userRepo, hasher).
		WithSessions(userRepo, identityDB).
		WithAudit(identityAudit).
		WithErrorLogger(logging.Default().Error).
		WithLockout(identityapp.LockoutConfig{
			Threshold:    facades.Config().GetInt("auth.lockout.threshold", 5),
			BaseDuration: configDurationSeconds("auth.lockout.base_seconds", 30),
			MaxDuration:  configDurationSeconds("auth.lockout.max_seconds", 900),
		})
	apiClientSvc := identityapp.NewAPIClientService(
		identityinfra.NewAPIClientRepository(identityDB),
		identityinfra.NewCatalogProducts(catalogSvc),
		identityDB,
		identityAudit,
	)
	authCtrl := controllers.NewAuthController(authSvc)
	userCtrl := controllers.NewUserController(identityapp.NewUserService(userRepo, hasher, identityDB, identityAudit))
	apiClientCtrl := controllers.NewAPIClientController(apiClientSvc)
	authenticate := middleware.NewAuthenticate(authSvc).WithAPIClients(apiClientSvc)
	return authCtrl, userCtrl, apiClientCtrl, authenticate
}

func registerMetricsRoute(deps *routeDeps) {
	metricsCtrl := controllers.NewMetricsController(metrics.Default)
	canReadMetrics := middleware.NewRequirePermission(domain.PermMetricsRead)
	facades.Route().Middleware(middleware.NewModule(moduleMetrics), deps.authenticate, canReadMetrics).Get("/metrics", metricsCtrl.Show)
}

func registerIdentityRoutes(
	router route.Router,
	deps *routeDeps,
	authCtrl *controllers.AuthController,
	userCtrl *controllers.UserController,
	apiClientCtrl *controllers.APIClientController,
) {
	mod := middleware.NewModule(moduleIdentity)
	canManageUsers := middleware.NewRequirePermission(domain.PermUserManage)

	router.Middleware(mod, deps.loginLimit).Post("/auth/login", authCtrl.Login)
	router.Middleware(mod, deps.loginLimit).Post("/auth/refresh", authCtrl.Refresh)
	router.Middleware(mod, deps.authenticate).Post("/auth/logout", authCtrl.Logout)
	router.Middleware(mod, deps.authenticate).Get("/auth/me", authCtrl.Me)

	router.Middleware(mod, deps.authenticate, canManageUsers).Get("/users", userCtrl.Index)
	router.Middleware(mod, deps.authenticate, canManageUsers).Post("/users", userCtrl.Store)
	router.Middleware(mod, deps.authenticate, canManageUsers).Get("/users/{user_id}", userCtrl.Show)
	router.Middleware(mod, deps.authenticate, canManageUsers).Patch("/users/{user_id}", userCtrl.Update)
	router.Middleware(mod, deps.authenticate, canManageUsers).Put("/users/{user_id}/roles", userCtrl.ReplaceRoles)
	router.Middleware(mod, deps.authenticate, canManageUsers).Put("/users/{user_id}/approval-scopes", userCtrl.ReplaceApprovalScopes)

	router.Middleware(mod, deps.authenticate, canManageUsers).Get("/api-clients", apiClientCtrl.Index)
	router.Middleware(mod, deps.authenticate, canManageUsers).Post("/api-clients", apiClientCtrl.Store)
	router.Middleware(mod, deps.authenticate, canManageUsers).Get("/api-clients/{client_id}", apiClientCtrl.Show)
	router.Middleware(mod, deps.authenticate, canManageUsers).Put("/api-clients/{client_id}/products", apiClientCtrl.ReplaceProducts)
	router.Middleware(mod, deps.authenticate, canManageUsers).Post("/api-clients/{client_id}/rotate-key", apiClientCtrl.RotateKey)
	router.Middleware(mod, deps.authenticate, canManageUsers).Post("/api-clients/{client_id}/revoke", apiClientCtrl.Revoke)
}

func registerCatalogRoutes(router route.Router, deps *routeDeps, catalogSvc *catalogapp.ProductService) {
	mod := middleware.NewModule(moduleCatalog)
	ctrl := controllers.NewProductController(catalogSvc)
	canRead := middleware.NewRequirePermission(domain.PermProductRead)
	canWrite := middleware.NewRequirePermission(domain.PermProductWrite)

	router.Middleware(mod, deps.authenticate, canRead).Get("/products", ctrl.Index)
	router.Middleware(mod, deps.authenticate, canRead).Get("/products/{code}", ctrl.Show)
	router.Middleware(mod, deps.authenticate, canWrite).Post("/products", ctrl.Store)
	router.Middleware(mod, deps.authenticate, canWrite).Patch("/products/{code}", ctrl.Update)
}

func registerDictionaryRoutes(router route.Router, deps *routeDeps, dictSvc *dictionaryapp.VariableService) {
	mod := middleware.NewModule(moduleDictionary)
	ctrl := controllers.NewDictionaryController(dictSvc)
	canRead := middleware.NewRequirePermission(domain.PermDictionaryRead)
	canWrite := middleware.NewRequirePermission(domain.PermDictionaryWrite)

	router.Middleware(mod, deps.authenticate, canRead).Get("/dictionary/variables", ctrl.Index)
	router.Middleware(mod, deps.authenticate, canRead).Get("/dictionary/variables/{variable_code}", ctrl.Show)
	router.Middleware(mod, deps.authenticate, canWrite).Post("/dictionary/variables", ctrl.Store)
	router.Middleware(mod, deps.authenticate, canWrite).Patch("/dictionary/variables/{variable_code}", ctrl.Update)
}

func registerPolicyRoutes(router route.Router, deps *routeDeps, policySvc *policyapp.PolicyService) {
	mod := middleware.NewModule(modulePolicy)
	ctrl := controllers.NewPolicyController(policySvc)
	canRead := middleware.NewRequirePermission(domain.PermPolicyRead)
	canWrite := middleware.NewRequirePermission(domain.PermPolicyWrite)
	canSubmit := middleware.NewRequirePermission(domain.PermPolicySubmit)

	router.Middleware(mod, deps.authenticate, canRead).Get("/policies", ctrl.Index)
	router.Middleware(mod, deps.authenticate, canWrite).Post("/policies", ctrl.Store)
	router.Middleware(mod, deps.authenticate, canRead).Get("/policies/{policy_id}", ctrl.Show)
	router.Middleware(mod, deps.authenticate, canWrite).Post("/policies/{policy_id}/clone", ctrl.Clone)
	router.Middleware(mod, deps.authenticate, canRead).Get("/policy-versions/{version_id}", ctrl.ShowVersion)
	router.Middleware(mod, deps.authenticate, canWrite).Patch("/policy-versions/{version_id}", ctrl.UpdateVersion)
	router.Middleware(mod, deps.authenticate, canRead).Get("/policy-versions/{version_id}/rac-rules", ctrl.ShowRules)
	router.Middleware(mod, deps.authenticate, canWrite).Put("/policy-versions/{version_id}/rac-rules", ctrl.ReplaceRules)
	router.Middleware(mod, deps.authenticate, canRead).Get("/policy-versions/{version_id}/scorecard", ctrl.ShowScorecard)
	router.Middleware(mod, deps.authenticate, canWrite).Put("/policy-versions/{version_id}/scorecard", ctrl.ReplaceScorecard)
	router.Middleware(mod, deps.authenticate, canWrite).Delete("/policy-versions/{version_id}/scorecard", ctrl.DeleteScorecard)
	router.Middleware(mod, deps.authenticate, canRead).Get("/policy-versions/{version_id}/decision-matrix", ctrl.ShowMatrix)
	router.Middleware(mod, deps.authenticate, canWrite).Put("/policy-versions/{version_id}/decision-matrix", ctrl.ReplaceMatrix)
	router.Middleware(mod, deps.authenticate, canWrite).Delete("/policy-versions/{version_id}/decision-matrix", ctrl.DeleteMatrix)
	router.Middleware(mod, deps.authenticate, canRead).Get("/policy-versions/{version_id}/test-cases", ctrl.ShowTestCases)
	router.Middleware(mod, deps.authenticate, canWrite).Put("/policy-versions/{version_id}/test-cases", ctrl.ReplaceTestCases)
	router.Middleware(mod, deps.authenticate, deps.analysisLimit, canSubmit).Post("/policy-versions/{version_id}/validate", ctrl.ValidateVersion)
	router.Middleware(mod, deps.authenticate, deps.analysisLimit, canRead).Get("/policy-versions/{version_id}/diff", ctrl.Diff)
}

func registerSimulationRoutes(router route.Router, deps *routeDeps, policySvc *policyapp.PolicyService) {
	mod := middleware.NewModule(moduleSimulation)
	db := deps.dbManager.WithModule(moduleSimulation)
	ctrl := controllers.NewSimulationController(
		simulationapp.NewService(simulationinfra.NewPolicySource(policySvc)).
			WithSamples(simulationinfra.NewSampleSource(db)).
			WithAudit(deps.recordAudit),
	)
	canSimulate := middleware.NewRequirePermission(domain.PermPolicySimulate)

	router.Middleware(mod, deps.authenticate, deps.analysisLimit, canSimulate).Post("/policy-versions/{version_id}/simulate", ctrl.Simulate)
	router.Middleware(mod, deps.authenticate, deps.backtestLimit, canSimulate).Post("/policy-versions/{version_id}/backtest", ctrl.Backtest)
}

func registerApprovalRoutes(router route.Router, deps *routeDeps, catalogSvc *catalogapp.ProductService, policySvc *policyapp.PolicyService) {
	mod := middleware.NewModule(moduleApproval)
	db := deps.dbManager.WithModule(moduleApproval)
	workflowRepo := approvalinfra.NewWorkflowRepository(db)
	approvalAudit := approvalinfra.NewAuditLog(deps.auditRecorder)

	workflowCtrl := controllers.NewApprovalWorkflowController(approvalapp.NewWorkflowService(
		workflowRepo, approvalinfra.NewCatalogProducts(catalogSvc),
		approvalinfra.IdentityRoles{}, approvalAudit, db,
	))
	requestCtrl := controllers.NewApprovalRequestController(approvalapp.NewRequestService(
		approvalinfra.NewRequestRepository(db), workflowRepo,
		approvalinfra.NewPolicyVersions(policySvc), approvalAudit, db,
	), policySvc)

	canSubmit := middleware.NewRequirePermission(domain.PermPolicySubmit)
	canAct := middleware.NewRequirePermission(domain.PermApprovalAct)
	canReadApprovals := middleware.NewRequireAnyPermission(domain.PermApprovalRead, domain.PermPolicySubmit)
	canManageWorkflows := middleware.NewRequirePermission(domain.PermWorkflowManage)
	canReadWorkflows := middleware.NewRequireAnyPermission(domain.PermWorkflowManage, domain.PermApprovalRead)

	router.Middleware(mod, deps.authenticate, canSubmit).Post("/policy-versions/{version_id}/submit", requestCtrl.Submit)
	router.Middleware(mod, deps.authenticate, canReadWorkflows).Get("/approval-workflows", workflowCtrl.Index)
	router.Middleware(mod, deps.authenticate, canManageWorkflows).Post("/approval-workflows", workflowCtrl.Store)
	router.Middleware(mod, deps.authenticate, canReadWorkflows).Get("/approval-workflows/{workflow_id}", workflowCtrl.Show)
	router.Middleware(mod, deps.authenticate, canManageWorkflows).Post("/approval-workflows/{workflow_id}/versions", workflowCtrl.StoreVersion)
	router.Middleware(mod, deps.authenticate, canReadWorkflows).Get("/approval-workflow-versions/{workflow_version_id}", workflowCtrl.ShowVersion)
	router.Middleware(mod, deps.authenticate, canReadApprovals).Get("/approval-requests", requestCtrl.Index)
	router.Middleware(mod, deps.authenticate, canReadApprovals).Get("/approval-requests/{request_id}", requestCtrl.Show)
	router.Middleware(mod, deps.authenticate, canAct).Post("/approval-requests/{request_id}/actions", requestCtrl.Act)
	router.Middleware(mod, deps.authenticate, deps.analysisLimit, canReadApprovals).Get("/approval-requests/{request_id}/review", requestCtrl.Review)
}

func registerDecisionRoutes(router route.Router, deps *routeDeps, policySvc *policyapp.PolicyService) *decisionapp.HistoryService {
	mod := middleware.NewModule(moduleDecision)
	db := deps.dbManager.WithModule(moduleDecision)
	policyResolver := decisioninfra.NewPolicyResolver(policySvc)
	registerCacheMetrics(policyResolver)
	registerDBStatsMetrics()

	decisionHistory := decisionapp.NewHistoryService(decisioninfra.NewDecisionRepository(deps.auditDB))
	ctrl := controllers.NewDecisionController(
		decisionapp.NewEvaluationService(policyResolver, decisioninfra.NewDecisionRepository(db), db),
	).
		WithHistory(decisionHistory).
		WithProductLimiter(Limiters.Decision).
		WithAccessDeniedHook(func(ctx context.Context, actorID, apiClientID, productCode string) {
			_ = deps.auditRecorder.Record(ctx, auditapp.Event{
				Action: "ACCESS_DENIED", AggregateType: "PRODUCT_SCOPE", AggregateID: productCode, ActorID: actorID,
				Data: map[string]any{"api_client_id": apiClientID, "product_code": productCode, "reason": "product_scope_denied"},
			})
		})

	canEvaluate := middleware.NewRequirePermission(domain.PermDecisionEval)
	canRead := middleware.NewRequirePermission(domain.PermDecisionRead)

	router.Middleware(mod, deps.authenticate, deps.decisionLimit, canEvaluate).Post("/decisions/evaluate", ctrl.Evaluate)
	router.Middleware(mod, deps.authenticate, canRead).Get("/decisions", ctrl.Index)
	router.Middleware(mod, deps.authenticate, canRead).Get("/decisions/{decision_id}", ctrl.Show)
	return decisionHistory
}

func registerAuditRoutes(router route.Router, deps *routeDeps, decisionHistory *decisionapp.HistoryService) {
	mod := middleware.NewModule(moduleAudit)
	ctrl := controllers.NewAuditController(
		auditapp.NewSearchService(auditinfra.NewEventSearch(deps.auditDB)),
		decisionHistory,
	)
	canRead := middleware.NewRequirePermission(domain.PermAuditRead)

	router.Middleware(mod, deps.authenticate, canRead).Get("/audit/events", ctrl.Events)
	router.Middleware(mod, deps.authenticate, canRead).Get("/audit/decisions", ctrl.Decisions)
}
