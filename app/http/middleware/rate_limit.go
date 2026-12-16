package middleware

import (
	"math"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/goravel/framework/contracts/http"

	"github.com/lathief/RiskForge/app/http/auth"
	"github.com/lathief/RiskForge/app/http/responses"
	"github.com/lathief/RiskForge/app/platform/metrics"
	"github.com/lathief/RiskForge/app/platform/ratelimit"
)

type trustedProxyConfig struct {
	header  string
	trusted []netip.Prefix
}

var proxyCfg atomic.Pointer[trustedProxyConfig]

// SetTrustedProxies configures reverse-proxy header resolution from HTTP_PROXY_HEADER and
// HTTP_TRUSTED_PROXIES. Calling it with an empty header or empty proxy list disables header trust.
func SetTrustedProxies(headerName, trustedCSV string) {
	headerName = strings.TrimSpace(headerName)
	var prefixes []netip.Prefix
	for _, raw := range strings.Split(trustedCSV, ",") {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if p, err := netip.ParsePrefix(raw); err == nil {
			prefixes = append(prefixes, netip.PrefixFrom(p.Addr().Unmap(), p.Bits()).Masked())
			continue
		}
		if a, err := netip.ParseAddr(raw); err == nil {
			a = a.WithZone("").Unmap()
			prefixes = append(prefixes, netip.PrefixFrom(a, a.BitLen()))
		}
	}
	proxyCfg.Store(&trustedProxyConfig{header: headerName, trusted: prefixes})
}

func isTrustedProxy(addr netip.Addr, trusted []netip.Prefix) bool {
	addr = addr.WithZone("").Unmap()
	for _, p := range trusted {
		if p.Contains(addr) {
			return true
		}
	}
	return false
}

// resolveClientIP extracts the authentic client IP when behind trusted proxies. For
// X-Forwarded-For it walks right-to-left, stripping trusted proxy hops and returning the
// rightmost untrusted address (preventing client-prepended XFF spoofing). For single-value
// headers such as X-Real-IP it rejects comma-separated lists. If the TCP peer is not in
// trusted, or the header is empty/malformed, it falls back to peerIP.
func resolveClientIP(peerIP, headerName, headerValue string, trusted []netip.Prefix) string {
	if headerName == "" || len(trusted) == 0 {
		return peerIP
	}
	peerAddr, err := netip.ParseAddr(strings.TrimSpace(peerIP))
	if err != nil || !isTrustedProxy(peerAddr, trusted) {
		return peerIP
	}
	headerValue = strings.TrimSpace(headerValue)
	if headerValue == "" {
		return peerIP
	}
	if strings.EqualFold(headerName, "X-Forwarded-For") {
		parts := strings.Split(headerValue, ",")
		var lastValid netip.Addr
		for i := len(parts) - 1; i >= 0; i-- {
			a, err := netip.ParseAddr(strings.TrimSpace(parts[i]))
			if err != nil {
				return peerIP
			}
			a = a.WithZone("").Unmap()
			lastValid = a
			if !isTrustedProxy(a, trusted) {
				return a.String()
			}
		}
		if lastValid.IsValid() {
			return lastValid.String()
		}
		return peerIP
	}
	if strings.Contains(headerValue, ",") {
		return peerIP
	}
	a, err := netip.ParseAddr(headerValue)
	if err != nil {
		return peerIP
	}
	return a.WithZone("").Unmap().String()
}

// ResolveClientIP resolves the client IP for ctx using the configured trusted proxies.
func ResolveClientIP(ctx http.Context) string {
	peer := ctx.Request().Ip()
	cfg := proxyCfg.Load()
	if cfg == nil || cfg.header == "" || len(cfg.trusted) == 0 {
		return peer
	}
	return resolveClientIP(peer, cfg.header, ctx.Request().Header(cfg.header, ""), cfg.trusted)
}

// KeyFunc names the client a request counts against.
type KeyFunc func(ctx http.Context) string

// ByIP counts requests per client address. It is the only choice before authentication, as for
// login. Behind a reverse proxy every client shares the proxy's address unless HTTP_PROXY_HEADER
// and HTTP_TRUSTED_PROXIES are configured (docs/adr/0024-observability-and-rate-limits.md).
func ByIP(ctx http.Context) string { return "ip:" + clientAddress(ResolveClientIP(ctx)) }

// clientAddress is the part of an address that identifies one client for limiting. An IPv4 address
// is its own client. A whole IPv6 /64 is one client, because one subscriber or one host usually
// holds the whole prefix and could otherwise take a new address for every attempt. A value that
// is not an address is kept as it is.
func clientAddress(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil {
		return ip
	}
	a = a.WithZone("").Unmap()
	if a.Is6() {
		if p, err := a.Prefix(64); err == nil {
			return p.String()
		}
	}
	return a.String()
}

// ByUser counts requests per authenticated user, and per address when there is none. Put it
// after Authenticate.
func ByUser(ctx http.Context) string {
	if p, ok := auth.PrincipalFrom(ctx); ok {
		return "user:" + p.UserID
	}
	return ByIP(ctx)
}

// RateLimit refuses a request with 429 and Retry-After when its client has used up the
// budget of the limiter (RF-023, SEC-02). It does nothing when limiting is switched off
// (RATE_LIMIT_ENABLED=false). A refused request still reaches activity.log and the metrics.
type RateLimit struct {
	limiter        *ratelimit.Limiter
	key            KeyFunc
	skipAPIClients bool
}

func NewRateLimit(l *ratelimit.Limiter, key KeyFunc) *RateLimit {
	return &RateLimit{limiter: l, key: key}
}

// SkipAPIClients delegates rate limiting for scoped API clients to the controller's
// per-(client, product) limiter so custom limits are neither capped nor double-charged.
func (m *RateLimit) SkipAPIClients() *RateLimit {
	m.skipAPIClients = true
	return m
}

func (m *RateLimit) Signature() string { return "rate_limit:" + m.limiter.Name() }

func (m *RateLimit) Handle(ctx http.Context) {
	if !ratelimit.Enabled() {
		ctx.Request().Next()
		return
	}
	if m.skipAPIClients {
		if p, ok := auth.PrincipalFrom(ctx); ok && p.IsAPIClient() {
			ctx.Request().Next()
			return
		}
	}
	ok, wait, untracked := m.limiter.Take(m.key(ctx))
	if untracked {
		metrics.RateLimiterFull.Inc(m.limiter.Name())
	}
	if !ok {
		metrics.RateLimited.Inc(m.limiter.Name())
		seconds := int(math.Ceil(wait.Round(time.Millisecond).Seconds()))
		if seconds < 1 {
			seconds = 1
		}
		_ = responses.TooManyRequests(ctx, strconv.Itoa(seconds)).Abort()
		return
	}
	ctx.Request().Next()
}
