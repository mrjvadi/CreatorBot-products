package service

import (
	"context"
	"strings"

	"github.com/mrjvadi/products/shop-support/internal/domain"
	"github.com/mrjvadi/products/shop-support/internal/ports"
	"github.com/mrjvadi/products/shop-support/internal/security"
)

// CreateCategory adds a category to one instance.
func (s *Service) CreateCategory(instance, titleFA, titleEN string) (domain.Category, error) {
	if _, err := security.CleanText(titleFA+titleEN, 80); err != nil {
		return domain.Category{}, ErrInvalid
	}
	c := domain.Category{
		ID: s.Store.NextID(instance, "c"), InstanceID: instance,
		TitleFA: strings.TrimSpace(titleFA), TitleEN: strings.TrimSpace(titleEN),
	}
	s.Store.PutCategory(c)
	return c, nil
}

// Categories lists the instance's categories.
func (s *Service) Categories(instance string) []domain.Category {
	return s.Store.Categories(instance)
}

// ProductInput is owner-supplied product data (panel or bot).
type ProductInput struct {
	CategoryID string
	TitleFA    string
	TitleEN    string
	DescFA     string
	DescEN     string
	Price      int64
	Currency   string
	Stock      int // -1 unlimited; digital products count stock items instead
	Delivery   string
	Publish    bool
}

// CreateProduct validates and stores a product. Publishing respects the
// plan cap and fails closed when the plan cannot be read.
func (s *Service) CreateProduct(ctx context.Context, instance string, in ProductInput) (domain.Product, error) {
	if err := validateProduct(in); err != nil {
		return domain.Product{}, err
	}
	status := domain.StatusDraft
	if in.Publish {
		if err := s.checkPublishCap(ctx, instance); err != nil {
			return domain.Product{}, err
		}
		status = domain.StatusPublished
	}
	p := domain.Product{
		ID: s.Store.NextID(instance, "p"), InstanceID: instance, CategoryID: in.CategoryID,
		TitleFA: strings.TrimSpace(in.TitleFA), TitleEN: strings.TrimSpace(in.TitleEN),
		DescFA: in.DescFA, DescEN: in.DescEN, Price: in.Price, Currency: in.Currency,
		Stock: in.Stock, Delivery: in.Delivery, Status: status,
		Source: domain.SourceManual, CreatedAt: s.now(),
	}
	s.Store.PutProduct(p)
	if status == domain.StatusPublished {
		s.emit(ctx, ports.Event{InstanceID: instance, Type: "shop.product.published", RefID: p.ID})
	}
	return p, nil
}

func validateProduct(in ProductInput) error {
	if strings.TrimSpace(in.TitleFA) == "" && strings.TrimSpace(in.TitleEN) == "" {
		return ErrInvalid
	}
	if in.Price < 0 || in.Currency == "" || len(in.Currency) > 8 {
		return ErrInvalid
	}
	if in.Stock < -1 || in.Stock > MaxStockPerItem {
		return ErrInvalid
	}
	if in.Delivery != domain.DeliveryDigital && in.Delivery != domain.DeliveryManual {
		return ErrInvalid
	}
	if _, err := security.CleanText(in.TitleFA+in.TitleEN, 200); err != nil {
		return ErrInvalid
	}
	return nil
}

func (s *Service) checkPublishCap(ctx context.Context, instance string) error {
	plan, err := s.plan(ctx, instance)
	if err != nil {
		return err
	}
	if plan.MaxProducts >= 0 && s.Store.CountPublished(instance) >= plan.MaxProducts {
		return ErrPlanLimit
	}
	return nil
}

// PublishProduct moves a draft to published (plan cap, fail-closed).
func (s *Service) PublishProduct(ctx context.Context, instance, productID string) error {
	p, ok := s.Store.Product(instance, productID)
	if !ok {
		return ErrNotFound
	}
	if p.Status == domain.StatusPublished {
		return nil
	}
	if err := s.checkPublishCap(ctx, instance); err != nil {
		return err
	}
	p.Status = domain.StatusPublished
	s.Store.PutProduct(p)
	s.emit(ctx, ports.Event{InstanceID: instance, Type: "shop.product.published", RefID: p.ID})
	return nil
}

// ArchiveProduct hides a product from buyers.
func (s *Service) ArchiveProduct(instance, productID string) error {
	p, ok := s.Store.Product(instance, productID)
	if !ok {
		return ErrNotFound
	}
	p.Status = domain.StatusArchived
	s.Store.PutProduct(p)
	return nil
}

// Products lists products; buyers only ever see published ones.
func (s *Service) Products(instance, categoryID string, publishedOnly bool) []domain.Product {
	status := ""
	if publishedOnly {
		status = domain.StatusPublished
	}
	return s.Store.Products(instance, categoryID, status)
}

// Product returns one product of this instance (never another shop's).
func (s *Service) Product(instance, productID string) (domain.Product, error) {
	p, ok := s.Store.Product(instance, productID)
	if !ok {
		return domain.Product{}, ErrNotFound
	}
	return p, nil
}

// AddStockItems loads one-time digital payloads (codes/text) for a
// digital product. Payloads are revealed only after confirmed payment.
func (s *Service) AddStockItems(instance, productID string, payloads []string) error {
	p, ok := s.Store.Product(instance, productID)
	if !ok {
		return ErrNotFound
	}
	if p.Delivery != domain.DeliveryDigital || len(payloads) == 0 || len(payloads) > MaxStockPerItem {
		return ErrInvalid
	}
	for _, payload := range payloads {
		if _, err := security.CleanText(payload, 2000); err != nil {
			return ErrInvalid
		}
		s.Store.PutStockItem(domain.StockItem{
			ID: s.Store.NextID(instance, "s"), InstanceID: instance,
			ProductID: productID, Payload: payload,
		})
	}
	return nil
}

// EffectiveStock is what buyers see: counted stock, digital item count,
// or -1 for unlimited manual delivery.
func (s *Service) EffectiveStock(p domain.Product) int {
	if p.Delivery == domain.DeliveryDigital {
		return s.Store.AvailableStock(p.InstanceID, p.ID)
	}
	return p.Stock
}
