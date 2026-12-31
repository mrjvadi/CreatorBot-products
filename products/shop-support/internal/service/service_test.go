package service_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mrjvadi/products/shop-support/internal/domain"
	"github.com/mrjvadi/products/shop-support/internal/mocks"
	"github.com/mrjvadi/products/shop-support/internal/ports"
	"github.com/mrjvadi/products/shop-support/internal/service"
	"github.com/mrjvadi/products/shop-support/internal/store"
)

func newSvc(plan ports.Plan) (*service.Service, *mocks.Bus, *mocks.PayEngine) {
	bus := &mocks.Bus{Plan: plan}
	pay := &mocks.PayEngine{}
	svc := service.New(store.NewMemory(), bus, mocks.PlanProvider{Bus: bus}, pay, mocks.Extractor{})
	return svc, bus, pay
}

func paidPlan() ports.Plan {
	return ports.Plan{Tier: "pro", MaxProducts: 500, MaxOrdersMonth: -1, Active: true}
}

func seedDigital(t *testing.T, svc *service.Service, inst string) domain.Product {
	t.Helper()
	p, err := svc.CreateProduct(context.Background(), inst, service.ProductInput{
		TitleFA: "اشتراک نمونه", TitleEN: "Sample plan", Price: 1000, Currency: "IRT",
		Stock: -1, Delivery: domain.DeliveryDigital, Publish: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AddStockItems(inst, p.ID, []string{"CODE-1", "CODE-2"}); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestOrderFlowIdempotentAndDeliversOnce(t *testing.T) {
	svc, bus, pay := newSvc(paidPlan())
	ctx := context.Background()
	p := seedDigital(t, svc, "shop-a")
	if err := svc.AddToCart("shop-a", 42, p.ID); err != nil {
		t.Fatal(err)
	}
	order, _, err := svc.ConfirmOrder(ctx, "shop-a", 42, "nonce-1")
	if err != nil {
		t.Fatal(err)
	}
	// Double confirm with the same key: same order, payment opened once.
	again, _, err := svc.ConfirmOrder(ctx, "shop-a", 42, "nonce-1")
	if err != nil || again.ID != order.ID {
		t.Fatalf("idempotency broken: %+v %v", again, err)
	}
	if len(pay.Opened) != 1 {
		t.Fatalf("payment opened %d times, want 1", len(pay.Opened))
	}
	// Not paid yet: kit/payments has not confirmed.
	if _, paid, _ := svc.CheckPayment(ctx, "shop-a", order.ID, 42); paid {
		t.Fatal("order marked paid before kit confirmation")
	}
	pay.MarkPaid(order.PayRef)
	paidOrder, paid, err := svc.CheckPayment(ctx, "shop-a", order.ID, 42)
	if err != nil || !paid || paidOrder.Status != domain.OrderDelivered {
		t.Fatalf("settle failed: %+v %v %v", paidOrder, paid, err)
	}
	if len(paidOrder.DeliveredItems) != 1 {
		t.Fatalf("digital delivery missing: %+v", paidOrder.DeliveredItems)
	}
	// Settling again must not double-count CRM or re-deliver.
	if _, _, err := svc.CheckPayment(ctx, "shop-a", order.ID, 42); err != nil {
		t.Fatal(err)
	}
	buyer, _ := svc.Store.Buyer("shop-a", 42)
	if buyer.OrdersCount != 1 || buyer.TotalSpent != 1000 {
		t.Fatalf("CRM double counted: %+v", buyer)
	}
	// CRM events published on the bus.
	var types []string
	for _, ev := range bus.Events {
		types = append(types, ev.Type)
	}
	for _, want := range []string{"shop.order.created", "shop.order.paid", "shop.buyer.first_purchase", "shop.order.delivered"} {
		found := false
		for _, got := range types {
			if got == want {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing CRM event %s in %v", want, types)
		}
	}
}

func TestInstanceIsolation(t *testing.T) {
	svc, _, pay := newSvc(paidPlan())
	ctx := context.Background()
	pa := seedDigital(t, svc, "shop-a")
	seedDigital(t, svc, "shop-b")

	// Shop B cannot see, cart or buy shop A's product.
	if _, err := svc.Product("shop-b", pa.ID); !errors.Is(err, service.ErrNotFound) {
		// ids are per-instance sequences; same id may exist in B as its
		// own product — that is fine, it must be B's, not A's.
		if prod, _ := svc.Product("shop-b", pa.ID); prod.InstanceID != "shop-b" {
			t.Fatalf("cross-instance product leak: %+v", prod)
		}
	}
	if got := svc.Products("shop-a", "", true); len(got) != 1 || got[0].InstanceID != "shop-a" {
		t.Fatalf("shop-a products wrong: %+v", got)
	}
	// Buyer in A orders; B cannot read or settle A's order.
	_ = svc.AddToCart("shop-a", 7, pa.ID)
	order, _, err := svc.ConfirmOrder(ctx, "shop-a", 7, "k1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Order("shop-b", order.ID, 0); err == nil {
		if o, _ := svc.Order("shop-b", order.ID, 0); o.InstanceID == "shop-a" {
			t.Fatal("cross-instance order leak")
		}
	}
	pay.MarkPaid(order.PayRef)
	if _, _, err := svc.CheckPayment(ctx, "shop-b", order.ID, 7); err == nil {
		if o, _ := svc.Order("shop-a", order.ID, 7); o.Status == domain.OrderDelivered {
			t.Fatal("shop B settled shop A's order")
		}
	}
	// Tickets and buyers are isolated too.
	tk, err := svc.OpenTicket(ctx, "shop-a", 7, "سؤال", "متن", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Ticket("shop-b", tk.ID, 0); err == nil {
		if got, _ := svc.Ticket("shop-b", tk.ID, 0); got.InstanceID == "shop-a" {
			t.Fatal("cross-instance ticket leak")
		}
	}
	if len(svc.Buyers("shop-b")) != 0 {
		t.Fatal("buyer leaked into shop B CRM")
	}
}

func TestFailClosedWhenPlanUnknown(t *testing.T) {
	svc, bus, _ := newSvc(paidPlan())
	ctx := context.Background()
	p := seedDigital(t, svc, "shop-a")
	bus.Err = errors.New("nats down")
	_ = svc.AddToCart("shop-a", 1, p.ID)
	if _, _, err := svc.ConfirmOrder(ctx, "shop-a", 1, "k"); !errors.Is(err, service.ErrPlanUnknown) {
		t.Fatalf("checkout must fail closed, got %v", err)
	}
	if _, err := svc.CreateProduct(ctx, "shop-a", service.ProductInput{
		TitleFA: "x", Price: 1, Currency: "IRT", Stock: 1,
		Delivery: domain.DeliveryManual, Publish: true,
	}); !errors.Is(err, service.ErrPlanUnknown) {
		t.Fatalf("publish must fail closed, got %v", err)
	}
}

func TestFreePlanCaps(t *testing.T) {
	svc, _, _ := newSvc(ports.Plan{Tier: "free", MaxProducts: 1, MaxOrdersMonth: 1, AdsRequired: true, Active: true})
	ctx := context.Background()
	seedDigital(t, svc, "shop-a")
	_, err := svc.CreateProduct(ctx, "shop-a", service.ProductInput{
		TitleFA: "دوم", Price: 1, Currency: "IRT", Stock: 1,
		Delivery: domain.DeliveryManual, Publish: true,
	})
	if !errors.Is(err, service.ErrPlanLimit) {
		t.Fatalf("free product cap not enforced: %v", err)
	}
}

func TestChannelImportRequiresAdminAndApproval(t *testing.T) {
	svc, _, _ := newSvc(paidPlan())
	ctx := context.Background()
	// Not admin / not owner-confirmed: forbidden.
	if err := svc.LinkChannel(ctx, "shop-a", -1001, false, true); !errors.Is(err, service.ErrForbidden) {
		t.Fatalf("link without bot admin allowed: %v", err)
	}
	if err := svc.LinkChannel(ctx, "shop-a", -1001, true, false); !errors.Is(err, service.ErrForbidden) {
		t.Fatalf("link without owner confirmation allowed: %v", err)
	}
	// Post from an unlinked channel: forbidden (no scraping others).
	if _, err := svc.IngestChannelPost(ctx, "shop-a", -9999, 1, "محصول\nتوضیح"); !errors.Is(err, service.ErrForbidden) {
		t.Fatalf("ingest from unlinked channel allowed: %v", err)
	}
	if err := svc.LinkChannel(ctx, "shop-a", -1001, true, true); err != nil {
		t.Fatal(err)
	}
	draft, err := svc.IngestChannelPost(ctx, "shop-a", -1001, 5, "کفش نمونه\nتوضیحات")
	if err != nil {
		t.Fatal(err)
	}
	if draft.Price != nil {
		t.Fatal("price was invented")
	}
	if len(svc.Products("shop-a", "", true)) != 0 {
		t.Fatal("draft auto-published")
	}
	// Duplicate update deduped.
	dup, _ := svc.IngestChannelPost(ctx, "shop-a", -1001, 5, "کفش نمونه\nتوضیحات")
	if dup.ID != draft.ID {
		t.Fatal("duplicate channel post created a second draft")
	}
	// Approval without a price is refused; owner sets it explicitly.
	if _, err := svc.ApproveDraft(ctx, "shop-a", draft.ID, nil, 3, domain.DeliveryManual); !errors.Is(err, service.ErrInvalid) {
		t.Fatalf("approved without price: %v", err)
	}
	price := int64(2000)
	prod, err := svc.ApproveDraft(ctx, "shop-a", draft.ID, &price, 3, domain.DeliveryManual)
	if err != nil || prod.Status != domain.StatusPublished || prod.Source != domain.SourceChannel {
		t.Fatalf("approve failed: %+v %v", prod, err)
	}
}

func TestTicketLifecycleAndOwnership(t *testing.T) {
	svc, bus, _ := newSvc(paidPlan())
	ctx := context.Background()
	tk, err := svc.OpenTicket(ctx, "shop-a", 9, "مشکل سفارش", "نرسیده", "")
	if err != nil {
		t.Fatal(err)
	}
	// Another buyer cannot reply to or read it.
	if _, err := svc.ReplyTicket(ctx, "shop-a", tk.ID, "buyer", 10, "منم"); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("foreign buyer replied: %v", err)
	}
	if _, err := svc.ReplyTicket(ctx, "shop-a", tk.ID, "owner", 0, "پیگیری می‌کنیم"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CloseTicket(ctx, "shop-a", tk.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.RateTicket("shop-a", tk.ID, 9, 5); err != nil {
		t.Fatal(err)
	}
	var sawOpened, sawAnswered bool
	for _, ev := range bus.Events {
		sawOpened = sawOpened || ev.Type == "shop.ticket.opened"
		sawAnswered = sawAnswered || ev.Type == "shop.ticket.answered"
	}
	if !sawOpened || !sawAnswered {
		t.Fatal("ticket CRM events missing")
	}
}

func TestCancelReleasesStock(t *testing.T) {
	svc, _, _ := newSvc(paidPlan())
	ctx := context.Background()
	p, err := svc.CreateProduct(ctx, "shop-a", service.ProductInput{
		TitleFA: "فیزیکی", Price: 500, Currency: "IRT", Stock: 1,
		Delivery: domain.DeliveryManual, Publish: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = svc.AddToCart("shop-a", 3, p.ID)
	order, _, err := svc.ConfirmOrder(ctx, "shop-a", 3, "k")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.Product("shop-a", p.ID); got.Stock != 0 {
		t.Fatalf("stock not reserved: %d", got.Stock)
	}
	if err := svc.CancelOrder(ctx, "shop-a", order.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.Product("shop-a", p.ID); got.Stock != 1 {
		t.Fatalf("stock not released: %d", got.Stock)
	}
}
