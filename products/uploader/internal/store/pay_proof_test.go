package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/store/storetest"
)

func TestSecretsAreEncryptedAndFailClosed(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	box, _ := secretbox.New(keyHex)
	none := &secretbox.Box{}
	if err := s.PutGatewaySecret(ctx, none, "zarinpal", "MERCHANT-SECRET"); !errors.Is(err, store.ErrNoKey) {
		t.Fatalf("write without a key was not refused: %v", err)
	}
	if set, _ := s.GatewaySecretsSet(ctx); set["zarinpal"] {
		t.Fatal("a refused write left something behind")
	}
	if err := s.PutGatewaySecret(ctx, box, "zarinpal", "MERCHANT-SECRET"); err != nil {
		t.Fatal(err)
	}
	// What is on disk is not the secret.
	_, owner := dsns(t)
	conn, _ := pgx.Connect(ctx, owner)
	defer conn.Close(ctx)
	_, _ = conn.Exec(ctx, `select set_config('uploader.instance','inst_A',false)`)
	var ct []byte
	if err := conn.QueryRow(ctx, `select ciphertext from gateway_secrets where method='zarinpal'`).Scan(&ct); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(ct), "MERCHANT-SECRET") {
		t.Fatal("secret stored in plaintext")
	}
	got, err := s.GatewaySecret(ctx, box, "zarinpal")
	if err != nil || got != "MERCHANT-SECRET" {
		t.Fatalf("round trip: %q %v", got, err)
	}
	if _, err := s.GatewaySecret(ctx, none, "zarinpal"); !errors.Is(err, store.ErrNoKey) {
		t.Fatalf("read without a key: %v", err)
	}
	// A row copied into another instance does not open there (AAD).
	if _, err := conn.Exec(ctx, `select set_config('uploader.instance','inst_B',false)`); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `insert into gateway_secrets (method, ciphertext) values ('zarinpal', $1)`, ct); err != nil {
		t.Fatal(err)
	}
	sb := openSecond(t, "inst_B")
	if _, err := sb.GatewaySecret(ctx, box, "zarinpal"); err == nil {
		t.Fatal("a copied ciphertext opened under another instance")
	}
	if err := s.PutGatewaySecret(ctx, box, "paypal", "x"); err == nil {
		t.Fatal("unknown gateway accepted")
	}
}

func TestPaymentsAreIsolatedBetweenInstances(t *testing.T) {
	a := payStore(t, "inst_A")
	b := openSecond(t, "inst_B")
	ctx := context.Background()
	plan := mkPlan(t, a, 30)
	if _, err := a.GrantPlan(ctx, 7, plan.ID, 1, at); err != nil {
		t.Fatal(err)
	}
	if list, _ := b.Payments(ctx, store.PaymentFilter{}); len(list) != 0 {
		t.Fatal("B sees A's payments")
	}
	if ok, _ := b.HasEntitlement(ctx, 7, 0, at); ok {
		t.Fatal("B honours A's subscription")
	}
	if _, err := storetest.CreatePayment(ctx, b, 7, plan.ID, pay.Card, ""); err == nil {
		t.Fatal("B opened a payment on A's plan")
	}
}

func TestReceiptPhotoCreditsOnceAndMessagesAreTracked(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	plan := mkPlan(t, s, 30)
	a, _ := storetest.CreatePayment(ctx, s, 7, plan.ID, pay.Card, "")
	b, _ := storetest.CreatePayment(ctx, s, 8, plan.ID, pay.Card, "")
	got, err := storetest.SubmitReceipt(ctx, s, a.ID, 7, "FILE-A", "UNIQ", "photo")
	if err != nil || got.ReceiptFileID != "FILE-A" || got.ReceiptKind != "photo" || got.ExternalRef != "photo:"+"UNIQ" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := storetest.SubmitReceipt(ctx, s, b.ID, 8, "FILE-B", "UNIQ", "photo"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("the same picture twice: %v", err)
	}
	if _, err := storetest.SubmitReceipt(ctx, s, a.ID, 99, "X", "Y", "photo"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("someone else's payment: %v", err)
	}
	// A TON payment takes no receipt photo.
	tp, _ := storetest.CreatePayment(ctx, s, 9, plan.ID, pay.TONWal, "")
	if _, err := storetest.SubmitReceipt(ctx, s, tp.ID, 9, "X", "Z", "photo"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a photo on a ton payment: %v", err)
	}

	// Tracked messages: recorded once, listed in order, gone with the payment's tenant.
	for _, m := range []store.PaymentMessage{{ChatID: 7, MessageID: 10, Role: "user"}, {ChatID: 1, MessageID: 11, Role: "admin", Media: true}, {ChatID: 1, MessageID: 11, Role: "admin", Media: true}} {
		if err := s.RecordPaymentMessage(ctx, a.ID, m); err != nil {
			t.Fatal(err)
		}
	}
	ms, err := s.PaymentMessages(ctx, a.ID)
	if err != nil || len(ms) != 2 || ms[0].Role != "user" || !ms[1].Media {
		t.Fatalf("%+v %v", ms, err)
	}
	other := open(t, "inst_B")
	if ms, _ := other.PaymentMessages(ctx, a.ID); len(ms) != 0 {
		t.Fatalf("another instance saw this one's messages: %+v", ms)
	}
	if _, err := other.Payment(ctx, a.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another instance read this one's payment (the receipt route would stream it): %v", err)
	}
}

func TestLifetimePlanRoundTrip(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	p, err := s.CreatePlan(ctx, pay.Plan{Title: "Forever", PriceMinor: 5, Currency: pay.IRT, DurationDays: 0, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	if p.DurationDays != 0 {
		t.Fatalf("created: %+v", p)
	}
	list, _ := s.Plans(ctx, false)
	if len(list) != 1 || !list[0].Lifetime() {
		t.Fatalf("listed: %+v", list)
	}
	p.DurationDays = 30
	if q, err := s.UpdatePlan(ctx, p); err != nil || q.DurationDays != 30 || q.Lifetime() {
		t.Fatalf("back to dated: %+v %v", q, err)
	}
	if _, err := s.CreatePlan(ctx, pay.Plan{Title: "x", PriceMinor: 5, Currency: pay.IRT, DurationDays: -1}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("negative days: %v", err)
	}
}
