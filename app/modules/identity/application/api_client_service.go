package application

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lathief/RiskForge/app/modules/identity/domain"
	"github.com/lathief/RiskForge/app/platform/tx"
)

var (
	ErrAPIClientNotFound = errors.New("api client not found")
	ErrAPIClientRevoked  = errors.New("api client is revoked")
	ErrUnknownProduct    = errors.New("unknown product code")
)

// ProductChecker verifies product codes exist in the catalog module without cross-schema SQL.
type ProductChecker interface {
	Exists(ctx context.Context, productCode string) (bool, error)
}

// CreateAPIClientInput carries validated input to provision a scoped API client.
type CreateAPIClientInput struct {
	Name            string
	ProductCodes    []string
	RateLimitPerMin *int
	RateLimitBurst  *int
}

// IssuedAPIClient pairs the persisted API client metadata with the one-time raw key.
type IssuedAPIClient struct {
	Client domain.APIClient
	RawKey string
}

// APIClientListFilter selects a page of API clients.
type APIClientListFilter struct {
	Active  *bool
	Page    int
	PerPage int
}

// APIClientPage is one page of API clients.
type APIClientPage struct {
	Items   []domain.APIClient
	Total   int64
	Page    int
	PerPage int
}

// APIClientRepository persists scoped API clients and their product whitelists.
type APIClientRepository interface {
	FindByPrefix(ctx context.Context, prefix string) (domain.APIClient, error)
	FindByID(ctx context.Context, id string) (domain.APIClient, error)
	FindByIDForUpdate(ctx context.Context, id string) (domain.APIClient, error)
	List(ctx context.Context, f APIClientListFilter) ([]domain.APIClient, int64, error)
	Insert(ctx context.Context, name, keyPrefix, keyHash string, products []string, ratePerMin, rateBurst *int, createdBy string) (domain.APIClient, error)
	ReplaceProducts(ctx context.Context, id string, products []string) (domain.APIClient, error)
	RotateKey(ctx context.Context, id, newPrefix, newHash string, keepSecondary bool, secondaryExpiresAt *time.Time) (domain.APIClient, error)
	Revoke(ctx context.Context, id string, now time.Time) (domain.APIClient, error)
}

// APIClientService manages scoped API clients and authenticates X-API-Key credentials (SEC-03).
type APIClientService struct {
	repo     APIClientRepository
	products ProductChecker
	tx       tx.Manager
	audit    AuditTrail
	now      func() time.Time
}

func NewAPIClientService(repo APIClientRepository, products ProductChecker, txm tx.Manager, audit AuditTrail) *APIClientService {
	return &APIClientService{repo: repo, products: products, tx: txm, audit: audit, now: time.Now}
}

func (s *APIClientService) WithClock(fn func() time.Time) *APIClientService {
	if fn != nil {
		s.now = fn
	}
	return s
}

// AuthenticateKey validates a raw X-API-Key against primary or unexpired secondary key hashes
// using O(1) prefix lookup and constant-time digest comparison.
func (s *APIClientService) AuthenticateKey(ctx context.Context, rawKey string) (domain.Principal, error) {
	rawKey = strings.TrimSpace(rawKey)
	if !strings.HasPrefix(rawKey, domain.APIKeyPrefix) || len(rawKey) <= domain.APIKeyLookupPrefixLen {
		return domain.Principal{}, ErrUnauthenticated
	}
	prefix := rawKey[:domain.APIKeyLookupPrefixLen]
	client, err := s.repo.FindByPrefix(ctx, prefix)
	if errors.Is(err, ErrAPIClientNotFound) {
		return domain.Principal{}, ErrUnauthenticated
	}
	if err != nil {
		return domain.Principal{}, fmt.Errorf("find api client by prefix: %w", err)
	}
	if !client.Active || client.RevokedAt != nil {
		return domain.Principal{}, ErrUnauthenticated
	}

	gotHash := hashToken(rawKey)
	now := s.now().UTC()
	primaryMatch := client.PrimaryKeyPrefix == prefix &&
		subtle.ConstantTimeCompare([]byte(gotHash), []byte(client.PrimaryKeyHash)) == 1
	secondaryValid := client.SecondaryKeyPrefix == prefix &&
		client.SecondaryKeyHash != "" &&
		(client.SecondaryKeyExpiresAt == nil || now.Before(*client.SecondaryKeyExpiresAt))
	secondaryMatch := secondaryValid &&
		subtle.ConstantTimeCompare([]byte(gotHash), []byte(client.SecondaryKeyHash)) == 1

	if !primaryMatch && !secondaryMatch {
		return domain.Principal{}, ErrUnauthenticated
	}
	return client.Principal(), nil
}

func (s *APIClientService) List(ctx context.Context, f APIClientListFilter) (APIClientPage, error) {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PerPage < 1 {
		f.PerPage = DefaultPerPage
	}
	if f.PerPage > MaxPerPage {
		f.PerPage = MaxPerPage
	}
	items, total, err := s.repo.List(ctx, f)
	if err != nil {
		return APIClientPage{}, err
	}
	return APIClientPage{Items: items, Total: total, Page: f.Page, PerPage: f.PerPage}, nil
}

func (s *APIClientService) Get(ctx context.Context, id string) (domain.APIClient, error) {
	return s.repo.FindByID(ctx, id)
}

func (s *APIClientService) Create(ctx context.Context, actorID string, in CreateAPIClientInput) (IssuedAPIClient, error) {
	var fields []domain.FieldError
	fields = append(fields, domain.ValidateAPIClientName(in.Name)...)
	if in.RateLimitPerMin != nil && *in.RateLimitPerMin < 1 {
		fields = append(fields, domain.FieldError{Field: "rate_limit_per_min", Issue: "must_be_positive"})
	}
	if in.RateLimitBurst != nil && *in.RateLimitBurst < 1 {
		fields = append(fields, domain.FieldError{Field: "rate_limit_burst", Issue: "must_be_positive"})
	}
	products, prodErr := domain.ParseAndValidateProductCodes(in.ProductCodes)
	var verr *domain.ValidationError
	if prodErr != nil && asValidationError(prodErr, &verr) {
		fields = append(fields, verr.Fields...)
	}
	if len(fields) > 0 {
		return IssuedAPIClient{}, &domain.ValidationError{Fields: fields}
	}
	if err := s.verifyProductsExist(ctx, products); err != nil {
		return IssuedAPIClient{}, err
	}

	rawKey, prefix, hash, err := generateAPIKey()
	if err != nil {
		return IssuedAPIClient{}, fmt.Errorf("generate api key: %w", err)
	}

	var created domain.APIClient
	err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		var err error
		created, err = s.repo.Insert(ctx, strings.TrimSpace(in.Name), prefix, hash, products, in.RateLimitPerMin, in.RateLimitBurst, actorID)
		if err != nil {
			return err
		}
		if s.audit != nil {
			return s.audit.Record(ctx, AuditEvent{
				Action: "API_CLIENT_CREATED", AggregateType: "API_CLIENT", AggregateID: created.ID, ActorID: actorID,
				Data: map[string]any{
					"name":          created.Name,
					"key_prefix":    created.PrimaryKeyPrefix,
					"product_codes": created.AllowedProducts,
				},
			})
		}
		return nil
	})
	if err != nil {
		return IssuedAPIClient{}, err
	}
	return IssuedAPIClient{Client: created, RawKey: rawKey}, nil
}

func (s *APIClientService) ReplaceProducts(ctx context.Context, actorID, id string, rawProducts []string) (domain.APIClient, error) {
	products, err := domain.ParseAndValidateProductCodes(rawProducts)
	if err != nil {
		return domain.APIClient{}, err
	}
	if err := s.verifyProductsExist(ctx, products); err != nil {
		return domain.APIClient{}, err
	}

	var updated domain.APIClient
	err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		current, err := s.repo.FindByIDForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if !current.Active || current.RevokedAt != nil {
			return ErrAPIClientRevoked
		}
		updated, err = s.repo.ReplaceProducts(ctx, current.ID, products)
		if err != nil {
			return err
		}
		if s.audit != nil {
			return s.audit.Record(ctx, AuditEvent{
				Action: "API_CLIENT_PRODUCTS_UPDATED", AggregateType: "API_CLIENT", AggregateID: updated.ID, ActorID: actorID,
				Data: map[string]any{"product_codes": updated.AllowedProducts},
			})
		}
		return nil
	})
	return updated, err
}

// RotateKey performs zero-downtime dual-key rotation: the current primary key becomes the
// secondary key valid for gracePeriod (when gracePeriod > 0), and a brand-new primary key
// is issued immediately.
func (s *APIClientService) RotateKey(ctx context.Context, actorID, id string, gracePeriod time.Duration) (IssuedAPIClient, error) {
	if gracePeriod < 0 || gracePeriod > domain.MaxRotationGrace {
		return IssuedAPIClient{}, &domain.ValidationError{
			Fields: []domain.FieldError{{Field: "grace_period_seconds", Issue: "out_of_range"}},
		}
	}
	rawKey, prefix, hash, err := generateAPIKey()
	if err != nil {
		return IssuedAPIClient{}, fmt.Errorf("generate api key: %w", err)
	}
	now := s.now().UTC()
	keepSecondary := gracePeriod > 0
	var secondaryExp *time.Time
	if keepSecondary {
		t := now.Add(gracePeriod)
		secondaryExp = &t
	}

	var updated domain.APIClient
	err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		current, err := s.repo.FindByIDForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if !current.Active || current.RevokedAt != nil {
			return ErrAPIClientRevoked
		}
		updated, err = s.repo.RotateKey(ctx, current.ID, prefix, hash, keepSecondary, secondaryExp)
		if err != nil {
			return err
		}
		if s.audit != nil {
			return s.audit.Record(ctx, AuditEvent{
				Action: "API_CLIENT_KEY_ROTATED", AggregateType: "API_CLIENT", AggregateID: updated.ID, ActorID: actorID,
				Data: map[string]any{
					"key_prefix":           updated.PrimaryKeyPrefix,
					"grace_period_seconds": int(gracePeriod.Seconds()),
				},
			})
		}
		return nil
	})
	if err != nil {
		return IssuedAPIClient{}, err
	}
	return IssuedAPIClient{Client: updated, RawKey: rawKey}, nil
}

func (s *APIClientService) Revoke(ctx context.Context, actorID, id string) (domain.APIClient, error) {
	now := s.now().UTC()
	var revoked domain.APIClient
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		current, err := s.repo.FindByIDForUpdate(ctx, id)
		if err != nil {
			return err
		}
		revoked, err = s.repo.Revoke(ctx, current.ID, now)
		if err != nil {
			return err
		}
		if s.audit != nil {
			return s.audit.Record(ctx, AuditEvent{
				Action: "API_CLIENT_REVOKED", AggregateType: "API_CLIENT", AggregateID: revoked.ID, ActorID: actorID,
				Data: map[string]any{"name": revoked.Name, "key_prefix": revoked.PrimaryKeyPrefix},
			})
		}
		return nil
	})
	return revoked, err
}

func (s *APIClientService) verifyProductsExist(ctx context.Context, products []string) error {
	if s.products == nil {
		return nil
	}
	var fields []domain.FieldError
	for i, code := range products {
		ok, err := s.products.Exists(ctx, code)
		if err != nil {
			return err
		}
		if !ok {
			fields = append(fields, domain.FieldError{Field: fmt.Sprintf("product_codes[%d]", i), Issue: "unknown_product"})
		}
	}
	if len(fields) > 0 {
		return &domain.ValidationError{Fields: fields}
	}
	return nil
}

func generateAPIKey() (raw, prefix, hash string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", "", err
	}
	raw = domain.APIKeyPrefix + hex.EncodeToString(buf)
	prefix = raw[:domain.APIKeyLookupPrefixLen]
	return raw, prefix, hashToken(raw), nil
}
