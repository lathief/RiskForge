package application

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lathief/RiskForge/app/modules/identity/domain"
)

type noopTx struct{}

func (noopTx) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

type txLockKey struct{}

type memSessionRepo struct {
	mu             sync.Mutex
	adminLock      sync.Mutex
	users          map[string]domain.User
	apiClientUsers map[string]bool
	revokedAccess  map[string]bool
	refreshTokens  map[string]RefreshTokenRecord // hash -> record
	events         []AuditEvent
	failRecordErr  error
}

func (m *memSessionRepo) WithinTransaction(ctx context.Context, fn func(context.Context) error) error {
	unlocked := false
	txCtx := context.WithValue(ctx, txLockKey{}, &unlocked)
	defer func() {
		if unlocked {
			m.adminLock.Unlock()
		}
	}()
	return fn(txCtx)
}

func (m *memSessionRepo) IsAPIClientUser(_ context.Context, userID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.apiClientUsers[userID], nil
}

func (m *memSessionRepo) LockAdmins(ctx context.Context) error {
	if flag, ok := ctx.Value(txLockKey{}).(*bool); ok && !*flag {
		m.adminLock.Lock()
		*flag = true
	}
	return nil
}

func newMemSessionRepo(users ...domain.User) *memSessionRepo {
	m := &memSessionRepo{
		users:         map[string]domain.User{},
		revokedAccess: map[string]bool{},
		refreshTokens: map[string]RefreshTokenRecord{},
	}
	for _, u := range users {
		if u.TokenVersion < 1 {
			u.TokenVersion = 1
		}
		m.users[u.ID] = u
	}
	return m
}

func (m *memSessionRepo) FindByUsername(_ context.Context, username string) (domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.users {
		if strings.EqualFold(u.Username, username) {
			return u, nil
		}
	}
	return domain.User{}, ErrUserNotFound
}

func (m *memSessionRepo) FindByID(_ context.Context, id string) (domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[id]
	if !ok {
		return domain.User{}, ErrUserNotFound
	}
	return u, nil
}

func (m *memSessionRepo) FindByIDForUpdate(ctx context.Context, id string) (domain.User, error) {
	return m.FindByID(ctx, id)
}

func (m *memSessionRepo) FindForToken(_ context.Context, userID, tokenID string) (domain.User, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[userID]
	if !ok {
		return domain.User{}, false, ErrUserNotFound
	}
	return u, m.revokedAccess[tokenID], nil
}

func (m *memSessionRepo) RecordLoginFailure(_ context.Context, userID string, threshold int, now time.Time, baseDur, maxDur time.Duration) (int, *time.Time, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failRecordErr != nil {
		return 0, nil, m.failRecordErr
	}
	u, ok := m.users[userID]
	if !ok {
		return 0, nil, ErrUserNotFound
	}
	if u.LockedUntil != nil && u.LockedUntil.After(now) {
		return u.FailedLoginAttempts, u.LockedUntil, nil
	}
	u.FailedLoginAttempts++
	if threshold > 0 && u.FailedLoginAttempts >= threshold {
		dur := baseDur
		exp := u.FailedLoginAttempts - threshold
		for i := 0; i < exp && dur < maxDur; i++ {
			if dur > maxDur/2 {
				dur = maxDur
				break
			}
			dur *= 2
		}
		if dur > maxDur {
			dur = maxDur
		}
		cand := now.Add(dur)
		if u.LockedUntil == nil || cand.After(*u.LockedUntil) {
			u.LockedUntil = &cand
		}
	}
	m.users[userID] = u
	return u.FailedLoginAttempts, u.LockedUntil, nil
}

func (m *memSessionRepo) ResetLoginFailures(_ context.Context, userID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.users[userID]
	u.FailedLoginAttempts = 0
	u.LockedUntil = nil
	m.users[userID] = u
	return nil
}

func (m *memSessionRepo) RevokeAccessToken(_ context.Context, tokenID, _ string, _ time.Time) error {
	m.revokedAccess[tokenID] = true
	return nil
}

func (m *memSessionRepo) InsertRefreshToken(_ context.Context, userID, tokenHash string, expiresAt time.Time) error {
	m.refreshTokens[tokenHash] = RefreshTokenRecord{ID: "rt-" + tokenHash[:8], UserID: userID, ExpiresAt: expiresAt}
	return nil
}

func (m *memSessionRepo) FindRefreshTokenByHashForUpdate(_ context.Context, tokenHash string) (RefreshTokenRecord, error) {
	rec, ok := m.refreshTokens[tokenHash]
	if !ok {
		return RefreshTokenRecord{}, ErrUnauthenticated
	}
	return rec, nil
}

func (m *memSessionRepo) RevokeRefreshTokenByID(_ context.Context, id string) error {
	now := time.Now().UTC()
	for h, rec := range m.refreshTokens {
		if rec.ID == id {
			rec.RevokedAt = &now
			m.refreshTokens[h] = rec
		}
	}
	return nil
}

func (m *memSessionRepo) RevokeRefreshTokenByHash(_ context.Context, userID, tokenHash string) error {
	now := time.Now().UTC()
	if rec, ok := m.refreshTokens[tokenHash]; ok && rec.UserID == userID {
		rec.RevokedAt = &now
		m.refreshTokens[tokenHash] = rec
	}
	return nil
}

func (m *memSessionRepo) RevokeAllSessions(_ context.Context, userID string, validAfter time.Time) error {
	u := m.users[userID]
	u.TokenVersion++
	u.TokensValidAfter = &validAfter
	m.users[userID] = u
	for h, rec := range m.refreshTokens {
		if rec.UserID == userID && rec.RevokedAt == nil {
			t := validAfter
			rec.RevokedAt = &t
			m.refreshTokens[h] = rec
		}
	}
	return nil
}

func (m *memSessionRepo) List(_ context.Context, _ UserListFilter) ([]domain.User, int64, error) {
	out := make([]domain.User, 0, len(m.users))
	for _, u := range m.users {
		out = append(out, u)
	}
	return out, int64(len(out)), nil
}

func (m *memSessionRepo) Insert(_ context.Context, username, passwordHash string, active bool, roles []domain.Role, scopes []domain.ApprovalScope) (domain.User, error) {
	for _, u := range m.users {
		if strings.EqualFold(u.Username, username) {
			return domain.User{}, ErrUsernameTaken
		}
	}
	u := domain.User{
		ID: "u-" + username, Username: username, PasswordHash: passwordHash, Active: active,
		Roles: roles, ApprovalScopes: scopes, TokenVersion: 1,
	}
	m.users[u.ID] = u
	return u, nil
}

func (m *memSessionRepo) UpdateLifecycle(_ context.Context, id string, active bool, passwordHash *string, unlock bool, revokeSessions bool, now time.Time) (domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.users[id]
	u.Active = active
	if passwordHash != nil {
		u.PasswordHash = *passwordHash
	}
	if unlock {
		u.FailedLoginAttempts = 0
		u.LockedUntil = nil
	}
	if revokeSessions {
		u.TokenVersion++
		u.TokensValidAfter = &now
	}
	m.users[id] = u
	return u, nil
}

func (m *memSessionRepo) ReplaceRoles(_ context.Context, id string, roles []domain.Role, clearScopes bool) (domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.users[id]
	u.Roles = roles
	if clearScopes {
		u.ApprovalScopes = nil
	}
	m.users[id] = u
	return u, nil
}

func (m *memSessionRepo) ReplaceApprovalScopes(_ context.Context, id string, scopes []domain.ApprovalScope) (domain.User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u := m.users[id]
	u.ApprovalScopes = scopes
	m.users[id] = u
	return u, nil
}

func (m *memSessionRepo) CountActiveAdmins(_ context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, u := range m.users {
		if u.Active && u.Principal().HasRole(domain.RoleAdmin) {
			n++
		}
	}
	return n, nil
}

func (m *memSessionRepo) Record(_ context.Context, e AuditEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append(m.events, e)
	return nil
}

func TestAuthLockoutBackoffAndReset(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	repo := newMemSessionRepo(analyst)
	svc := NewAuthService(repo, &fakeHasher{}).
		WithSessions(repo, noopTx{}).
		WithAudit(repo).
		WithLockout(LockoutConfig{Threshold: 3, BaseDuration: 30 * time.Second, MaxDuration: 2 * time.Minute}).
		WithClock(func() time.Time { return now })

	// 2 failures: still unlocked
	for range 2 {
		_, err := svc.Authenticate(context.Background(), "analyst", "wrong")
		require.ErrorIs(t, err, ErrInvalidCredentials)
		assert.Nil(t, repo.users["u-1"].LockedUntil)
	}
	// 3rd failure locks for 30s
	_, err := svc.Authenticate(context.Background(), "analyst", "wrong")
	require.ErrorIs(t, err, ErrInvalidCredentials)
	require.NotNil(t, repo.users["u-1"].LockedUntil)
	assert.Equal(t, now.Add(30*time.Second), *repo.users["u-1"].LockedUntil)

	// Even the right password fails during lockout
	_, err = svc.Authenticate(context.Background(), "analyst", "correct-horse")
	require.ErrorIs(t, err, ErrInvalidCredentials)

	// After lockout expires, right password succeeds and resets counters
	now = now.Add(31 * time.Second)
	p, err := svc.Authenticate(context.Background(), "analyst", "correct-horse")
	require.NoError(t, err)
	assert.Equal(t, "u-1", p.UserID)
	assert.Zero(t, repo.users["u-1"].FailedLoginAttempts)
	assert.Nil(t, repo.users["u-1"].LockedUntil)
}

func TestAuthConcurrentFailedLoginsRespectThresholdAndLogPersistenceErrors(t *testing.T) {
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	repo := newMemSessionRepo(analyst)
	svc := NewAuthService(repo, &fakeHasher{}).
		WithSessions(repo, noopTx{}).
		WithAudit(repo).
		WithLockout(LockoutConfig{Threshold: 5, BaseDuration: 30 * time.Second, MaxDuration: 15 * time.Minute}).
		WithClock(func() time.Time { return now })

	const workers = 20
	var wg sync.WaitGroup
	errs := make([]error, workers)
	for i := range workers {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = svc.Authenticate(context.Background(), "analyst", "wrong")
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		assert.ErrorIs(t, err, ErrInvalidCredentials)
	}
	assert.Equal(t, 5, repo.users["u-1"].FailedLoginAttempts)
	require.NotNil(t, repo.users["u-1"].LockedUntil)
	assert.Equal(t, now.Add(30*time.Second), *repo.users["u-1"].LockedUntil)

	// RecordLoginFailure errors must be logged instead of silently discarded.
	var loggedErr error
	repoErr := newMemSessionRepo(analyst)
	repoErr.failRecordErr = errors.New("db write timeout")
	svcErr := NewAuthService(repoErr, &fakeHasher{}).
		WithSessions(repoErr, noopTx{}).
		WithErrorLogger(func(_ context.Context, _ string, err error) { loggedErr = err }).
		WithClock(func() time.Time { return now })
	_, err := svcErr.Authenticate(context.Background(), "analyst", "wrong")
	assert.ErrorIs(t, err, ErrInvalidCredentials)
	assert.EqualError(t, loggedErr, "db write timeout")
}

func TestRefreshRotationAndReuseDetection(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	repo := newMemSessionRepo(analyst)
	svc := NewAuthService(repo, &fakeHasher{}).
		WithSessions(repo, noopTx{}).
		WithAudit(repo).
		WithClock(func() time.Time { return now })

	rt1, err := svc.IssueRefreshToken(context.Background(), "u-1", time.Hour)
	require.NoError(t, err)

	// Normal rotation produces rt2 and keeps token_version 1
	p, rt2, err := svc.Refresh(context.Background(), rt1, time.Hour)
	require.NoError(t, err)
	assert.Equal(t, int64(1), p.TokenVersion)
	assert.NotEqual(t, rt1, rt2)

	// Reusing old rt1 triggers reuse detection and bumps token_version -> revoking rt2 too
	_, _, err = svc.Refresh(context.Background(), rt1, time.Hour)
	require.ErrorIs(t, err, ErrUnauthenticated)
	assert.Equal(t, int64(2), repo.users["u-1"].TokenVersion)

	_, _, err = svc.Refresh(context.Background(), rt2, time.Hour)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Access tokens with old version 1 are immediately rejected
	_, err = svc.PrincipalForToken(context.Background(), "u-1", "jti-1", 1, now)
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Access tokens issued before tokens_valid_after are rejected even if token_version matches
	curVer := repo.users["u-1"].TokenVersion
	_, err = svc.PrincipalForToken(context.Background(), "u-1", "jti-stale", curVer, now.Add(-time.Minute))
	require.ErrorIs(t, err, ErrUnauthenticated)

	// Access tokens issued at or after tokens_valid_after with current token_version succeed
	_, err = svc.PrincipalForToken(context.Background(), "u-1", "jti-fresh", curVer, now)
	require.NoError(t, err)
}

func TestLogoutSingleAndAllSessions(t *testing.T) {
	now := time.Now().UTC()
	repo := newMemSessionRepo(analyst)
	svc := NewAuthService(repo, &fakeHasher{}).WithSessions(repo, noopTx{}).WithAudit(repo)

	require.NoError(t, svc.Logout(context.Background(), "u-1", "jti-a", now.Add(time.Hour), "", false))
	_, err := svc.PrincipalForToken(context.Background(), "u-1", "jti-a", 1, now)
	require.ErrorIs(t, err, ErrUnauthenticated)
	// Another session stays active
	_, err = svc.PrincipalForToken(context.Background(), "u-1", "jti-b", 1, now)
	require.NoError(t, err)

	// Logout all sessions kills jti-b too
	require.NoError(t, svc.Logout(context.Background(), "u-1", "jti-b", now.Add(time.Hour), "", true))
	_, err = svc.PrincipalForToken(context.Background(), "u-1", "jti-b", 1, now)
	require.ErrorIs(t, err, ErrUnauthenticated)
}

func TestUserServiceEnforcesSoDSelfAndLastAdminGuards(t *testing.T) {
	admin := domain.User{ID: "admin-1", Username: "admin_one", PasswordHash: "h:pw", Active: true, Roles: []domain.Role{domain.RoleAdmin}, TokenVersion: 1}
	repo := newMemSessionRepo(admin)
	svc := NewUserService(repo, &fakeHasher{}, noopTx{}, repo)

	// Create valid approver with scope
	approver, err := svc.Create(context.Background(), "admin-1", CreateUserInput{
		Username: "approver_new", Password: "secure-password-123", Active: true,
		Roles: []string{"RISK_APPROVER"}, ApprovalScopes: []string{"RISK_LEAD"},
	})
	require.NoError(t, err)
	assert.Equal(t, []domain.ApprovalScope{domain.ScopeRiskLead}, approver.ApprovalScopes)

	// Maker-checker SoD blocked
	_, err = svc.ReplaceRoles(context.Background(), "admin-1", approver.ID, []string{"RISK_ANALYST", "RISK_APPROVER"})
	var sod *domain.SoDConflictError
	require.ErrorAs(t, err, &sod)

	// Self deactivation blocked
	inactive := false
	_, err = svc.Update(context.Background(), "admin-1", "admin-1", UpdateUserInput{Active: &inactive})
	require.ErrorIs(t, err, ErrSelfModification)

	// Removing ADMIN from self blocked
	_, err = svc.ReplaceRoles(context.Background(), "admin-1", "admin-1", []string{"AUDITOR"})
	require.ErrorIs(t, err, ErrSelfModification)

	// Last admin protection when another actor tries to deactivate the only admin
	_, err = svc.Update(context.Background(), "other-actor", "admin-1", UpdateUserInput{Active: &inactive})
	require.ErrorIs(t, err, ErrLastAdmin)

	// Changing approver to analyst clears approval scopes
	updated, err := svc.ReplaceRoles(context.Background(), "admin-1", approver.ID, []string{"RISK_ANALYST"})
	require.NoError(t, err)
	assert.Empty(t, updated.ApprovalScopes)

	// Assigning approval scopes to non-approver fails with SoDConflictError
	_, err = svc.ReplaceApprovalScopes(context.Background(), "admin-1", approver.ID, []string{"RISK_LEAD"})
	require.ErrorAs(t, err, &sod)

	// Service users managed by API clients cannot be modified via UserService.
	svcUser := domain.User{ID: "svc-1", Username: "svc_client_aabbcc", PasswordHash: "!api-client-no-password-login", Active: true, Roles: []domain.Role{domain.RoleAPIConsumer}}
	repo.users[svcUser.ID] = svcUser
	newPw := "attempted-takeover-123"
	_, err = svc.Update(context.Background(), "admin-1", svcUser.ID, UpdateUserInput{Password: &newPw})
	require.ErrorIs(t, err, ErrServiceUserManagedByAPIClient)
	_, err = svc.ReplaceRoles(context.Background(), "admin-1", svcUser.ID, []string{"ADMIN"})
	require.ErrorIs(t, err, ErrServiceUserManagedByAPIClient)
	_, err = svc.ReplaceApprovalScopes(context.Background(), "admin-1", svcUser.ID, []string{})
	require.ErrorIs(t, err, ErrServiceUserManagedByAPIClient)
}

func TestConcurrentAdminsCannotDeactivateEachOther(t *testing.T) {
	adminA := domain.User{ID: "admin-a", Username: "admin_a", PasswordHash: "h:pw", Active: true, Roles: []domain.Role{domain.RoleAdmin}, TokenVersion: 1}
	adminB := domain.User{ID: "admin-b", Username: "admin_b", PasswordHash: "h:pw", Active: true, Roles: []domain.Role{domain.RoleAdmin}, TokenVersion: 1}
	repo := newMemSessionRepo(adminA, adminB)
	svc := NewUserService(repo, &fakeHasher{}, repo, repo)

	inactive := false
	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, errs[0] = svc.Update(context.Background(), adminA.ID, adminB.ID, UpdateUserInput{Active: &inactive})
	}()
	go func() {
		defer wg.Done()
		_, errs[1] = svc.Update(context.Background(), adminB.ID, adminA.ID, UpdateUserInput{Active: &inactive})
	}()
	wg.Wait()

	succeeded, lastAdminErrs := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, ErrLastAdmin):
			lastAdminErrs++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	assert.Equal(t, 1, succeeded, "exactly one admin deactivation should succeed")
	assert.Equal(t, 1, lastAdminErrs, "the concurrent peer must see ErrLastAdmin")
	remaining, err := repo.CountActiveAdmins(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, remaining)
}
