package infrastructure

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/lathief/RiskForge/app/modules/identity/application"
	"github.com/lathief/RiskForge/app/modules/identity/domain"
	"github.com/lathief/RiskForge/app/platform/database"
)

type apiClientRow struct {
	ID                    string     `db:"id"`
	UserID                string     `db:"user_id"`
	Name                  string     `db:"name"`
	Active                bool       `db:"active"`
	PrimaryKeyPrefix      string     `db:"primary_key_prefix"`
	PrimaryKeyHash        string     `db:"primary_key_hash"`
	SecondaryKeyPrefix    *string    `db:"secondary_key_prefix"`
	SecondaryKeyHash      *string    `db:"secondary_key_hash"`
	SecondaryKeyExpiresAt *time.Time `db:"secondary_key_expires_at"`
	RateLimitPerMin       *int       `db:"rate_limit_per_min"`
	RateLimitBurst        *int       `db:"rate_limit_burst"`
	CreatedBy             *string    `db:"created_by"`
	CreatedAt             time.Time  `db:"created_at"`
	UpdatedAt             time.Time  `db:"updated_at"`
	RevokedAt             *time.Time `db:"revoked_at"`
	Products              string     `db:"products"`
}

const selectAPIClient = `SELECT c.id::text AS id, c.user_id::text AS user_id, c.name, (c.active AND u.active) AS active,
	c.primary_key_prefix, c.primary_key_hash,
	c.secondary_key_prefix, c.secondary_key_hash, c.secondary_key_expires_at,
	c.rate_limit_per_min, c.rate_limit_burst,
	c.created_by::text AS created_by, c.created_at, c.updated_at, c.revoked_at,
	COALESCE((SELECT json_agg(p.product_code ORDER BY p.product_code)
	            FROM identity.api_client_products p WHERE p.api_client_id = c.id)::text, '[]') AS products
	FROM identity.api_clients c
	JOIN identity.users u ON u.id = c.user_id`

// APIClientRepository reads and writes identity.api_clients and identity.api_client_products.
type APIClientRepository struct {
	db *database.Manager
}

var _ application.APIClientRepository = (*APIClientRepository)(nil)

func NewAPIClientRepository(db *database.Manager) *APIClientRepository {
	return &APIClientRepository{db: db}
}

func (r *APIClientRepository) FindByPrefix(ctx context.Context, prefix string) (domain.APIClient, error) {
	var rows []apiClientRow
	err := r.db.Querier(ctx).Select(&rows,
		selectAPIClient+` WHERE (c.primary_key_prefix = $1 OR c.secondary_key_prefix = $1) AND u.active = TRUE LIMIT 1`,
		prefix)
	return assembleAPIClient(rows, err)
}

func (r *APIClientRepository) FindByID(ctx context.Context, id string) (domain.APIClient, error) {
	if !uuidPattern.MatchString(id) {
		return domain.APIClient{}, application.ErrAPIClientNotFound
	}
	var rows []apiClientRow
	err := r.db.Querier(ctx).Select(&rows, selectAPIClient+` WHERE c.id = $1::uuid`, id)
	return assembleAPIClient(rows, err)
}

func (r *APIClientRepository) FindByIDForUpdate(ctx context.Context, id string) (domain.APIClient, error) {
	if !uuidPattern.MatchString(id) {
		return domain.APIClient{}, application.ErrAPIClientNotFound
	}
	var locked []string
	if err := r.db.Querier(ctx).Select(&locked, `SELECT id::text FROM identity.api_clients WHERE id = $1::uuid FOR UPDATE`, id); err != nil {
		return domain.APIClient{}, err
	}
	if len(locked) == 0 {
		return domain.APIClient{}, application.ErrAPIClientNotFound
	}
	return r.FindByID(ctx, id)
}

func (r *APIClientRepository) List(ctx context.Context, f application.APIClientListFilter) ([]domain.APIClient, int64, error) {
	var activeArg any
	if f.Active != nil {
		activeArg = *f.Active
	}
	const where = ` WHERE ($1::boolean IS NULL OR c.active = $1::boolean)`
	q := r.db.Querier(ctx)
	var totals []int64
	if err := q.Select(&totals, `SELECT COUNT(*) FROM identity.api_clients c`+where, activeArg); err != nil {
		return nil, 0, err
	}
	var rows []apiClientRow
	if err := q.Select(&rows,
		selectAPIClient+where+` ORDER BY c.created_at DESC, c.id DESC LIMIT $2 OFFSET $3`,
		activeArg, f.PerPage, (f.Page-1)*f.PerPage); err != nil {
		return nil, 0, err
	}
	out := make([]domain.APIClient, 0, len(rows))
	for _, row := range rows {
		c, err := rowToAPIClient(row)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	return out, totals[0], nil
}

// Insert creates a dedicated non-login service user (API_CONSUMER role, unusable password hash)
// and links the new identity.api_clients row and product whitelist to it atomically.
func (r *APIClientRepository) Insert(ctx context.Context, name, keyPrefix, keyHash string, products []string, ratePerMin, rateBurst *int, createdBy string) (domain.APIClient, error) {
	q := r.db.Querier(ctx)
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		return domain.APIClient{}, err
	}
	serviceUsername := "svc_client_" + hex.EncodeToString(suffix)
	var userIDs []string
	if err := q.Select(&userIDs,
		`INSERT INTO identity.users (username, password_hash, active)
		 VALUES ($1, '!api-client-no-password-login', TRUE)
		 RETURNING id::text`, serviceUsername); err != nil {
		return domain.APIClient{}, err
	}
	userID := userIDs[0]
	if err := q.Statement(
		`INSERT INTO identity.user_roles (user_id, role_code) VALUES ($1::uuid, 'API_CONSUMER')`, userID); err != nil {
		return domain.APIClient{}, err
	}

	var createdByArg any
	if createdBy != "" {
		createdByArg = createdBy
	}
	var clientIDs []string
	if err := q.Select(&clientIDs,
		`INSERT INTO identity.api_clients (user_id, name, primary_key_prefix, primary_key_hash, rate_limit_per_min, rate_limit_burst, created_by)
		 VALUES ($1::uuid, $2, $3, $4, $5, $6, $7::uuid)
		 RETURNING id::text`,
		userID, name, keyPrefix, keyHash, ratePerMin, rateBurst, createdByArg); err != nil {
		return domain.APIClient{}, err
	}
	clientID := clientIDs[0]
	for _, code := range products {
		if err := q.Statement(
			`INSERT INTO identity.api_client_products (api_client_id, product_code) VALUES ($1::uuid, $2)`,
			clientID, code); err != nil {
			return domain.APIClient{}, err
		}
	}
	return r.FindByID(ctx, clientID)
}

func (r *APIClientRepository) ReplaceProducts(ctx context.Context, id string, products []string) (domain.APIClient, error) {
	q := r.db.Querier(ctx)
	if err := q.Statement(`DELETE FROM identity.api_client_products WHERE api_client_id = $1::uuid`, id); err != nil {
		return domain.APIClient{}, err
	}
	for _, code := range products {
		if err := q.Statement(
			`INSERT INTO identity.api_client_products (api_client_id, product_code) VALUES ($1::uuid, $2)`,
			id, code); err != nil {
			return domain.APIClient{}, err
		}
	}
	if err := q.Statement(`UPDATE identity.api_clients SET updated_at = now() WHERE id = $1::uuid`, id); err != nil {
		return domain.APIClient{}, err
	}
	return r.FindByID(ctx, id)
}

func (r *APIClientRepository) RotateKey(ctx context.Context, id, newPrefix, newHash string, keepSecondary bool, secondaryExpiresAt *time.Time) (domain.APIClient, error) {
	q := r.db.Querier(ctx)
	if keepSecondary {
		if err := q.Statement(
			`UPDATE identity.api_clients
			    SET secondary_key_prefix = primary_key_prefix,
			        secondary_key_hash = primary_key_hash,
			        secondary_key_expires_at = $4,
			        primary_key_prefix = $2,
			        primary_key_hash = $3,
			        updated_at = now()
			  WHERE id = $1::uuid`,
			id, newPrefix, newHash, secondaryExpiresAt); err != nil {
			return domain.APIClient{}, err
		}
	} else {
		if err := q.Statement(
			`UPDATE identity.api_clients
			    SET secondary_key_prefix = NULL,
			        secondary_key_hash = NULL,
			        secondary_key_expires_at = NULL,
			        primary_key_prefix = $2,
			        primary_key_hash = $3,
			        updated_at = now()
			  WHERE id = $1::uuid`,
			id, newPrefix, newHash); err != nil {
			return domain.APIClient{}, err
		}
	}
	return r.FindByID(ctx, id)
}

func (r *APIClientRepository) Revoke(ctx context.Context, id string, now time.Time) (domain.APIClient, error) {
	q := r.db.Querier(ctx)
	var userIDs []string
	if err := q.Select(&userIDs,
		`UPDATE identity.api_clients
		    SET active = FALSE,
		        revoked_at = COALESCE(revoked_at, $2),
		        secondary_key_prefix = NULL,
		        secondary_key_hash = NULL,
		        secondary_key_expires_at = NULL,
		        updated_at = now()
		  WHERE id = $1::uuid
		  RETURNING user_id::text`,
		id, now); err != nil {
		return domain.APIClient{}, err
	}
	if len(userIDs) == 0 {
		return domain.APIClient{}, application.ErrAPIClientNotFound
	}
	if err := q.Statement(`UPDATE identity.users SET active = FALSE, updated_at = now() WHERE id = $1::uuid`, userIDs[0]); err != nil {
		return domain.APIClient{}, err
	}
	return r.FindByID(ctx, id)
}

func assembleAPIClient(rows []apiClientRow, err error) (domain.APIClient, error) {
	if err != nil {
		return domain.APIClient{}, err
	}
	if len(rows) == 0 {
		return domain.APIClient{}, application.ErrAPIClientNotFound
	}
	return rowToAPIClient(rows[0])
}

func rowToAPIClient(row apiClientRow) (domain.APIClient, error) {
	var products []string
	if err := json.Unmarshal([]byte(row.Products), &products); err != nil {
		return domain.APIClient{}, fmt.Errorf("api client %s: products: %w", row.ID, err)
	}
	c := domain.APIClient{
		ID:                    row.ID,
		UserID:                row.UserID,
		Name:                  row.Name,
		Active:                row.Active,
		PrimaryKeyPrefix:      row.PrimaryKeyPrefix,
		PrimaryKeyHash:        row.PrimaryKeyHash,
		SecondaryKeyExpiresAt: row.SecondaryKeyExpiresAt,
		RateLimitPerMin:       row.RateLimitPerMin,
		RateLimitBurst:        row.RateLimitBurst,
		AllowedProducts:       products,
		CreatedAt:             row.CreatedAt,
		UpdatedAt:             row.UpdatedAt,
		RevokedAt:             row.RevokedAt,
	}
	if row.SecondaryKeyPrefix != nil {
		c.SecondaryKeyPrefix = *row.SecondaryKeyPrefix
	}
	if row.SecondaryKeyHash != nil {
		c.SecondaryKeyHash = *row.SecondaryKeyHash
	}
	if row.CreatedBy != nil {
		c.CreatedBy = *row.CreatedBy
	}
	return c, nil
}
