package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/lathief/RiskForge/app/facades"
	"github.com/lathief/RiskForge/app/platform/lifecycle"
	"github.com/lathief/RiskForge/app/platform/logging"

	// Imported for its init: it must refuse to start without APP_KEY before the framework
	// builds its configuration and exits with status 0 (see the package comment).
	_ "github.com/lathief/RiskForge/app/preflight"
	"github.com/lathief/RiskForge/app/support"
	"github.com/lathief/RiskForge/bootstrap"
)

func main() {
	// `main healthcheck` probes the running instance and exits; it must not boot a second one
	// (the HEALTHCHECK of the release image, REL-12). Read before Boot, which opens the log files.
	if len(os.Args) >= 2 && os.Args[1] == lifecycle.HealthcheckCommand {
		if err := lifecycle.Probe(lifecycle.ProbeTarget(os.Getenv("APP_HOST"), os.Getenv("APP_PORT")), 2*time.Second); err != nil {
			fmt.Fprintln(os.Stderr, "healthcheck:", err)
			os.Exit(1)
		}
		return
	}

	app := bootstrap.Boot()

	// Artisan commands (migrate, seed, key:generate) are short-lived tools: no lifetime
	// events and no startup validation, so key:generate works before configuration is complete.
	if len(os.Args) >= 2 && os.Args[1] == "artisan" {
		app.Start()
		return
	}

	logger := logging.Default()
	if err := support.ValidateConfig(func(key string) string { return facades.Config().GetString(key) }); err != nil {
		logger.Lifetime("startup_failed", err.Error())
		panic(err)
	}

	logger.Lifetime("starting", fmt.Sprintf("http=%s:%s %s",
		facades.Config().GetString("http.host"), facades.Config().GetString("http.port"), support.BuildInfo()))

	// Goravel shuts down on SIGINT/SIGTERM; record which signal started the shutdown.
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		if sig, ok := <-signals; ok {
			logger.Lifetime("signal_received", sig.String())
		}
	}()

	defer func() {
		if r := recover(); r != nil {
			logger.Lifetime("crashed", fmt.Sprint(r))
			_ = logger.Close()
			panic(r)
		}
	}()

	app.Start() // blocks until every runner (the HTTP server) has shut down

	logger.Lifetime("stopped", "graceful shutdown complete")
	_ = logger.Close()
}
