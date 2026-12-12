// Package auth is the transport-side JWT issuer and verifier.
// It lives in the HTTP layer; use cases never see tokens or framework types.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/goravel/framework/contracts/http"

	"github.com/lathief/RiskForge/app/facades"
)

const jwtSubject = "user"

// ErrInvalidToken is returned for any token that is missing, malformed, tampered with, or expired.
var ErrInvalidToken = errors.New("invalid token")

// VerifiedToken holds the verified claims of a bearer JWT.
type VerifiedToken struct {
	UserID       string
	TokenID      string
	TokenVersion int64
	IssuedAt     time.Time
	ExpiresAt    time.Time
}

type tokenClaims struct {
	Key     string `json:"key"`
	Version int64  `json:"ver,omitempty"`
	jwt.RegisteredClaims
}

// Issue signs an HS256 access token for the user and returns it with its lifetime.
// Each token carries a unique jti and the user's token_version so single-session
// and all-session revocations take effect immediately without clock-skew races.
func Issue(_ http.Context, userID string, tokenVersion int64) (token string, ttl time.Duration, err error) {
	secret := facades.Config().GetString("jwt.secret")
	if secret == "" {
		return "", 0, errors.New("jwt secret is not configured")
	}
	minutes := facades.Config().GetInt("jwt.ttl", 60)
	if minutes == 0 {
		minutes = 60
	}
	ttl = time.Duration(minutes) * time.Minute
	now := time.Now().UTC()
	jti, err := newTokenID()
	if err != nil {
		return "", 0, err
	}
	if tokenVersion < 1 {
		tokenVersion = 1
	}
	claims := tokenClaims{
		Key:     userID,
		Version: tokenVersion,
		RegisteredClaims: jwt.RegisteredClaims{
			ID:        jti,
			Subject:   jwtSubject,
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(now.Add(ttl)),
		},
	}
	signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		return "", 0, err
	}
	return signed, ttl, nil
}

// RefreshTTL returns the configured refresh token lifetime from jwt.refresh_ttl (minutes).
func RefreshTTL() time.Duration {
	minutes := facades.Config().GetInt("jwt.refresh_ttl", 20160)
	if minutes <= 0 {
		minutes = 20160
	}
	return time.Duration(minutes) * time.Minute
}

// Verify validates the HS256 signature, subject, and expiry of a bearer token.
func Verify(_ http.Context, raw string) (VerifiedToken, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return VerifiedToken{}, ErrInvalidToken
	}
	secret := facades.Config().GetString("jwt.secret")
	if secret == "" {
		return VerifiedToken{}, ErrInvalidToken
	}
	var claims tokenClaims
	parsed, err := jwt.ParseWithClaims(
		raw,
		&claims,
		func(_ *jwt.Token) (any, error) { return []byte(secret), nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithStrictDecoding(),
	)
	if err != nil || parsed == nil || !parsed.Valid || claims.Key == "" || claims.Subject != jwtSubject {
		return VerifiedToken{}, ErrInvalidToken
	}
	tokenID := claims.ID
	if tokenID == "" {
		sum := sha256.Sum256([]byte(raw))
		tokenID = hex.EncodeToString(sum[:])
	}
	var issuedAt, expiresAt time.Time
	if claims.IssuedAt != nil {
		issuedAt = claims.IssuedAt.UTC()
	}
	if claims.ExpiresAt != nil {
		expiresAt = claims.ExpiresAt.UTC()
	}
	return VerifiedToken{
		UserID:       claims.Key,
		TokenID:      tokenID,
		TokenVersion: claims.Version,
		IssuedAt:     issuedAt,
		ExpiresAt:    expiresAt,
	}, nil
}

// BearerToken extracts the token from an "Authorization: Bearer <token>" header value.
func BearerToken(header string) (string, bool) {
	const prefix = "Bearer "
	if len(header) <= len(prefix) || !strings.EqualFold(header[:len(prefix)], prefix) {
		return "", false
	}
	token := strings.TrimSpace(header[len(prefix):])
	return token, token != ""
}

func newTokenID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
