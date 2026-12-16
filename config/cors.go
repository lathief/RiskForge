package config

import (
	"fmt"
	"strings"

	"github.com/lathief/RiskForge/app/facades"
)

func csvList(raw string) []string {
	var out []string
	for _, item := range strings.Split(raw, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	if out == nil {
		return []string{}
	}
	return out
}

func init() {
	config := facades.Config()
	originsRaw := strings.TrimSpace(fmt.Sprint(config.Env("CORS_ALLOWED_ORIGINS", "")))
	origins := csvList(originsRaw)
	methods := csvList(fmt.Sprint(config.Env("CORS_ALLOWED_METHODS", "GET,POST,PUT,PATCH,DELETE,OPTIONS")))
	headers := csvList(fmt.Sprint(config.Env("CORS_ALLOWED_HEADERS", "Authorization,Content-Type,Idempotency-Key,X-Request-ID,X-API-Key,traceparent")))
	paths := []string{}
	if len(origins) > 0 {
		paths = []string{"api/*"}
	}
	config.Add("cors", map[string]any{
		// Cross-Origin Resource Sharing (CORS) Configuration.
		// Closed by default (no wildcard *). Set CORS_ALLOWED_ORIGINS to an explicit comma-separated
		// allowlist of origins (e.g. https://console.example.com) when browser access is required.
		"allowed_origins_env":  originsRaw,
		"paths":                paths,
		"allowed_methods":      methods,
		"allowed_origins":      origins,
		"allowed_headers":      headers,
		"exposed_headers":      []string{"X-Request-ID", "Idempotent-Replayed", "Retry-After"},
		"max_age":              0,
		"supports_credentials": false,
	})
}
