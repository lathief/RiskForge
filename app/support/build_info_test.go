package support

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBuildInfoDefaults(t *testing.T) {
	assert.Equal(t, "version=dev commit=unknown", BuildInfo(), "a build without -ldflags says so")
}

func TestBuildInfoShowsTheStampedValues(t *testing.T) {
	v, c := Version, Commit
	defer func() { Version, Commit = v, c }()

	Version, Commit = "0.21.0", "2851c16a9f"
	assert.Equal(t, "version=0.21.0 commit=2851c16a9f", BuildInfo())
	Version = "v1.2.3-rc.1+build.5"
	assert.Equal(t, "version=v1.2.3-rc.1+build.5 commit=2851c16a9f", BuildInfo())
}

func TestBuildInfoRefusesValuesThatCouldBreakTheLogLine(t *testing.T) {
	v, c := Version, Commit
	defer func() { Version, Commit = v, c }()

	for _, bad := range []string{"", "  ", "1.0 commit=forged", "a\nb", `"quoted"`, "-leading-dash", string(make([]byte, 65))} {
		Version, Commit = bad, "abc123"
		assert.Equal(t, "version=invalid commit=abc123", BuildInfo(), "%q", bad)
	}
}
