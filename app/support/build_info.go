package support

import (
	"regexp"
	"strings"
)

// Version and Commit identify the build (ARC-11). The release build sets them with
// -ldflags "-X github.com/lathief/RiskForge/app/support.Version=... -X ...Commit=..."
// (Dockerfile build arguments VERSION and COMMIT); a `go build` or `go run` without them leaves
// the defaults.
var (
	Version = "dev"
	Commit  = "unknown"
)

// buildValue is what a version or commit may contain: it ends up in a log line, so anything
// else is shown as "invalid" rather than trusted.
var buildValue = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]{0,63}$`)

// BuildInfo returns "version=<v> commit=<c>" for the lifetime log.
func BuildInfo() string {
	return "version=" + clean(Version) + " commit=" + clean(Commit)
}

func clean(v string) string {
	v = strings.TrimSpace(v)
	if !buildValue.MatchString(v) {
		return "invalid"
	}
	return v
}
