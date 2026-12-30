package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

func TestLocationsAndProductsKeepTheirSetsAndRefuseUnknownIds(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	p1, _ := s.CreatePanel(ctx, input("a"))
	p2, _ := s.CreatePanel(ctx, input("b"))
	loc, err := s.CreateLocation(ctx, store.LocationInput{Label: "Germany", Visible: true, PanelIDs: []int{p2.ID, p1.ID, p1.ID}})
	if err != nil || len(loc.PanelIDs) != 2 || loc.PanelIDs[0] != p1.ID {
		t.Fatalf("%+v %v", loc, err)
	}
	if _, err := s.CreateLocation(ctx, store.LocationInput{Label: "Ghost", PanelIDs: []int{9999}}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("a location with an unknown panel: %v", err)
	}
	loc, err = s.UpdateLocation(ctx, loc.ID, store.LocationInput{Label: "Germany", Visible: false, PanelIDs: []int{p1.ID}})
	if err != nil || len(loc.PanelIDs) != 1 || loc.Visible {
		t.Fatalf("%+v %v", loc, err)
	}
	cat, _ := s.CreateCategory(ctx, store.CategoryInput{Title: "Monthly", Visible: true})
	gb := 50
	prod, err := s.CreateProduct(ctx, store.ProductInput{CategoryID: &cat.ID, Title: "50 GB", VolumeGB: &gb, Days: 30,
		PriceMinor: 1_500_000, Currency: "IRT", Visible: true, LocationIDs: []int{loc.ID}})
	if err != nil || *prod.VolumeGB != 50 || len(prod.LocationIDs) != 1 || prod.CategoryID == nil {
		t.Fatalf("%+v %v", prod, err)
	}
	unlimited, err := s.CreateProduct(ctx, store.ProductInput{Title: "Unlimited", Days: 30, PriceMinor: 5, Currency: "USD"})
	if err != nil || unlimited.VolumeGB != nil || unlimited.LocationIDs == nil {
		t.Fatalf("%+v %v", unlimited, err)
	}
	if _, err := s.CreateProduct(ctx, store.ProductInput{Title: "Bad", Days: 0, PriceMinor: 1, Currency: "USD"}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("a zero-day product: %v", err)
	}
	if _, err := s.CreateProduct(ctx, store.ProductInput{Title: "Bad", Days: 1, PriceMinor: -1, Currency: "USD"}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("a negative price: %v", err)
	}
	if _, err := s.CreateProduct(ctx, store.ProductInput{Title: "Bad", Days: 1, PriceMinor: 1, Currency: "USD", LocationIDs: []int{9999}}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("a product in an unknown location: %v", err)
	}
	if _, err := s.UpdateProduct(ctx, 9999, store.ProductInput{Title: "x", Days: 1, Currency: "USD"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("update of nothing: %v", err)
	}
	// deleting a category keeps the product, uncategorised
	if err := s.DeleteCategory(ctx, cat.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Product(ctx, prod.ID); got.CategoryID != nil {
		t.Fatalf("the product still points at a deleted category: %+v", got)
	}
	// a panel that a location still uses cannot be deleted
	if err := s.DeletePanel(ctx, p1.ID); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("deleting a panel in use: %v", err)
	}
	if err := s.DeletePanel(ctx, p2.ID); err != nil {
		t.Fatalf("an unused panel: %v", err)
	}
	if err := s.DeleteLocation(ctx, loc.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Product(ctx, prod.ID); len(got.LocationIDs) != 0 {
		t.Fatalf("product keeps a deleted location: %+v", got)
	}
	if err := s.DeletePanel(ctx, p1.ID); err != nil {
		t.Fatalf("a panel nobody uses any more: %v", err)
	}
}
