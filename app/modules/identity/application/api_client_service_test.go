package application

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/lathief/RiskForge/app/modules/identity/domain"
)

type memAPIClientRepo struct {
	clients map[string]domain.APIClient
	events  []AuditEvent
}

func newMemAPIClientRepo() *memAPIClientRepo {
	return &memAPIClientRepo{clients: map[string]domain.APIClient{}}
}

func (m *memAPIClientRepo) FindByPrefix(_ context.Context, prefix string) (domain.APIClient, error) {
	for _, c := range m.clients {
		if c.PrimaryKeyPrefix == prefix || c.SecondaryKeyPrefix == prefix {
			return c, nil
		}
	}
	return domain.APIClient{}, ErrAPIClientNotFound
}

func (m *memAPIClientRepo) FindByID(_ context.Context, id string) (domain.APIClient, error) {
	c, ok := m.clients[id]
	if !ok {
		return domain.APIClient{}, ErrAPIClientNotFound
	}
	return c, nil
}

func (m *memAPIClientRepo) FindByIDForUpdate(ctx context.Context, id string) (domain.APIClient, error) {
	return m.FindByID(ctx, id)
}

func (m *memAPIClientRepo) List(_ context.Context, _ APIClientListFilter) ([]domain.APIClient, int64, error) {
	out := make([]domain.APIClient, 0, len(m.clients))
	for _, c := range m.clients {
		out = append(out, c)
	}
	return out, int64(len(out)), nil
}

func (m *memAPIClientRepo) Insert(_ context.Context, name, keyPrefix, keyHash string, products []string, ratePerMin, rateBurst *int, createdBy string) (domain.APIClient, error) {
	id := "cli-" + keyPrefix
	c := domain.APIClient{
		ID: id, UserID: "usr-" + keyPrefix, Name: name, Active: true,
		PrimaryKeyPrefix: keyPrefix, PrimaryKeyHash: keyHash,
		AllowedProducts: products, RateLimitPerMin: ratePerMin, RateLimitBurst: rateBurst, CreatedBy: createdBy,
	}
	m.clients[id] = c
	return c, nil
}

func (m *memAPIClientRepo) ReplaceProducts(_ context.Context, id string, products []string) (domain.APIClient, error) {
	c := m.clients[id]
	c.AllowedProducts = products
	m.clients[id] = c
	return c, nil
}

func (m *memAPIClientRepo) RotateKey(_ context.Context, id, newPrefix, newHash string, keepSecondary bool, secondaryExpiresAt *time.Time) (domain.APIClient, error) {
	c := m.clients[id]
	if keepSecondary {
		c.SecondaryKeyPrefix = c.PrimaryKeyPrefix
		c.SecondaryKeyHash = c.PrimaryKeyHash
		c.SecondaryKeyExpiresAt = secondaryExpiresAt
	} else {
		c.SecondaryKeyPrefix = ""
		c.SecondaryKeyHash = ""
		c.SecondaryKeyExpiresAt = nil
	}
	c.PrimaryKeyPrefix = newPrefix
	c.PrimaryKeyHash = newHash
	m.clients[id] = c
	return c, nil
}

func (m *memAPIClientRepo) Revoke(_ context.Context, id string, now time.Time) (domain.APIClient, error) {
	c := m.clients[id]
	c.Active = false
	c.RevokedAt = &now
	c.SecondaryKeyPrefix = ""
	c.SecondaryKeyHash = ""
	c.SecondaryKeyExpiresAt = nil
	m.clients[id] = c
	return c, nil
}

func (m *memAPIClientRepo) Record(_ context.Context, e AuditEvent) error {
	m.events = append(m.events, e)
	return nil
}

type fakeProductChecker map[string]bool

func (f fakeProductChecker) Exists(_ context.Context, code string) (bool, error) {
	return f[code], nil
}

func TestAPIClientLifecycleDualKeyRotationAndProductScope(t *testing.T) {
	now := time.Date(2026, 12, 12, 12, 0, 0, 0, time.UTC)
	repo := newMemAPIClientRepo()
	svc := NewAPIClientService(repo, fakeProductChecker{"KTA_DEMO": true, "CC_DEMO": true}, noopTx{}, repo).
		WithClock(func() time.Time { return now })

	// Unknown product rejected with ValidationError
	_, err := svc.Create(context.Background(), "admin-1", CreateAPIClientInput{
		Name: "Mobile App", ProductCodes: []string{"NO_SUCH_PROD"},
	})
	var verr *domain.ValidationError
	require.ErrorAs(t, err, &verr)

	// Provision client scoped to KTA_DEMO only
	issued, err := svc.Create(context.Background(), "admin-1", CreateAPIClientInput{
		Name: "KTA Mobile", ProductCodes: []string{"KTA_DEMO"},
	})
	require.NoError(t, err)
	assert.True(t, len(issued.RawKey) > domain.APIKeyLookupPrefixLen)

	// Authenticate with primary key and verify product scoping
	p, err := svc.AuthenticateKey(context.Background(), issued.RawKey)
	require.NoError(t, err)
	assert.True(t, p.IsAPIClient())
	assert.True(t, p.CanAccessProduct("KTA_DEMO"))
	assert.False(t, p.CanAccessProduct("CC_DEMO"))
	assert.True(t, p.Can(domain.PermDecisionEval))
	assert.False(t, p.Can(domain.PermPolicyRead))

	// Zero-downtime dual-key rotation (1h grace period)
	rotated, err := svc.RotateKey(context.Background(), "admin-1", issued.Client.ID, time.Hour)
	require.NoError(t, err)
	assert.NotEqual(t, issued.RawKey, rotated.RawKey)

	// Both old (secondary) and new (primary) keys work during grace period
	_, err = svc.AuthenticateKey(context.Background(), issued.RawKey)
	require.NoError(t, err)
	_, err = svc.AuthenticateKey(context.Background(), rotated.RawKey)
	require.NoError(t, err)

	// After grace period expires, old key is rejected while new key stays valid
	now = now.Add(61 * time.Minute)
	_, err = svc.AuthenticateKey(context.Background(), issued.RawKey)
	require.ErrorIs(t, err, ErrUnauthenticated)
	_, err = svc.AuthenticateKey(context.Background(), rotated.RawKey)
	require.NoError(t, err)

	// Revoke invalidates all keys immediately
	_, err = svc.Revoke(context.Background(), "admin-1", issued.Client.ID)
	require.NoError(t, err)
	_, err = svc.AuthenticateKey(context.Background(), rotated.RawKey)
	require.ErrorIs(t, err, ErrUnauthenticated)
}
