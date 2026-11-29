package lifecycle

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestProbeTargetUsesTheLoopbackForAWildcardHost(t *testing.T) {
	for _, host := range []string{"", "0.0.0.0", "::", "[::]", " 0.0.0.0 "} {
		assert.Equal(t, "http://127.0.0.1:3000/health/live", ProbeTarget(host, "3000"), "%q", host)
	}
	assert.Equal(t, "http://10.1.2.3:8080/health/live", ProbeTarget("10.1.2.3", "8080"))
	assert.Equal(t, "http://[::1]:3000/health/live", ProbeTarget("::1", "3000"))
	assert.Equal(t, "http://[::1]:3000/health/live", ProbeTarget("[::1]", "3000"))
	assert.Equal(t, "http://127.0.0.1:3000/health/live", ProbeTarget("127.0.0.1", ""), "the application default port")
}

func TestProbeAcceptsOnly200(t *testing.T) {
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/health/live", r.URL.Path)
		w.WriteHeader(status)
	}))
	defer srv.Close()

	assert.NoError(t, Probe(srv.URL+"/health/live", time.Second))
	for _, s := range []int{http.StatusServiceUnavailable, http.StatusInternalServerError, http.StatusNotFound} {
		status = s
		err := Probe(srv.URL+"/health/live", time.Second)
		assert.ErrorContains(t, err, "answered", "%d", s)
	}
}

func TestProbeDoesNotFollowARedirect(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/elsewhere" {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
	}))
	defer srv.Close()
	assert.ErrorContains(t, Probe(srv.URL+"/health/live", time.Second), "302")
}

func TestProbeGivesUpAtTheTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-release
	}))
	defer srv.Close()
	defer close(release)

	start := time.Now()
	err := Probe(srv.URL+"/health/live", 100*time.Millisecond)
	assert.Error(t, err)
	assert.Less(t, time.Since(start), 2*time.Second)
}

func TestProbeFailsWhenNothingListens(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close()
	err := Probe(url+"/health/live", time.Second)
	assert.Error(t, err)
	assert.False(t, strings.Contains(err.Error(), "answered"), "a refused connection is not an HTTP status")
}
