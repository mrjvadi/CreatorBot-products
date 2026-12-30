package store_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/paymsg"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/store/storetest"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

func moneyStore(t *testing.T) *store.Store {
	t.Helper()
	s := open(t, testdb.New(t), "inst_M")
	for _, u := range []int64{7, 8} {
		if _, _, err := s.EnsureUser(context.Background(), u, "u"); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func topup(t *testing.T, s *store.Store, user, amount int64) {
	t.Helper()
	if _, _, err := s.AdjustWallet(context.Background(), user, "IRT", amount, 1, "seed"); err != nil {
		t.Fatal(err)
	}
}

func buyOrder(t *testing.T, s *store.Store, user int64, key string, amount int64) store.Order {
	t.Helper()
	o, _, err := s.CreateOrder(context.Background(), store.NewOrder{User: user, Kind: store.KindBuy, Key: key, Amount: amount, Currency: "IRT"})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// V2: the same key returns the same order; another user's key is refused.
func TestTheSameIdempotencyKeyReturnsTheSameOrder(t *testing.T) {
	ctx := context.Background()
	s := moneyStore(t)
	a, created, err := s.CreateOrder(ctx, store.NewOrder{User: 7, Kind: store.KindBuy, Key: "k1", Amount: 100, Currency: "IRT"})
	if err != nil || !created {
		t.Fatal(a, created, err)
	}
	b, created, err := s.CreateOrder(ctx, store.NewOrder{User: 7, Kind: store.KindBuy, Key: "k1", Amount: 100, Currency: "IRT"})
	if err != nil || created || b.ID != a.ID {
		t.Fatalf("second: %+v created=%v err=%v", b, created, err)
	}
	if _, _, err := s.CreateOrder(ctx, store.NewOrder{User: 8, Kind: store.KindBuy, Key: "k1", Amount: 100, Currency: "IRT"}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("another user's reuse: %v", err)
	}
}

// V2 at the service: one order makes one service however often it is recorded.
func TestOneOrderRecordsAtMostOneService(t *testing.T) {
	ctx := context.Background()
	s := moneyStore(t)
	p, _ := s.CreatePanel(ctx, input("a"))
	o := buyOrder(t, s, 7, "k", 0)
	mk := func(name string) (store.Service, bool, error) {
		return s.CreateService(ctx, store.NewService{UserID: 7, ProductTitle: "x", Currency: "IRT", PanelID: p.ID,
			Username: name, Status: store.SvcActive, OrderID: o.ID})
	}
	a, created, err := mk("vpn_aaa111")
	if err != nil || !created {
		t.Fatal(err)
	}
	b, created, err := mk("vpn_bbb222")
	if err != nil || created || b.ID != a.ID || b.Username != "vpn_aaa111" {
		t.Fatalf("second: %+v created=%v err=%v", b, created, err)
	}
}

// V4: 20 racing attempts to pay one order, and 20 orders against a balance
// that covers 5 — never a double charge, never a negative balance.
func TestWalletPaymentsNeverDoubleChargeOrOverdraw(t *testing.T) {
	ctx := context.Background()
	s := moneyStore(t)
	topup(t, s, 7, 500)
	one := buyOrder(t, s, 7, "same", 100)
	var wg sync.WaitGroup
	var ok, conflict atomic.Int32
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			switch _, _, err := storetest.PayWithWallet(ctx, s, one.ID, 7); {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, store.ErrConflict):
				conflict.Add(1)
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 1 || conflict.Load() != 19 {
		t.Fatalf("one order paid: ok=%d conflict=%d", ok.Load(), conflict.Load())
	}
	var okN, poor atomic.Int32
	for i := range 20 {
		o := buyOrder(t, s, 7, "o"+string(rune('a'+i)), 100)
		wg.Add(1)
		go func() {
			defer wg.Done()
			switch _, _, err := storetest.PayWithWallet(ctx, s, o.ID, 7); {
			case err == nil:
				okN.Add(1)
			case errors.Is(err, store.ErrInsufficient):
				poor.Add(1)
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	bal, sum, err := s.WalletTotals(ctx, 7, "IRT")
	if err != nil || bal != 0 || sum != 0 || okN.Load() != 4 || poor.Load() != 16 {
		t.Fatalf("balance=%d ledger=%d ok=%d poor=%d err=%v", bal, sum, okN.Load(), poor.Load(), err)
	}
}

func TestACardTopUpNeedsAReceiptTheSamePhotoPaysOnceAndAnAdminDecidesOnce(t *testing.T) {
	ctx := context.Background()
	s := moneyStore(t)
	mk := func(user int64, key string) store.Payment {
		o, _, err := s.CreateOrder(ctx, store.NewOrder{User: user, Kind: store.KindTopup, Key: key, Amount: 1000, Currency: "IRT"})
		if err != nil {
			t.Fatal(err)
		}
		p, err := storetest.OpenPayment(ctx, s, o.ID, user)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p1 := mk(7, "t1")
	if again, _ := storetest.OpenPayment(ctx, s, p1.OrderID, 7); again.ID != p1.ID {
		t.Fatal("a second open made a second payment")
	}
	if _, _, err := storetest.Approve(ctx, s, p1.ID, 1); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("approved with no receipt: %v", err)
	}
	if _, err := storetest.SubmitReceipt(ctx, s, p1.ID, 8, "F1", "U1", "photo"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("someone else's receipt: %v", err)
	}
	if _, err := storetest.SubmitReceipt(ctx, s, p1.ID, 7, "F1", "U1", "photo"); err != nil {
		t.Fatal(err)
	}
	p2 := mk(8, "t2")
	if _, err := storetest.SubmitReceipt(ctx, s, p2.ID, 8, "F2", "U1", "photo"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("the same picture twice: %v", err)
	}
	got, changed, err := storetest.Approve(ctx, s, p1.ID, 1)
	if err != nil || !changed || got.Status != store.PayApproved {
		t.Fatal(got, changed, err)
	}
	if _, changed, err := storetest.Approve(ctx, s, p1.ID, 1); err != nil || changed {
		t.Fatalf("second approval: changed=%v err=%v", changed, err)
	}
	if b, _ := s.WalletBalance(ctx, 7, "IRT"); b != 1000 {
		t.Fatalf("credited %d", b)
	}
	if _, _, err := storetest.Reject(ctx, s, p1.ID, 1); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("rejected an approved payment: %v", err)
	}
	// a rejected receipt frees its picture
	if _, err := storetest.SubmitReceipt(ctx, s, p2.ID, 8, "F2", "U2", "photo"); err != nil {
		t.Fatal(err)
	}
	if _, changed, err := storetest.Reject(ctx, s, p2.ID, 1); err != nil || !changed {
		t.Fatal(changed, err)
	}
	if b, _ := s.WalletBalance(ctx, 8, "IRT"); b != 0 {
		t.Fatalf("a rejected payment credited %d", b)
	}
	list, err := s.Payments(ctx, store.PaymentFilter{OnlyReceipt: true, Status: store.PayPending})
	if err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
}

// A card payment that lands after the order was paid another way is never
// lost: the money goes to the wallet.
func TestALateCardPaymentOnAnAlreadyPaidOrderCreditsTheWallet(t *testing.T) {
	ctx := context.Background()
	s := moneyStore(t)
	topup(t, s, 7, 300)
	o := buyOrder(t, s, 7, "late", 300)
	card, err := storetest.OpenPayment(ctx, s, o.ID, 7)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storetest.SubmitReceipt(ctx, s, card.ID, 7, "F", "U", "photo"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := storetest.PayWithWallet(ctx, s, o.ID, 7); err != nil {
		t.Fatal(err)
	}
	if _, _, err := storetest.Approve(ctx, s, card.ID, 1); err != nil {
		t.Fatal(err)
	}
	if b, _ := s.WalletBalance(ctx, 7, "IRT"); b != 300 {
		t.Fatalf("balance %d, want the card money kept in the wallet", b)
	}
	bal, sum, _ := s.WalletTotals(ctx, 7, "IRT")
	if bal != sum {
		t.Fatalf("ledger %d != balance %d", sum, bal)
	}
}

// V3 (money half): a paid order is refunded in full, once.
func TestAPaidOrderIsRefundedInFullOnce(t *testing.T) {
	ctx := context.Background()
	s := moneyStore(t)
	topup(t, s, 7, 500)
	o := buyOrder(t, s, 7, "r", 500)
	if _, _, err := s.RefundOrder(ctx, o.ID, "x"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("refund of an unpaid order: %v", err)
	}
	if _, _, err := storetest.PayWithWallet(ctx, s, o.ID, 7); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		changed, bal, err := s.RefundOrder(ctx, o.ID, "panel down")
		if err != nil || bal != 500 || changed != (i == 0) {
			t.Fatalf("round %d: changed=%v bal=%d err=%v", i, changed, bal, err)
		}
	}
	got, _ := s.Order(ctx, o.ID)
	if got.Status != store.OrderRefunded {
		t.Fatal(got.Status)
	}
	if _, _, err := storetest.PayWithWallet(ctx, s, o.ID, 7); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("a refunded order was paid again: %v", err)
	}
}

// V9 (money half): the adjustment, its ledger row and its audit line are one
// thing; a missing reason or an overdraw changes nothing.
func TestAWalletAdjustmentIsAuditedAndNeedsAReason(t *testing.T) {
	ctx := context.Background()
	s := moneyStore(t)
	if _, _, err := s.AdjustWallet(ctx, 7, "IRT", 100, 1, "  "); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("no reason: %v", err)
	}
	if _, _, err := s.AdjustWallet(ctx, 99, "IRT", 100, 1, "why"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown user: %v", err)
	}
	if _, after, err := s.AdjustWallet(ctx, 7, "IRT", 250, 1, "gift"); err != nil || after != 250 {
		t.Fatal(after, err)
	}
	if _, _, err := s.AdjustWallet(ctx, 7, "IRT", -300, 1, "fix"); !errors.Is(err, store.ErrInsufficient) {
		t.Fatalf("overdraw: %v", err)
	}
	log, _ := s.AuditLog(ctx, 10)
	if len(log) != 1 || log[0].Action != "wallet.adjust" || log[0].Actor != 1 || log[0].Detail["note"] != "gift" {
		t.Fatalf("audit = %+v", log)
	}
	rows, _ := s.WalletLedger(ctx, 7, "", 0, 10)
	if len(rows) != 1 || rows[0].Actor != 1 || rows[0].Note != "gift" {
		t.Fatalf("ledger = %+v", rows)
	}
}

// V6 at the row: the sync can raise a paid limit and never shrink it.
func TestTheSyncNeverShrinksWhatWasPaidFor(t *testing.T) {
	ctx := context.Background()
	s := moneyStore(t)
	p, _ := s.CreatePanel(ctx, input("a"))
	exp := time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC)
	vol := int64(10 << 30)
	svc, _, err := s.CreateService(ctx, store.NewService{UserID: 7, ProductTitle: "x", Currency: "IRT", PanelID: p.ID,
		Username: "vpn_aaa111", Status: store.SvcActive, VolumeBytes: vol, ExpiresAt: &exp})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	less := store.SyncUpdate{Used: 5, Status: store.SvcActive, PanelVolume: 1 << 30, PanelExpiresAt: exp.Add(-48 * time.Hour)}
	if err := s.RecordSync(ctx, svc.ID, less, now); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Service(ctx, svc.ID)
	if got.VolumeBytes != vol || !got.ExpiresAt.Equal(exp) || got.UsedBytes != 5 {
		t.Fatalf("shrunk: %+v", got)
	}
	more := store.SyncUpdate{Used: 6, Status: store.SvcActive, PanelVolume: 20 << 30, PanelExpiresAt: exp.Add(48 * time.Hour)}
	if err := s.RecordSync(ctx, svc.ID, more, now); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Service(ctx, svc.ID)
	if got.VolumeBytes != 20<<30 || !got.ExpiresAt.Equal(exp.Add(48*time.Hour)) {
		t.Fatalf("not raised: %+v", got)
	}
}

func TestPaymentMessagesAreRemembered(t *testing.T) {
	ctx := context.Background()
	s := moneyStore(t)
	o, _, _ := s.CreateOrder(ctx, store.NewOrder{User: 7, Kind: store.KindTopup, Key: "m", Amount: 5, Currency: "IRT"})
	p, _ := storetest.OpenPayment(ctx, s, o.ID, 7)
	for _, m := range []paymsg.Message{{ChatID: 7, MessageID: 1, Role: paymsg.RoleUser}, {ChatID: 1, MessageID: 2, Role: paymsg.RoleAdmin, Media: true}} {
		if err := s.RecordPaymentMessage(ctx, p.ID, m); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.PaymentMessages(ctx, p.ID); err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
}
