package middleware

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestClientAddress(t *testing.T) {
	cases := map[string]string{
		"203.0.113.7":                      "203.0.113.7",
		"::ffff:203.0.113.7":               "203.0.113.7",
		"2001:db8:1:2:aaaa:bbbb:cccc:dddd": "2001:db8:1:2::/64",
		"2001:db8:1:2:1111:2222:3333:4444": "2001:db8:1:2::/64",
		"2001:db8:1:3::1":                  "2001:db8:1:3::/64",
		"fe80::1%eth0":                     "fe80::/64",
		"not an address":                   "not an address",
		"":                                 "",
	}
	for in, want := range cases {
		assert.Equal(t, want, clientAddress(in), "%q", in)
	}
	assert.Equal(t, clientAddress("2001:db8:1:2:aaaa::1"), clientAddress("2001:db8:1:2:bbbb::2"),
		"two addresses of one /64 are one client")
	assert.NotEqual(t, clientAddress("2001:db8:1:2::1"), clientAddress("2001:db8:1:3::1"))
}

func TestResolveClientIPAntiXFFSpoofing(t *testing.T) {
	trusted := []netip.Prefix{
		netip.MustParsePrefix("10.0.0.0/8"),
		netip.MustParsePrefix("172.16.0.0/12"),
	}

	// Client spoofs leftmost entry; trusted edge proxy appends real client IP on the right.
	assert.Equal(t, "198.51.100.42",
		resolveClientIP("10.0.0.5", "X-Forwarded-For", "1.2.3.4, 198.51.100.42, 172.16.1.9", trusted))
	// Single-hop trusted proxy with spoofed prefix still picks the rightmost untrusted IP.
	assert.Equal(t, "203.0.113.9",
		resolveClientIP("10.0.0.5", "X-Forwarded-For", "198.51.100.1, 203.0.113.9", trusted))
	// Untrusted direct peer cannot spoof X-Forwarded-For at all.
	assert.Equal(t, "198.51.100.77",
		resolveClientIP("198.51.100.77", "X-Forwarded-For", "1.2.3.4", trusted))
	// Malformed XFF entry falls back safely to TCP peer.
	assert.Equal(t, "10.0.0.5",
		resolveClientIP("10.0.0.5", "X-Forwarded-For", "198.51.100.42, not-an-ip", trusted))
	// Single-value header X-Real-IP accepts a clean IP and rejects comma-separated chains.
	assert.Equal(t, "203.0.113.7",
		resolveClientIP("10.0.0.5", "X-Real-IP", "203.0.113.7", trusted))
	assert.Equal(t, "10.0.0.5",
		resolveClientIP("10.0.0.5", "X-Real-IP", "1.2.3.4, 203.0.113.7", trusted))
}
