package config

import (
	"fmt"
	"strconv"
	"strings"

	contractslog "github.com/goravel/framework/contracts/log"
	goravellogger "github.com/goravel/framework/log/logger"

	"github.com/lathief/RiskForge/app/facades"
)

// stdoutJSONLogger writes Goravel framework logs as JSON to stdout without opening any file,
// used when LOG_FILES=false (including the distroless release container).
type stdoutJSONLogger struct{}

func (stdoutJSONLogger) Handle(channel string) (contractslog.Handler, error) {
	cfg := facades.Config()
	level := goravellogger.GetLevelFromString(cfg.GetString(channel+".level", "info"))
	return goravellogger.NewConsoleHandler(cfg, facades.App().GetJson(), level, goravellogger.FormatterJson), nil
}

func init() {
	config := facades.Config()
	logFiles, err := strconv.ParseBool(strings.TrimSpace(fmt.Sprint(config.Env("LOG_FILES", true))))
	if err != nil {
		logFiles = true
	}
	stackChannels := []string{"daily"}
	if !logFiles {
		stackChannels = []string{"stdout"}
	}
	config.Add("logging", map[string]any{
		// Default Log Channel
		//
		// This option defines the default log channel that gets used when writing
		// messages to the logs. The name specified in this option should match
		// one of the channels defined in the "channels" configuration array.
		"default": config.Env("LOG_CHANNEL", "stack"),

		// RiskForge structured logs (app/platform/logging): activity.log, error.log,
		// lifetime.log, and query.log as JSON lines in storage/logs. Framework messages
		// keep using the channels below (goravel-*.log).
		"structured": map[string]any{
			// Mirror entries to stdout so `docker logs` shows them.
			"print": config.Env("LOG_PRINT", false),
			// Write the four files in storage/logs. The release image turns this off and logs to
			// stdout only; for development the files are rotated by size (below).
			"files": config.Env("LOG_FILES", true),
			// Rotation (REL-07): a file is renamed to <type>.1.log, .2.log, ... when it reaches
			// max_file_mb (0 turns rotation off), and at most max_files rotated files are kept per
			// type, so the four types take at most 4 x (max_files + 1) x max_file_mb on disk.
			"max_file_mb": config.Env("LOG_MAX_FILE_MB", 20),
			"max_files":   config.Env("LOG_MAX_FILES", 3),
			// Include redacted request/response bodies in activity.log. Off unless asked for, because
			// key-based redaction does not recognise personal data (SEC-25); compose.yaml turns it on
			// for development, and ValidateConfig refuses it outside local and testing.
			"http_bodies": config.Env("LOG_HTTP_BODIES", false),
			// Bodies larger than this (bytes) are logged by size only.
			"max_body_bytes": config.Env("LOG_MAX_BODY_BYTES", 8192),
			// Queries at or above this duration (ms) are flagged "slow" in query.log.
			"slow_query_ms": config.Env("LOG_SLOW_QUERY_MS", 200),
		},

		// Log Channels
		//
		// Here you may configure the log channels for your application.
		// Available Drivers: "single", "daily", "custom", "stack"
		// Available Level: "debug", "info", "warning", "error", "fatal", "panic"
		// Available Formatter: "text", "json"
		"channels": map[string]any{
			"stack": map[string]any{
				"driver":   "stack",
				"channels": stackChannels,
			},
			"stdout": map[string]any{
				"driver": "custom",
				"via":    stdoutJSONLogger{},
				"level":  config.Env("LOG_LEVEL", "debug"),
			},
			"single": map[string]any{
				"driver":    "single",
				"path":      "storage/logs/goravel.log",
				"level":     config.Env("LOG_LEVEL", "debug"),
				"print":     config.Env("LOG_PRINT", false),
				"formatter": "text",
			},
			"daily": map[string]any{
				"driver":    "daily",
				"path":      "storage/logs/goravel.log",
				"level":     config.Env("LOG_LEVEL", "debug"),
				"days":      7,
				"print":     config.Env("LOG_PRINT", false),
				"formatter": "text",
			},
			"otel": map[string]any{
				"driver":          "otel",
				"instrument_name": config.GetString("APP_NAME", "github.com/lathief/RiskForge/log"),
				"level":           config.Env("LOG_LEVEL", "debug"),
			},
		},
	})
}
