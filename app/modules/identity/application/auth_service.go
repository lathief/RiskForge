// Package application contains the identity use cases. It depends only on ports defined here.
package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/lathief/RiskForge/app/modules/identity/domain"
	"github.com/lathief/RiskForge/app/platform/tx"
)

var (
	// ErrUserNotFound is returned by UserRepository when no user matches.
	ErrUserNotFound = errors.New("user not found")
	// ErrInvalidCredentials is returned for every failed login, whatever the cause,
	// so callers cannot tell an unknown user from a wrong password, a disabled account, or a lockout.
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrUnauthenticated is returned when a token refers to a missing, disabled, or revoked session.
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrBusy is returned by PasswordHasher when no hashing slot became free in time.
	// It is a capacity signal, not a credential failure.
	ErrBusy = errors.New("password hashing capacity exhausted")
	// ErrUsernameTaken is returned when creating a user whose username already exists.
	ErrUsernameTaken = errors.New("username already exists")
	// ErrSelfModification is returned when an admin tries to deactivate or demote themselves.
	ErrSelfModification = errors.New("cannot deactivate or remove ADMIN role from your own account")
	// ErrLastAdmin is returned when a change would leave zero active ADMIN accounts.
	ErrLastAdmin = errors.New("cannot deactivate or demote the last active ADMIN account")
	// ErrServiceUserManagedByAPIClient is returned when a caller tries to mutate a service
	// account provisioned for an API client through the human user management endpoints.
	ErrServiceUserManagedByAPIClient = errors.New("service user is managed by an API client and cannot be modified directly")
)

// AuditEvent is one identity domain event written to audit.events.
type AuditEvent struct {
	Action        string
	AggregateType string
	AggregateID   string
	ActorID       string
	Data          map[string]any
}

// AuditTrail records identity events into the append-only audit log.
type AuditTrail interface {
	Record(ctx context.Context, e AuditEvent) error
}

// LockoutConfig controls per-account exponential backoff lockout on repeated login failures.
type LockoutConfig struct {
	// Threshold is the number of consecutive failures before locking (<=0 disables lockout).
	Threshold int
	// BaseDuration is the initial lock duration at Threshold failures.
	BaseDuration time.Duration
	// MaxDuration caps the exponential backoff duration.
	MaxDuration time.Duration
}

// DefaultLockoutConfig returns 5 attempts -> 30s, doubling up to 15m.
func DefaultLockoutConfig() LockoutConfig {
	return LockoutConfig{
		Threshold:    5,
		BaseDuration: 30 * time.Second,
		MaxDuration:  15 * time.Minute,
	}
}

// RefreshTokenRecord represents a stored refresh token row.
type RefreshTokenRecord struct {
	ID        string
	UserID    string
	ExpiresAt time.Time
	RevokedAt *time.Time
}

// UserRepository loads users together with their roles and approval scopes.
type UserRepository interface {
	// FindByUsername matches case-insensitively and returns ErrUserNotFound when absent.
	FindByUsername(ctx context.Context, username string) (domain.User, error)
	// FindByID returns ErrUserNotFound when absent or when id is not a valid identifier.
	FindByID(ctx context.Context, id string) (domain.User, error)
}

// SessionRepository manages lockout state, revoked access tokens, and refresh tokens.
type SessionRepository interface {
	// FindForToken loads the user and checks whether tokenID is revoked in a single statement.
	FindForToken(ctx context.Context, userID, tokenID string) (user domain.User, tokenRevoked bool, err error)
	// RecordLoginFailure atomically increments failed_login_attempts and sets locked_until
	// with exponential backoff when threshold is reached, returning the post-update state.
	RecordLoginFailure(ctx context.Context, userID string, threshold int, now time.Time, baseDur, maxDur time.Duration) (attempts int, lockedUntil *time.Time, err error)
	ResetLoginFailures(ctx context.Context, userID string) error
	RevokeAccessToken(ctx context.Context, tokenID, userID string, expiresAt time.Time) error
	InsertRefreshToken(ctx context.Context, userID, tokenHash string, expiresAt time.Time) error
	FindRefreshTokenByHashForUpdate(ctx context.Context, tokenHash string) (RefreshTokenRecord, error)
	RevokeRefreshTokenByID(ctx context.Context, id string) error
	RevokeRefreshTokenByHash(ctx context.Context, userID, tokenHash string) error
	RevokeAllSessions(ctx context.Context, userID string, validAfter time.Time) error
}

// PasswordHasher abstracts the password hashing algorithm.
type PasswordHasher interface {
	Make(plain string) (string, error)
	// Check compares plain with hash. It returns ErrBusy when the hasher is saturated
	// and ctx.Err() when ctx ends while waiting.
	Check(ctx context.Context, plain, hash string) (bool, error)
}

type AuthService struct {
	users    UserRepository
	hasher   PasswordHasher
	sessions SessionRepository
	tx       tx.Manager
	audit    AuditTrail
	logErr   func(ctx context.Context, msg string, err error)
	lockout  LockoutConfig
	now      func() time.Time

	dummyOnce sync.Once
	dummyHash string
}

func NewAuthService(users UserRepository, hasher PasswordHasher) *AuthService {
	return &AuthService{
		users:   users,
		hasher:  hasher,
		lockout: DefaultLockoutConfig(),
		now:     time.Now,
	}
}

// WithSessions attaches persistent session revocation, refresh tokens, and lockout tracking.
func (s *AuthService) WithSessions(sessions SessionRepository, txm tx.Manager) *AuthService {
	s.sessions = sessions
	s.tx = txm
	return s
}

// WithAudit attaches an append-only audit trail for auth events.
func (s *AuthService) WithAudit(audit AuditTrail) *AuthService {
	s.audit = audit
	return s
}

// WithErrorLogger attaches a structured error sink for best-effort persistence warnings.
func (s *AuthService) WithErrorLogger(fn func(ctx context.Context, msg string, err error)) *AuthService {
	s.logErr = fn
	return s
}

// WithLockout configures per-account login lockout parameters.
func (s *AuthService) WithLockout(cfg LockoutConfig) *AuthService {
	s.lockout = cfg
	return s
}

// WithClock overrides the time source (used in unit tests).
func (s *AuthService) WithClock(fn func() time.Time) *AuthService {
	if fn != nil {
		s.now = fn
	}
	return s
}

// Authenticate verifies credentials and returns the caller identity.
// Any credential or lockout problem yields ErrInvalidCredentials so callers cannot
// distinguish unknown users, wrong passwords, disabled accounts, or locked accounts.
func (s *AuthService) Authenticate(ctx context.Context, username, password string) (domain.Principal, error) {
	username = strings.TrimSpace(username)
	now := s.now().UTC()

	// A malformed username cannot exist; skip the database but keep the hash comparison
	// so the response time matches a real failed login.
	if !domain.IsValidUsername(username) {
		err := s.rejectAfterDummyCheck(ctx, password)
		if errors.Is(err, ErrInvalidCredentials) {
			s.recordBestEffort(ctx, AuditEvent{
				Action: "AUTH_LOGIN_FAILED", AggregateType: "USER", AggregateID: "unknown",
				Data: map[string]any{"reason": "invalid_credentials"},
			})
		}
		return domain.Principal{}, err
	}

	user, err := s.users.FindByUsername(ctx, username)
	if errors.Is(err, ErrUserNotFound) {
		err = s.rejectAfterDummyCheck(ctx, password)
		if errors.Is(err, ErrInvalidCredentials) {
			s.recordBestEffort(ctx, AuditEvent{
				Action: "AUTH_LOGIN_FAILED", AggregateType: "USER", AggregateID: "unknown",
				Data: map[string]any{"reason": "invalid_credentials"},
			})
		}
		return domain.Principal{}, err
	}
	if err != nil {
		return domain.Principal{}, fmt.Errorf("find user: %w", err)
	}

	// Reject locked accounts before checking the real hash, spending one dummy check to
	// preserve constant timing and prevent account-state enumeration.
	if user.LockedUntil != nil && now.Before(*user.LockedUntil) {
		err = s.rejectAfterDummyCheck(ctx, password)
		if errors.Is(err, ErrInvalidCredentials) {
			s.recordBestEffort(ctx, AuditEvent{
				Action: "AUTH_LOGIN_FAILED", AggregateType: "USER", AggregateID: user.ID,
				Data: map[string]any{"reason": "account_locked"},
			})
		}
		return domain.Principal{}, err
	}

	passwordOK, err := s.hasher.Check(ctx, password, user.PasswordHash)
	if err != nil {
		return domain.Principal{}, err
	}
	if !passwordOK {
		s.handleFailedAttempt(ctx, user, now)
		return domain.Principal{}, ErrInvalidCredentials
	}
	if !user.Active {
		s.recordBestEffort(ctx, AuditEvent{
			Action: "AUTH_LOGIN_FAILED", AggregateType: "USER", AggregateID: user.ID,
			Data: map[string]any{"reason": "account_inactive"},
		})
		return domain.Principal{}, ErrInvalidCredentials
	}

	if s.sessions != nil && (user.FailedLoginAttempts > 0 || user.LockedUntil != nil) {
		if err := s.sessions.ResetLoginFailures(ctx, user.ID); err != nil {
			return domain.Principal{}, fmt.Errorf("reset login failures: %w", err)
		}
	}
	s.recordBestEffort(ctx, AuditEvent{
		Action: "AUTH_LOGIN_SUCCEEDED", AggregateType: "USER", AggregateID: user.ID, ActorID: user.ID,
		Data: map[string]any{"username": user.Username},
	})
	return user.Principal(), nil
}

func (s *AuthService) handleFailedAttempt(ctx context.Context, user domain.User, now time.Time) {
	nextAttempts := user.FailedLoginAttempts + 1
	var lockedUntil *time.Time
	if s.sessions != nil {
		base := s.lockout.BaseDuration
		if base <= 0 {
			base = 30 * time.Second
		}
		maxDur := s.lockout.MaxDuration
		if maxDur < base {
			maxDur = base
		}
		attempts, locked, err := s.sessions.RecordLoginFailure(ctx, user.ID, s.lockout.Threshold, now, base, maxDur)
		if err != nil {
			if s.logErr != nil {
				s.logErr(ctx, "auth: record login failure failed", err)
			}
		} else {
			nextAttempts = attempts
			lockedUntil = locked
		}
	} else if s.lockout.Threshold > 0 && nextAttempts >= s.lockout.Threshold {
		dur := s.backoffDuration(nextAttempts - s.lockout.Threshold)
		t := now.Add(dur)
		lockedUntil = &t
	}
	s.recordBestEffort(ctx, AuditEvent{
		Action: "AUTH_LOGIN_FAILED", AggregateType: "USER", AggregateID: user.ID,
		Data: map[string]any{"reason": "invalid_credentials", "failed_attempts": nextAttempts},
	})
	if lockedUntil != nil && now.Before(*lockedUntil) {
		s.recordBestEffort(ctx, AuditEvent{
			Action: "AUTH_ACCOUNT_LOCKED", AggregateType: "USER", AggregateID: user.ID,
			Data: map[string]any{
				"failed_attempts": nextAttempts,
				"locked_until":    lockedUntil.UTC().Format(time.RFC3339),
			},
		})
	}
}

func (s *AuthService) backoffDuration(exponent int) time.Duration {
	base := s.lockout.BaseDuration
	if base <= 0 {
		base = 30 * time.Second
	}
	maxDur := s.lockout.MaxDuration
	if maxDur < base {
		maxDur = base
	}
	dur := base
	for i := 0; i < exponent && dur < maxDur; i++ {
		if dur > maxDur/2 {
			return maxDur
		}
		dur *= 2
	}
	if dur > maxDur {
		return maxDur
	}
	return dur
}

// PrincipalByID resolves the caller of an already verified token without revocation checks.
func (s *AuthService) PrincipalByID(ctx context.Context, userID string) (domain.Principal, error) {
	user, err := s.users.FindByID(ctx, userID)
	if errors.Is(err, ErrUserNotFound) {
		return domain.Principal{}, ErrUnauthenticated
	}
	if err != nil {
		return domain.Principal{}, fmt.Errorf("find user: %w", err)
	}
	if !user.Active {
		return domain.Principal{}, ErrUnauthenticated
	}
	return user.Principal(), nil
}

// PrincipalForToken resolves the caller in a single query, verifying active status,
// token_version, tokens_valid_after, and per-token revocation (identity.revoked_tokens).
func (s *AuthService) PrincipalForToken(ctx context.Context, userID, tokenID string, tokenVersion int64, issuedAt time.Time) (domain.Principal, error) {
	if s.sessions == nil {
		return s.PrincipalByID(ctx, userID)
	}
	user, revoked, err := s.sessions.FindForToken(ctx, userID, tokenID)
	if errors.Is(err, ErrUserNotFound) {
		return domain.Principal{}, ErrUnauthenticated
	}
	if err != nil {
		return domain.Principal{}, fmt.Errorf("find user for token: %w", err)
	}
	if !user.Active || revoked {
		return domain.Principal{}, ErrUnauthenticated
	}
	if tokenVersion > 0 && user.TokenVersion != tokenVersion {
		return domain.Principal{}, ErrUnauthenticated
	}
	if tokenVersion == 0 && user.TokenVersion > 1 {
		return domain.Principal{}, ErrUnauthenticated
	}
	if user.TokensValidAfter != nil {
		cutoff := user.TokensValidAfter.UTC().Truncate(time.Second)
		if issuedAt.IsZero() || issuedAt.UTC().Before(cutoff) {
			return domain.Principal{}, ErrUnauthenticated
		}
	}
	return user.Principal(), nil
}

// IssueRefreshToken generates a cryptographically random opaque refresh token and stores
// only its SHA-256 digest in identity.refresh_tokens.
func (s *AuthService) IssueRefreshToken(ctx context.Context, userID string, ttl time.Duration) (string, error) {
	if s.sessions == nil {
		return "", nil
	}
	raw, hash, err := generateOpaqueToken()
	if err != nil {
		return "", fmt.Errorf("generate refresh token: %w", err)
	}
	if ttl <= 0 {
		ttl = 14 * 24 * time.Hour
	}
	if err := s.sessions.InsertRefreshToken(ctx, userID, hash, s.now().UTC().Add(ttl)); err != nil {
		return "", fmt.Errorf("store refresh token: %w", err)
	}
	return raw, nil
}

// Refresh rotates a valid refresh token and returns the active principal and new refresh token.
// Presenting an already-revoked refresh token triggers reuse detection: all sessions for that
// user are revoked immediately.
func (s *AuthService) Refresh(ctx context.Context, rawRefreshToken string, ttl time.Duration) (domain.Principal, string, error) {
	rawRefreshToken = strings.TrimSpace(rawRefreshToken)
	if rawRefreshToken == "" || s.sessions == nil || s.tx == nil {
		return domain.Principal{}, "", ErrUnauthenticated
	}
	if ttl <= 0 {
		ttl = 14 * 24 * time.Hour
	}
	hash := hashToken(rawRefreshToken)
	now := s.now().UTC()

	var (
		principal domain.Principal
		newRaw    string
		reused    bool
		unauth    bool
	)
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		rec, err := s.sessions.FindRefreshTokenByHashForUpdate(ctx, hash)
		if errors.Is(err, ErrUnauthenticated) || errors.Is(err, ErrUserNotFound) {
			unauth = true
			return nil
		}
		if err != nil {
			return err
		}
		if rec.RevokedAt != nil {
			// Reuse of an already-rotated or revoked refresh token: revoke every session.
			if err := s.sessions.RevokeAllSessions(ctx, rec.UserID, now); err != nil {
				return err
			}
			if s.audit != nil {
				_ = s.audit.Record(ctx, AuditEvent{
					Action: "AUTH_REFRESH_REUSE_DETECTED", AggregateType: "USER", AggregateID: rec.UserID, ActorID: rec.UserID,
					Data: map[string]any{"revoked_all_sessions": true},
				})
			}
			reused = true
			return nil
		}
		if !now.Before(rec.ExpiresAt) {
			unauth = true
			return nil
		}
		user, err := s.users.FindByID(ctx, rec.UserID)
		if errors.Is(err, ErrUserNotFound) || !user.Active {
			unauth = true
			return nil
		}
		if err != nil {
			return err
		}
		if err := s.sessions.RevokeRefreshTokenByID(ctx, rec.ID); err != nil {
			return err
		}
		raw, nextHash, err := generateOpaqueToken()
		if err != nil {
			return err
		}
		if err := s.sessions.InsertRefreshToken(ctx, user.ID, nextHash, now.Add(ttl)); err != nil {
			return err
		}
		if s.audit != nil {
			if err := s.audit.Record(ctx, AuditEvent{
				Action: "AUTH_TOKEN_REFRESHED", AggregateType: "USER", AggregateID: user.ID, ActorID: user.ID,
				Data: map[string]any{"username": user.Username},
			}); err != nil {
				return err
			}
		}
		principal = user.Principal()
		newRaw = raw
		return nil
	})
	if err != nil {
		return domain.Principal{}, "", err
	}
	if reused || unauth {
		return domain.Principal{}, "", ErrUnauthenticated
	}
	return principal, newRaw, nil
}

// Logout revokes the current access token (and optional refresh token), or every active session
// for the user when allSessions is true.
func (s *AuthService) Logout(ctx context.Context, userID, tokenID string, tokenExpiresAt time.Time, rawRefreshToken string, allSessions bool) error {
	if s.sessions == nil || s.tx == nil {
		return nil
	}
	now := s.now().UTC()
	if tokenExpiresAt.IsZero() {
		tokenExpiresAt = now.Add(time.Hour)
	}
	return s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		if tokenID != "" {
			if err := s.sessions.RevokeAccessToken(ctx, tokenID, userID, tokenExpiresAt); err != nil {
				return err
			}
		}
		if allSessions {
			if err := s.sessions.RevokeAllSessions(ctx, userID, now); err != nil {
				return err
			}
		} else if trimmed := strings.TrimSpace(rawRefreshToken); trimmed != "" {
			if err := s.sessions.RevokeRefreshTokenByHash(ctx, userID, hashToken(trimmed)); err != nil {
				return err
			}
		}
		if s.audit != nil {
			return s.audit.Record(ctx, AuditEvent{
				Action: "AUTH_LOGOUT", AggregateType: "USER", AggregateID: userID, ActorID: userID,
				Data: map[string]any{"all_sessions": allSessions},
			})
		}
		return nil
	})
}

func (s *AuthService) recordBestEffort(ctx context.Context, e AuditEvent) {
	if s.audit == nil {
		return
	}
	_ = s.audit.Record(ctx, e)
}

// rejectAfterDummyCheck spends one hash comparison and returns ErrInvalidCredentials,
// or the hasher's error if it could not run (so overload is never disguised as a bad password).
func (s *AuthService) rejectAfterDummyCheck(ctx context.Context, password string) error {
	if _, err := s.hasher.Check(ctx, password, s.dummy()); err != nil {
		return err
	}
	return ErrInvalidCredentials
}

func (s *AuthService) dummy() string {
	s.dummyOnce.Do(func() {
		// A failure leaves an empty hash; Check then simply returns false.
		s.dummyHash, _ = s.hasher.Make("timing-equalizer")
	})
	return s.dummyHash
}

func generateOpaqueToken() (raw, hash string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	return raw, hashToken(raw), nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
