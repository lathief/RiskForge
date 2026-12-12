package domain

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
)

const (
	// APIKeyPrefix is the stable prefix of every RiskForge API key so scanners and lookups
	// recognize it immediately.
	APIKeyPrefix = "rfk_"
	// APIKeyLookupPrefixLen is the fixed prefix length stored unhashed for O(1) index lookup
	// ("rfk_" + 8 hex chars = 12 chars).
	APIKeyLookupPrefixLen = 12
	MaxAPIClientNameLen   = 100
	DefaultRotationGrace  = 24 * time.Hour
	MaxRotationGrace      = 7 * 24 * time.Hour
)

var apiClientProductCodePattern = regexp.MustCompile(`^[A-Z][A-Z0-9_]{2,31}$`)

// APIClient is a scoped machine identity for calling the Decision API (SEC-03).
// Key hashes never leave the identity module.
type APIClient struct {
	ID                    string
	UserID                string
	Name                  string
	Active                bool
	PrimaryKeyPrefix      string
	PrimaryKeyHash        string
	SecondaryKeyPrefix    string
	SecondaryKeyHash      string
	SecondaryKeyExpiresAt *time.Time
	RateLimitPerMin       *int
	RateLimitBurst        *int
	AllowedProducts       []string
	CreatedBy             string
	CreatedAt             time.Time
	UpdatedAt             time.Time
	RevokedAt             *time.Time
}

// Principal builds the least-privilege API_CONSUMER principal for this client.
func (c APIClient) Principal() Principal {
	products := make([]string, len(c.AllowedProducts))
	copy(products, c.AllowedProducts)
	var perMin, burst int
	if c.RateLimitPerMin != nil {
		perMin = *c.RateLimitPerMin
	}
	if c.RateLimitBurst != nil {
		burst = *c.RateLimitBurst
	}
	return Principal{
		UserID:          c.UserID,
		Username:        c.Name,
		Roles:           []Role{RoleAPIConsumer},
		APIClientID:     c.ID,
		AllowedProducts: products,
		RateLimitPerMin: perMin,
		RateLimitBurst:  burst,
	}
}

// ValidateAPIClientName validates the human-readable client name.
func ValidateAPIClientName(name string) []FieldError {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return []FieldError{{Field: "name", Issue: "required"}}
	case strings.ContainsRune(name, '\x00'):
		return []FieldError{{Field: "name", Issue: "invalid_format"}}
	case len(name) > MaxAPIClientNameLen:
		return []FieldError{{Field: "name", Issue: "too_long"}}
	}
	return nil
}

// ParseAndValidateProductCodes validates, deduplicates, and sorts a non-empty product whitelist.
func ParseAndValidateProductCodes(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, &ValidationError{Fields: []FieldError{{Field: "product_codes", Issue: "required"}}}
	}
	seen := make(map[string]bool, len(raw))
	var fields []FieldError
	out := make([]string, 0, len(raw))
	for i, code := range raw {
		if !apiClientProductCodePattern.MatchString(code) {
			fields = append(fields, FieldError{Field: fmt.Sprintf("product_codes[%d]", i), Issue: "invalid_format"})
			continue
		}
		if seen[code] {
			fields = append(fields, FieldError{Field: fmt.Sprintf("product_codes[%d]", i), Issue: "duplicate"})
			continue
		}
		seen[code] = true
		out = append(out, code)
	}
	if len(fields) > 0 {
		return nil, &ValidationError{Fields: fields}
	}
	sort.Strings(out)
	return out, nil
}
