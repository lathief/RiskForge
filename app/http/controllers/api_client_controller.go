package controllers

import (
	"errors"
	"strconv"
	"time"

	"github.com/goravel/framework/contracts/http"

	"github.com/lathief/RiskForge/app/http/responses"
	"github.com/lathief/RiskForge/app/modules/identity/application"
	"github.com/lathief/RiskForge/app/modules/identity/domain"
	"github.com/lathief/RiskForge/app/platform/logging"
)

const (
	codeAPIClientNotFound = "API_CLIENT_NOT_FOUND"
	codeAPIClientRevoked  = "API_CLIENT_REVOKED"
)

// APIClientController manages scoped API clients and dual-key rotation (SEC-03).
type APIClientController struct {
	service *application.APIClientService
}

func NewAPIClientController(service *application.APIClientService) *APIClientController {
	return &APIClientController{service: service}
}

type apiClientResponse struct {
	ID                    string   `json:"id"`
	Name                  string   `json:"name"`
	Active                bool     `json:"active"`
	KeyPrefix             string   `json:"key_prefix"`
	SecondaryKeyPrefix    *string  `json:"secondary_key_prefix"`
	SecondaryKeyExpiresAt *string  `json:"secondary_key_expires_at"`
	ProductCodes          []string `json:"product_codes"`
	RateLimitPerMin       *int     `json:"rate_limit_per_min"`
	RateLimitBurst        *int     `json:"rate_limit_burst"`
	CreatedAt             string   `json:"created_at"`
	UpdatedAt             string   `json:"updated_at"`
	RevokedAt             *string  `json:"revoked_at"`
}

type apiClientIssuedResponse struct {
	apiClientResponse
	APIKey string `json:"api_key"`
}

func toAPIClientResponse(c domain.APIClient) apiClientResponse {
	var secExp, revokedAt *string
	if c.SecondaryKeyExpiresAt != nil {
		s := c.SecondaryKeyExpiresAt.UTC().Format(time.RFC3339)
		secExp = &s
	}
	if c.RevokedAt != nil {
		s := c.RevokedAt.UTC().Format(time.RFC3339)
		revokedAt = &s
	}
	products := append([]string{}, c.AllowedProducts...)
	if products == nil {
		products = []string{}
	}
	return apiClientResponse{
		ID:                    c.ID,
		Name:                  c.Name,
		Active:                c.Active,
		KeyPrefix:             c.PrimaryKeyPrefix,
		SecondaryKeyPrefix:    nonEmpty(c.SecondaryKeyPrefix),
		SecondaryKeyExpiresAt: secExp,
		ProductCodes:          products,
		RateLimitPerMin:       c.RateLimitPerMin,
		RateLimitBurst:        c.RateLimitBurst,
		CreatedAt:             c.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:             c.UpdatedAt.UTC().Format(time.RFC3339),
		RevokedAt:             revokedAt,
	}
}

// Index lists API clients: ?page=1&per_page=20&active=true
func (c *APIClientController) Index(ctx http.Context) http.Response {
	var details []responses.Detail
	filter := application.APIClientListFilter{}
	var ok bool
	if filter.Page, ok = queryInt(ctx, "page", 1); !ok || filter.Page > application.MaxPage {
		details = append(details, responses.Detail{Field: "page", Issue: "must_be_between_1_and_10000"})
	}
	if filter.PerPage, ok = queryInt(ctx, "per_page", application.DefaultPerPage); !ok || filter.PerPage > application.MaxPerPage {
		details = append(details, responses.Detail{Field: "per_page", Issue: "must_be_between_1_and_100"})
	}
	if raw := ctx.Request().Query("active"); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			details = append(details, responses.Detail{Field: "active", Issue: "must_be_boolean"})
		} else {
			filter.Active = &b
		}
	}
	if len(details) > 0 {
		return responses.ValidationError(ctx, "invalid query parameters", details...)
	}

	page, err := c.service.List(ctx.Context(), filter)
	if err != nil {
		logging.Default().Error(ctx.Context(), "api_clients: list failed", err)
		return responses.Internal(ctx)
	}
	data := make([]apiClientResponse, 0, len(page.Items))
	for _, item := range page.Items {
		data = append(data, toAPIClientResponse(item))
	}
	return ctx.Response().Json(http.StatusOK, http.Json{
		"data": data,
		"meta": http.Json{"page": page.Page, "per_page": page.PerPage, "total": page.Total},
	})
}

// Store provisions a scoped API client and returns its raw api_key exactly once.
func (c *APIClientController) Store(ctx http.Context) http.Response {
	body, resp := bindObject(ctx, map[string]bool{
		"name": true, "product_codes": true, "rate_limit_per_min": true, "rate_limit_burst": true,
	})
	if resp != nil {
		return resp
	}
	var details []responses.Detail
	name, _ := stringField(body, "name", &details)
	products, _ := stringSliceField(body, "product_codes", &details)
	perMin := intField(body, "rate_limit_per_min", &details)
	burst := intField(body, "rate_limit_burst", &details)
	if len(details) > 0 {
		return responses.ValidationError(ctx, "invalid api client", details...)
	}

	issued, err := c.service.Create(ctx.Context(), actorID(ctx), application.CreateAPIClientInput{
		Name:            name,
		ProductCodes:    products,
		RateLimitPerMin: perMin,
		RateLimitBurst:  burst,
	})
	if err != nil {
		return c.serviceError(ctx, "create", err)
	}
	ctx.Response().Header("Cache-Control", "no-store")
	ctx.Response().Header("Location", "/api/v1/api-clients/"+issued.Client.ID)
	return ctx.Response().Json(http.StatusCreated, apiClientIssuedResponse{
		apiClientResponse: toAPIClientResponse(issued.Client),
		APIKey:            issued.RawKey,
	})
}

// Show returns one API client's metadata (never key material).
func (c *APIClientController) Show(ctx http.Context) http.Response {
	client, err := c.service.Get(ctx.Context(), ctx.Request().Route("client_id"))
	if err != nil {
		return c.serviceError(ctx, "show", err)
	}
	return ctx.Response().Json(http.StatusOK, toAPIClientResponse(client))
}

// ReplaceProducts updates the client's allowed product whitelist.
func (c *APIClientController) ReplaceProducts(ctx http.Context) http.Response {
	body, resp := bindObject(ctx, map[string]bool{"product_codes": true})
	if resp != nil {
		return resp
	}
	var details []responses.Detail
	products, present := stringSliceField(body, "product_codes", &details)
	if !present && len(details) == 0 {
		details = append(details, responses.Detail{Field: "product_codes", Issue: "required"})
	}
	if len(details) > 0 {
		return responses.ValidationError(ctx, "invalid product scope", details...)
	}

	updated, err := c.service.ReplaceProducts(ctx.Context(), actorID(ctx), ctx.Request().Route("client_id"), products)
	if err != nil {
		return c.serviceError(ctx, "replace_products", err)
	}
	return ctx.Response().Json(http.StatusOK, toAPIClientResponse(updated))
}

// RotateKey rotates the client's key with an optional grace period for zero-downtime migration.
func (c *APIClientController) RotateKey(ctx http.Context) http.Response {
	grace := domain.DefaultRotationGrace
	if ctx.Request().Origin().Body != nil {
		var body map[string]any
		if err := ctx.Request().Bind(&body); err == nil && body != nil {
			var details []responses.Detail
			for k := range body {
				if k != "grace_period_seconds" {
					details = append(details, responses.Detail{Field: k, Issue: "not_allowed"})
				}
			}
			if sec := intField(body, "grace_period_seconds", &details); sec != nil {
				grace = time.Duration(*sec) * time.Second
			}
			if len(details) > 0 {
				return responses.ValidationError(ctx, "invalid rotation request", details...)
			}
		}
	}

	issued, err := c.service.RotateKey(ctx.Context(), actorID(ctx), ctx.Request().Route("client_id"), grace)
	if err != nil {
		return c.serviceError(ctx, "rotate_key", err)
	}
	ctx.Response().Header("Cache-Control", "no-store")
	return ctx.Response().Json(http.StatusOK, apiClientIssuedResponse{
		apiClientResponse: toAPIClientResponse(issued.Client),
		APIKey:            issued.RawKey,
	})
}

// Revoke disables the API client and invalidates all of its keys immediately.
func (c *APIClientController) Revoke(ctx http.Context) http.Response {
	revoked, err := c.service.Revoke(ctx.Context(), actorID(ctx), ctx.Request().Route("client_id"))
	if err != nil {
		return c.serviceError(ctx, "revoke", err)
	}
	return ctx.Response().Json(http.StatusOK, toAPIClientResponse(revoked))
}

func (c *APIClientController) serviceError(ctx http.Context, op string, err error) http.Response {
	var verr *domain.ValidationError
	switch {
	case errors.As(err, &verr):
		details := make([]responses.Detail, 0, len(verr.Fields))
		for _, f := range verr.Fields {
			details = append(details, responses.Detail{Field: f.Field, Issue: f.Issue, Message: f.Message})
		}
		return responses.ValidationError(ctx, "invalid api client request", details...)
	case errors.Is(err, application.ErrAPIClientNotFound):
		return responses.NotFound(ctx, codeAPIClientNotFound, "api client not found")
	case errors.Is(err, application.ErrAPIClientRevoked):
		return responses.Conflict(ctx, codeAPIClientRevoked, "api client has been revoked")
	default:
		logging.Default().Error(ctx.Context(), "api_clients: "+op+" failed", err)
		return responses.Internal(ctx)
	}
}
