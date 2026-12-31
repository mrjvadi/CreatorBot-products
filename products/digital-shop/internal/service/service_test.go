package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/mrjvadi/products/digital-shop/internal/domain"
	"github.com/mrjvadi/products/digital-shop/internal/fakes"
	"github.com/mrjvadi/products/digital-shop/internal/ports"
	"github.com/mrjvadi/products/digital-shop/internal/service"
	"github.com/mrjvadi/products/digital-shop/internal/store"
)

type env struct {
	svc *service.Service
	st  *store.Memory
	pay *fakes.FakePayments
	sup *fakes.MockSupplier
	bus *fakes.FakeBus
	now time.Time
}

func newEnv() *env {
	e := &env{st: store.NewMemory(), pay: fakes.NewFakePayments(),
		sup: fakes.NewMockSupplier(), bus: &fakes.FakeBus{}, now: time.Now()}
	e.st.PutInstance(domain.Instance{ID: "shop-a", OwnerID: 1, Plan: domain.PlanPaid})
	e.st.PutInstance(domain.Instance{ID: "shop-b", OwnerID: 2, Plan: domain.PlanFree})
	// Local sample only: owner-confirmed sample prices so the flow can be
	// tested. Real sale needs a real supplier price per SKU.
	for _, inst := range []string{"shop-a", "shop-b"} {
		for _, l := range e.st.Listings(inst) {
			sku, _ := domain.SKUByID(l.SKUID)
			l.PriceVerified = true
			l.Enabled = sku.Category == domain.CatStars || sku.Category == domain.CatPremium
			_ = e.st.SaveListing(l)
		}
	}

	e.svc = service.New(service.Config{
		Store: e.st, Payments: e.pay, Supplier: e.sup, Bus: e.bus,
		BotPay: fakes.FakeBotPay{Paid: true},
		Now:    func() time.Time { return e.now },
	})
	return e
}

// buy runs quote -> order -> open payment, returns the order.
func (e *env) buy(t *testing.T, instance string, buyer int64, sku, recipient, idem string) domain.Order {
	t.Helper()
	q, err := e.svc.Quote(instance, buyer, sku, recipient)
	if err != nil {
		t.Fatalf("quote: %v", err)
	}
	o, err := e.svc.CreateOrder(instance, buyer, q.ID, idem)
	if err != nil {
		t.Fatalf("order: %v", err)
	}
	if _, err := e.svc.OpenPayment(context.Background(), instance, o.ID, buyer, "ton"); err != nil {
		t.Fatalf("open payment: %v", err)
	}
	return o
}

func TestHappyPathDeliveryOnlyAfterPayment(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	o := e.buy(t, "shop-a", 99, "stars-100", "@alice", "k1")

	// Fail-closed: unpaid -> no delivery, supplier never called.
	got, err := e.svc.ConfirmPaymentAndDeliver(ctx, "shop-a", o.ID, 99)
	if err != nil || got.State != domain.StateAwaitingPayment {
		t.Fatalf("unpaid must stay awaiting_payment, got %v %v", got.State, err)
	}
	if len(e.sup.Placed) != 0 {
		t.Fatal("supplier called before payment confirmed")
	}

	e.pay.MarkPaid("shop-a", o.ID)
	got, err = e.svc.ConfirmPaymentAndDeliver(ctx, "shop-a", o.ID, 99)
	if err != nil || got.State != domain.StateDelivered {
		t.Fatalf("want delivered, got %v %v", got.State, err)
	}
	// Idempotent replay: no second placement.
	got, _ = e.svc.ConfirmPaymentAndDeliver(ctx, "shop-a", o.ID, 99)
	if got.State != domain.StateDelivered || e.sup.Placed[o.ID] != 1 {
		t.Fatalf("replay must not re-place: state=%v placed=%d", got.State, e.sup.Placed[o.ID])
	}
}

func TestOrderIdempotencyKey(t *testing.T) {
	e := newEnv()
	o1 := e.buy(t, "shop-a", 99, "stars-50", "@alice", "same-key")
	q, _ := e.svc.Quote("shop-a", 99, "stars-50", "@alice")
	o2, err := e.svc.CreateOrder("shop-a", 99, q.ID, "same-key")
	if err != nil || o2.ID != o1.ID {
		t.Fatalf("same idempotency key must return same order: %v %v", o1.ID, o2.ID)
	}
}

func TestSupplierRejectRefundsOnce(t *testing.T) {
	e := newEnv()
	e.sup.Mode = "reject"
	ctx := context.Background()
	o := e.buy(t, "shop-a", 99, "premium-3m", "@alice", "k2")
	e.pay.MarkPaid("shop-a", o.ID)
	got, _ := e.svc.ConfirmPaymentAndDeliver(ctx, "shop-a", o.ID, 99)
	if got.State != domain.StateFailedRefunded {
		t.Fatalf("want failed_refunded, got %v", got.State)
	}
	if e.pay.Refunded["shop-a/"+o.ID] != 1 {
		t.Fatalf("refund must happen exactly once, got %d", e.pay.Refunded["shop-a/"+o.ID])
	}
	// Replay does not refund again.
	_, _ = e.svc.ConfirmPaymentAndDeliver(ctx, "shop-a", o.ID, 99)
	if e.pay.Refunded["shop-a/"+o.ID] != 1 {
		t.Fatal("double refund on replay")
	}
}

func TestUncertainThenDeliveredViaStatus(t *testing.T) {
	e := newEnv()
	e.sup.Mode = "uncertain-delivered"
	ctx := context.Background()
	o := e.buy(t, "shop-a", 99, "stars-250", "@alice", "k3")
	e.pay.MarkPaid("shop-a", o.ID)
	got, _ := e.svc.ConfirmPaymentAndDeliver(ctx, "shop-a", o.ID, 99)
	if got.State != domain.StateUncertain {
		t.Fatalf("want uncertain, got %v", got.State)
	}
	got, _ = e.svc.ResolveUncertain(ctx, "shop-a", o.ID)
	if got.State != domain.StateDelivered {
		t.Fatalf("status poll must deliver, got %v", got.State)
	}
	if e.sup.Placed[o.ID] != 1 {
		t.Fatal("uncertain order must never be re-placed")
	}
}

func TestUncertainDeadlineRefunds(t *testing.T) {
	e := newEnv()
	e.sup.Mode = "uncertain-pending"
	ctx := context.Background()
	o := e.buy(t, "shop-a", 99, "stars-250", "@alice", "k4")
	e.pay.MarkPaid("shop-a", o.ID)
	_, _ = e.svc.ConfirmPaymentAndDeliver(ctx, "shop-a", o.ID, 99)
	e.now = e.now.Add(16 * time.Minute) // past 15m deadline
	// UpdatedAt uses wall clock in store; simulate by resolving repeatedly
	// is not enough, so move deadline via a fresh service with tiny TTL.
	svc2 := service.New(service.Config{
		Store: e.st, Payments: e.pay, Supplier: e.sup, Bus: e.bus,
		Now:               func() time.Time { return time.Now().Add(time.Hour) },
		UncertainDeadline: time.Minute,
	})
	got, _ := svc2.ResolveUncertain(ctx, "shop-a", o.ID)
	if got.State != domain.StateFailedRefunded {
		t.Fatalf("deadline must refund, got %v", got.State)
	}
}

func TestQuoteExpiryAndCaps(t *testing.T) {
	e := newEnv()
	q, err := e.svc.Quote("shop-a", 99, "stars-50", "@alice")
	if err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(2 * time.Minute) // past 90s quote TTL
	if _, err := e.svc.CreateOrder("shop-a", 99, q.ID, "late"); err != domain.ErrQuoteExpired {
		t.Fatalf("want quote expired, got %v", err)
	}
	// Free plan hard cap: premium-12m (14 TON) exceeds 5 TON free cap.
	if _, err := e.svc.Quote("shop-b", 99, "premium-12m", "@alice"); err != domain.ErrCapExceeded {
		t.Fatalf("free cap must block, got %v", err)
	}
	// Disabled-by-default category cannot be quoted.
	if _, err := e.svc.Quote("shop-a", 99, "gift-10", ""); err != domain.ErrSKUUnavailable {
		t.Fatalf("gift off by default, got %v", err)
	}
	// Bad recipient shape fails closed.
	if _, err := e.svc.Quote("shop-a", 99, "stars-50", "alice"); err == nil {
		t.Fatal("recipient without @ must fail")
	}
}

func TestGiftCodeDeliverySecret(t *testing.T) {
	e := newEnv()
	// Owner enables gift cards.
	l, _ := e.st.Listing("shop-a", "gift-10")
	l.Enabled = true
	_ = e.st.SaveListing(l)
	ctx := context.Background()
	o := e.buy(t, "shop-a", 99, "gift-10", "", "k5")
	e.pay.MarkPaid("shop-a", o.ID)
	got, _ := e.svc.ConfirmPaymentAndDeliver(ctx, "shop-a", o.ID, 99)
	if got.State != domain.StateDelivered || got.DeliverySecret == "" {
		t.Fatalf("gift code must be delivered, got %v", got.State)
	}
	// Bus events carry no secret.
	for _, ev := range e.bus.Events {
		for _, v := range ev.Data {
			if v == got.DeliverySecret {
				t.Fatal("secret leaked into bus event")
			}
		}
	}
	_ = ports.SubjectOrderDelivered
}

// TestInstanceIsolation: two shops, same buyer, same SKU — nothing crosses.
func TestInstanceIsolation(t *testing.T) {
	e := newEnv()
	ctx := context.Background()
	oa := e.buy(t, "shop-a", 99, "stars-100", "@alice", "iso-1")
	ob := e.buy(t, "shop-b", 99, "stars-100", "@alice", "iso-1") // same idem key, other instance
	if oa.ID == ob.ID {
		t.Fatal("instances must not share orders")
	}
	// Cross-instance reads are "not found".
	if _, ok := e.svc.OrderForBuyer("shop-b", oa.ID, 99); ok {
		t.Fatal("shop-b can see shop-a order")
	}
	if _, err := e.svc.ConfirmPaymentAndDeliver(ctx, "shop-b", oa.ID, 99); err != domain.ErrNotFound {
		t.Fatalf("cross-instance deliver must fail, got %v", err)
	}
	// Paying in A does not deliver in B.
	e.pay.MarkPaid("shop-a", oa.ID)
	gotA, _ := e.svc.ConfirmPaymentAndDeliver(ctx, "shop-a", oa.ID, 99)
	gotB, _ := e.svc.ConfirmPaymentAndDeliver(ctx, "shop-b", ob.ID, 99)
	if gotA.State != domain.StateDelivered || gotB.State != domain.StateAwaitingPayment {
		t.Fatalf("isolation broken: A=%v B=%v", gotA.State, gotB.State)
	}
	// Price change in A does not affect B's shelf.
	la, _ := e.st.Listing("shop-a", "stars-100")
	la.Price = domain.TON(123)
	_ = e.st.SaveListing(la)
	lb, _ := e.st.Listing("shop-b", "stars-100")
	if lb.Price.Minor == 123 {
		t.Fatal("listing change leaked across instances")
	}
	// Buyer order lists are per-instance.
	if len(e.svc.BuyerOrders("shop-a", 99)) != 1 || len(e.svc.BuyerOrders("shop-b", 99)) != 1 {
		t.Fatal("buyer orders must be instance-scoped")
	}
	// Another buyer cannot touch the order (forged callback path).
	if _, err := e.svc.ConfirmPaymentAndDeliver(ctx, "shop-a", oa.ID, 777); err != domain.ErrNotFound {
		t.Fatalf("other buyer must get not-found, got %v", err)
	}
}

func TestPlaceholderPriceNotSellable(t *testing.T) {
	e := newEnv()
	// Un-verify one SKU: catalog and quote must both refuse it.
	l, _ := e.st.Listing("shop-a", "stars-50")
	l.PriceVerified = false
	l.Enabled = true
	_ = e.st.SaveListing(l)
	if _, err := e.svc.Quote("shop-a", 99, "stars-50", "@alice"); err != domain.ErrSKUUnavailable {
		t.Fatalf("placeholder price quote err = %v, want ErrSKUUnavailable", err)
	}
	for _, item := range e.svc.Catalog("shop-a", domain.CatStars) {
		if item.SKU.ID == "stars-50" {
			t.Fatal("placeholder SKU shown in sellable catalog")
		}
	}
}

func TestRefundFailureManualReviewThenRetry(t *testing.T) {
	e := newEnv()
	e.sup.Mode = "reject"
	e.pay.RefundErr = context.DeadlineExceeded
	ctx := context.Background()
	o := e.buy(t, "shop-a", 99, "stars-50", "@alice", "k-refund-fail")
	e.pay.MarkPaid("shop-a", o.ID)
	got, _ := e.svc.ConfirmPaymentAndDeliver(ctx, "shop-a", o.ID, 99)
	if got.State != domain.StateManualReview {
		t.Fatalf("failed refund must not close as refunded, got %v", got.State)
	}
	e.pay.RefundErr = nil
	got, err := e.svc.RetryRefund(ctx, "shop-a", o.ID)
	if err != nil || got.State != domain.StateFailedRefunded {
		t.Fatalf("retry refund: state=%v err=%v", got.State, err)
	}
	if e.pay.Refunded["shop-a/"+o.ID] != 1 {
		t.Fatal("refund must take effect exactly once")
	}
}
