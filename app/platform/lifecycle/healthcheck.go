package lifecycle

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

// HealthcheckCommand is the first argument that makes the binary probe a running instance
// instead of starting one: `/www/main healthcheck`, used by the HEALTHCHECK of the release image
// (REL-12), which has no curl.
const HealthcheckCommand = "healthcheck"

// ProbeTarget returns the URL of /health/live of the instance configured by APP_HOST and
// APP_PORT. A wildcard or empty host is probed on the loopback address, because the probe runs in
// the same network namespace as the server.
func ProbeTarget(host, port string) string {
	host = strings.TrimSpace(host)
	switch host {
	case "", "0.0.0.0", "::", "[::]":
		host = "127.0.0.1"
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	port = strings.TrimSpace(port)
	if port == "" {
		port = "3000"
	}
	return "http://" + net.JoinHostPort(host, port) + "/health/live"
}

// Probe asks url once and returns nil only for 200. It checks liveness, not readiness: a
// container whose database is down, or that is draining, is still a running process, and the
// platform must not kill it for that.
func Probe(url string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{
		// A health endpoint never redirects; following one would probe something else.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %d", url, resp.StatusCode)
	}
	return nil
}
