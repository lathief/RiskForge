package bootstrap

import (
	"fmt"
	"os"
	"time"

	contractsfoundation "github.com/goravel/framework/contracts/foundation"
	contractsconfiguration "github.com/goravel/framework/contracts/foundation/configuration"
	"github.com/goravel/framework/foundation"

	"github.com/lathief/RiskForge/app/facades"
	"github.com/lathief/RiskForge/app/http/middleware"
	"github.com/lathief/RiskForge/app/platform/lifecycle"
	"github.com/lathief/RiskForge/app/platform/logging"
	"github.com/lathief/RiskForge/config"
	"github.com/lathief/RiskForge/routes"
)

func Boot() contractsfoundation.Application {
	app := foundation.Setup().
		WithMigrations(Migrations).
		WithSeeders(Seeders).
		WithMiddleware(func(handler contractsconfiguration.Middleware) {
			handler.Prepend(middleware.NewRequestID())
			handler.Prepend(middleware.NewSecurityHeaders())
			// After RequestID, so every activity entry carries the correlation ID.
			handler.Append(middleware.NewActivityLog())
			// After ActivityLog, so a request refused for load is still logged and counted.
			handler.Append(middleware.NewInFlightLimit())
			// Replaces the default handler, which logs request headers and body.
			handler.Recover(middleware.Recover)
		}).
		WithRouting(func() {
			routes.Api()
			routes.Grpc()
		}).
		WithProviders(Providers).
		// Stops before the HTTP server: readiness turns 503, then the drain delay (REL-12).
		WithRunners(func() []contractsfoundation.Runner {
			return []contractsfoundation.Runner{drainRunner()}
		}).
		WithConfig(config.Boot).
		Create()

	initStructuredLogging()
	return app
}

// drainRunner reads the drain delay when the runners are configured, after the config is loaded.
func drainRunner() *lifecycle.DrainRunner {
	return &lifecycle.DrainRunner{
		Drain: lifecycle.Process(),
		Delay: time.Duration(facades.Config().GetInt("http.shutdown_drain_ms", 0)) * time.Millisecond,
		Log:   func(event, detail string) { logging.Default().Lifetime(event, detail) },
	}
}

func logDir(files bool) string {
	if !files {
		return ""
	}
	return facades.App().StoragePath("logs")
}

// initStructuredLogging installs the process-wide structured logger. If the log files cannot
// be opened the process keeps running with stdout-only logging rather than refusing to start.
func initStructuredLogging() {
	cfg := facades.Config()
	logCfg := logging.Config{
		AppName:       cfg.GetString("app.name", "RiskForge"),
		Env:           cfg.GetString("app.env"),
		Dir:           logDir(cfg.GetBool("logging.structured.files", true)),
		MaxFileBytes:  int64(cfg.GetInt("logging.structured.max_file_mb", 20)) * 1024 * 1024,
		MaxBackups:    cfg.GetInt("logging.structured.max_files", 3),
		Stdout:        cfg.GetBool("logging.structured.print", false),
		LogHTTPBodies: cfg.GetBool("logging.structured.http_bodies", false),
		MaxBodyBytes:  cfg.GetInt("logging.structured.max_body_bytes", 8192),
		SlowQuery:     time.Duration(cfg.GetInt("logging.structured.slow_query_ms", 200)) * time.Millisecond,
	}
	logger, err := logging.New(logCfg)
	if err != nil {
		fmt.Fprintf(os.Stderr, "structured logging: %v; falling back to stdout only\n", err)
		logCfg.Dir, logCfg.Stdout = "", true
		logger, _ = logging.New(logCfg)
	}
	logging.SetDefault(logger)
}
