package sales_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// zibal plays the provider: it opens a page and says «paid» once told to.
type zibal struct{ paid atomic.Bool }

func (z *zibal) RoundTrip(q *http.Request) (*http.Response, error) {
	body := `{"result":100,"trackId":4711}`
	if strings.HasSuffix(q.URL.Path, "/verify") {
		body = `{"result":202}`
		if z.paid.Load() {
			body = `{"result":100,"amount":10000,"refNumber":"ref-1"}`
		}
	}
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

// withProviders rebuilds the rig's sales with a domain, a fake provider and
// the engine's switches as on says.
func (r *rig) withProviders(z *zibal, on *atomic.Bool) {
	r.t.Helper()
	s, err := sales.New(sales.Options{Store: r.st, Notifier: r.rec, Now: r.clock,
		Open:      func(_ context.Context, p store.Panel) (panel.Panel, error) { return r.panels[p.ID], nil },
		Rand:      func(n int) string { r.nameN++; return fmt.Sprintf("%0*d", n, r.nameN) },
		Log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		PublicURL: "https://shop.example.com", HTTP: &http.Client{Transport: z},
		Switch: func(context.Context, string) bool { return on.Load() }})
	if err != nil {
		r.t.Fatal(err)
	}
	r.s = s
}

func (r *rig) method(kind string, values map[string]string) {
	r.t.Helper()
	if _, err := r.s.Engine().SaveMethod(context.Background(), payments.MethodInput{Kind: kind, Enabled: true, Values: values}); err != nil {
		r.t.Fatal(err)
	}
}

func TestAGatewayPaymentIsOfferedOpenedAndConfirmedByAsking(t *testing.T) {
	r := newRig(t, 1)
	ctx := context.Background()
	z, on := &zibal{}, &atomic.Bool{}
	r.withProviders(z, on)
	r.method("zibal", map[string]string{"merchant": "test-merchant"})
	o, err := r.s.StartBuy(ctx, 7, r.prod.ID, r.loc.ID, "g")
	if err != nil {
		t.Fatal(err)
	}
	if offer, err := r.s.Offer(ctx, o); err != nil || offer.Has("zibal") {
		t.Fatal("offered while its switch is off", offer, err)
	}
	if _, err := r.s.Pay(ctx, o.ID, 7, "zibal"); !errors.Is(err, sales.ErrMethodOff) {
		t.Fatal("opened while its switch is off:", err)
	}
	on.Store(true)
	if offer, err := r.s.Offer(ctx, o); err != nil || !offer.Has("zibal") || !offer.WalletShort {
		t.Fatal("not offered", offer, err)
	}
	c, err := r.s.Pay(ctx, o.ID, 7, "zibal")
	if err != nil || !strings.HasSuffix(c.URL, "/start/4711") || c.Payment.Method != store.MethodGateway || c.Payment.Kind != "zibal" {
		t.Fatalf("page: %+v %v", c, err)
	}
	if _, err := r.s.CheckPayment(ctx, c.Payment.ID, 8); !errors.Is(err, sales.ErrNotYours) {
		t.Fatal("another person asked about it:", err)
	}
	if p, err := r.s.CheckPayment(ctx, c.Payment.ID, 7); err != nil || p.Status != store.PayPending || r.accounts() != 0 {
		t.Fatal("unpaid", p.Status, err)
	}
	z.paid.Store(true)
	r.now = r.now.Add(time.Minute)
	p, err := r.s.CheckPayment(ctx, c.Payment.ID, 7)
	if err != nil || p.Status != store.PayApproved || r.accounts() != 1 || r.rec.count() != 1 {
		t.Fatal("paid", p.Status, err, r.accounts(), r.rec.count())
	}
}

func TestAWalletAddressPaymentTakesAHashAndWaitsForTheAdmins(t *testing.T) {
	r := newRig(t, 1)
	ctx := context.Background()
	on := &atomic.Bool{}
	r.withProviders(&zibal{}, on)
	const address = "UQBx3k9fQzAbcdefghijklmnopqrstuvwxyzABCDEF012345"
	r.method(payments.KindTON, map[string]string{payments.FieldAddress: address})
	gb := 5
	prod, err := r.st.CreateProduct(ctx, store.ProductInput{Title: "ton", VolumeGB: &gb, Days: 30, PriceMinor: 2_000_000_000,
		Currency: "TON", Visible: true, LocationIDs: []int{r.loc.ID}})
	if err != nil {
		t.Fatal(err)
	}
	o, err := r.s.StartBuy(ctx, 7, prod.ID, r.loc.ID, "t")
	if err != nil {
		t.Fatal(err)
	}
	c, err := r.s.Pay(ctx, o.ID, 7, payments.KindTON)
	if err != nil || c.Address != address || c.Payment.Kind != payments.KindTON {
		t.Fatalf("address: %+v %v", c, err)
	}
	if _, err := r.s.SubmitHash(ctx, c.Payment.ID, 7, "no hash"); !errors.Is(err, sales.ErrBadHash) {
		t.Fatal("bad hash:", err)
	}
	hash := strings.Repeat("ab", 32)
	if _, err := r.s.SubmitHash(ctx, c.Payment.ID, 8, hash); !errors.Is(err, sales.ErrNotYours) {
		t.Fatal("another person's hash:", err)
	}
	p, err := r.s.SubmitHash(ctx, c.Payment.ID, 7, hash)
	if err != nil || p.Reference != hash || len(r.rec.receipts) != 1 || r.accounts() != 0 {
		t.Fatal(p, err, len(r.rec.receipts))
	}
	if _, _, err := r.s.Approve(ctx, p.ID, 1); err != nil || r.accounts() != 1 {
		t.Fatal(err, r.accounts())
	}
}
