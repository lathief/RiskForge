package routes

import (
	"context"
	"time"

	"github.com/goravel/framework/contracts/http"
	"github.com/goravel/framework/contracts/route"

	"github.com/lathief/RiskForge/app/facades"
	"github.com/lathief/RiskForge/app/http/controllers"
	"github.com/lathief/RiskForge/app/http/middleware"
	auditapp "github.com/lathief/RiskForge/app/modules/audit/application"
	auditinfra "github.com/lathief/RiskForge/app/modules/audit/infrastructure"
	"github.com/lathief/RiskForge/app/platform/database"
	"github.com/lathief/RiskForge/app/platform/lifecycle"
	"github.com/lathief/RiskForge/app/platform/logging"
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

// routeDeps holds shared cross-cutting dependencies wired once in the composition root.
type routeDeps struct {
	dbManager     *database.Manager
	auditDB       *database.Manager
	auditRecorder *auditapp.Recorder
	recordAudit   func(ctx context.Context, action, aggregateType, aggregateID, actorID string, data map[string]any) error
	authenticate  http.Middleware
	loginLimit    http.Middleware
	decisionLimit http.Middleware
	analysisLimit http.Middleware
	backtestLimit http.Middleware
}

func Api() {
	dbManager := database.NewManager(facades.DB())
	registerPlatformRoutes(dbManager)

	ratelimit.SetEnabled(facades.Config().GetBool("ratelimit.enabled", true))
	Limiters.ConfigureFrom(facades.Config())
	middleware.SetTrustedProxies(
		facades.Config().GetString("http.proxy_header_env"),
		facades.Config().GetString("http.trusted_proxy_env"),
	)
	middleware.InFlight.SetLimit(facades.Config().GetInt("http.max_in_flight", middleware.DefaultMaxInFlight))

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

	deps := &routeDeps{
		dbManager:     dbManager,
		auditDB:       auditDB,
		auditRecorder: auditRecorder,
		recordAudit:   recordAudit,
		loginLimit:    middleware.NewRateLimit(Limiters.Login, middleware.ByIP),
		decisionLimit: middleware.NewRateLimit(Limiters.Decision, middleware.ByUser).SkipAPIClients(),
		analysisLimit: middleware.NewRateLimit(Limiters.Analysis, middleware.ByUser),
		backtestLimit: middleware.NewRateLimit(Limiters.Backtest, middleware.ByUser),
	}

	catalogSvc := buildCatalogService(deps)
	dictSvc := buildDictionaryService(deps)
	policySvc := buildPolicyService(deps, catalogSvc, dictSvc)
	authCtrl, userCtrl, apiClientCtrl, authenticate := buildIdentityModule(deps, catalogSvc)
	deps.authenticate = authenticate

	registerMetricsRoute(deps)
	facades.Route().Prefix("/api/v1").Group(func(router route.Router) {
		registerIdentityRoutes(router, deps, authCtrl, userCtrl, apiClientCtrl)
		registerCatalogRoutes(router, deps, catalogSvc)
		registerDictionaryRoutes(router, deps, dictSvc)
		registerPolicyRoutes(router, deps, policySvc)
		registerSimulationRoutes(router, deps, policySvc)
		registerApprovalRoutes(router, deps, catalogSvc, policySvc)
		decisionHistory := registerDecisionRoutes(router, deps, policySvc)
		registerAuditRoutes(router, deps, decisionHistory)
	})
}

func registerPlatformRoutes(dbManager *database.Manager) {
	health := controllers.NewHealthController(func(ctx context.Context) error {
		var one []int
		return dbManager.WithModule(logging.ModulePlatform).Querier(ctx).Select(&one, "SELECT 1")
	}, lifecycle.Process())
	facades.Route().Get("/health/live", health.Live)
	facades.Route().Get("/health/ready", health.Ready)
	facades.Route().Fallback(middleware.NotFound)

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
}

func configDurationSeconds(key string, def int) time.Duration {
	return time.Duration(facades.Config().GetInt(key, def)) * time.Second
}
