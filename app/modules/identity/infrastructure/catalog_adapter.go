package infrastructure

import (
	"context"
	"errors"

	catalogapp "github.com/lathief/RiskForge/app/modules/catalog/application"
	"github.com/lathief/RiskForge/app/modules/identity/application"
)

// CatalogProducts checks product existence through the catalog module's use case.
type CatalogProducts struct {
	service *catalogapp.ProductService
}

var _ application.ProductChecker = (*CatalogProducts)(nil)

func NewCatalogProducts(service *catalogapp.ProductService) *CatalogProducts {
	return &CatalogProducts{service: service}
}

func (c *CatalogProducts) Exists(ctx context.Context, productCode string) (bool, error) {
	_, err := c.service.Get(ctx, productCode)
	if errors.Is(err, catalogapp.ErrProductNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}
