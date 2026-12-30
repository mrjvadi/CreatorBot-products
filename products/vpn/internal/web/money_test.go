package web_test

import (
	"context"
	"crypto/ed25519"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"

	"github.com/mrjvadi/products/kit/tgfiles"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/store/storetest"
	"github.com/mrjvadi/products/vpn/internal/web"
)

// storeSales decides payments straight on the store (the real flows add the
// fulfilment, which the sales tests cover).
type storeSales struct{ st *store.Store }

func (s storeSales) Approve(ctx context.Context, id, by int64) (store.Payment, bool, error) {
	return storetest.Approve(ctx, s.st, id, by)
}
func (s storeSales) Reject(ctx context.Context, id, by int64) (store.Payment, bool, error) {
	return storetest.Reject(ctx, s.st, id, by)
}

type receipts map[string][]byte

func (r receipts) Download(_ context.Context, id string, _ int64) ([]byte, error) {
	if b, ok := r[id]; ok {
		return b, nil
	}
	if id == "BIG" {
		return nil, tgfiles.ErrTooLarge
	}
	return nil, errors.New("telegram said no")
}

var png = append([]byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}, make([]byte, 16)...)

// withMoney swaps the rig's handler for one with the money routes wired.
func withMoney(t *testing.T) *rig {
	t.Helper()
	r := setup(t)
	h, err := web.New(web.Options{Store: r.st, Key: r.priv.Public().(ed25519.PublicKey), Instance: inst, BotUsername: "my_vpn_bot",
		Sales: storeSales{r.st}, Receipts: receipts{"IMG": png, "DOC": []byte("%PDF-1.4 hello")},
		Now: func() time.Time { return r.now }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	r.h = h
	return r
}

func (r *rig) customer(id int64, username string) {
	r.t.Helper()
	if _, _, err := r.st.EnsureUser(context.Background(), id, username); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) cardPayment(user int64, key, fileID, uniq string) store.Payment {
	r.t.Helper()
	ctx := context.Background()
	o, _, err := r.st.CreateOrder(ctx, store.NewOrder{User: user, Kind: store.KindTopup, Key: key, Amount: 5000, Currency: "IRT"})
	if err != nil {
		r.t.Fatal(err)
	}
	p, err := storetest.OpenPayment(ctx, r.st, o.ID, user)
	if err != nil {
		r.t.Fatal(err)
	}
	if fileID != "" {
		if p, err = storetest.SubmitReceipt(ctx, r.st, p.ID, user, fileID, uniq, "photo"); err != nil {
			r.t.Fatal(err)
		}
	}
	return p
}

// V9: a wallet adjustment needs a reason, is bounded by the balance, and is
// in the audit log with the admin.
func TestAWalletAdjustmentIsAuditedAndNeedsAReasonAndThePermission(t *testing.T) {
	r := withMoney(t)
	r.customer(7, "ali")
	r.addAdmin(3, admin.Perms{Users: true}) // may look, may not touch money
	r.refused(3, "POST", "/api/users/7/wallet", map[string]any{"currency": "IRT", "delta": 100, "note": "x"}, 403, "forbidden")
	body := func(delta int64, note string) map[string]any {
		return map[string]any{"currency": "IRT", "delta": delta, "note": note}
	}
	r.refused(owner, "POST", "/api/users/7/wallet", body(100, " "), 400, "invalid")
	r.refused(owner, "POST", "/api/users/7/wallet", body(0, "why"), 400, "invalid")
	r.refused(owner, "POST", "/api/users/7/wallet", map[string]any{"currency": "irt", "delta": 5, "note": "x"}, 400, "invalid")
	r.refused(owner, "POST", "/api/users/99/wallet", body(100, "why"), 404, "not_found")
	out := r.ok(owner, "POST", "/api/users/7/wallet", body(2500, "هدیهٔ جشنواره"))
	if out["balance"].(float64) != 2500 {
		t.Fatal(out)
	}
	r.refused(owner, "POST", "/api/users/7/wallet", body(-9999, "fix"), 409, "insufficient")
	if out := r.ok(owner, "POST", "/api/users/7/wallet", body(-500, "اصلاح")); out["balance"].(float64) != 2000 {
		t.Fatal(out)
	}
	log := r.ok(owner, "GET", "/api/audit", nil)["items"].([]any)
	n := 0
	for _, e := range log {
		m := e.(map[string]any)
		if m["action"] == "wallet.adjust" && m["actor"].(float64) == float64(owner) && m["target"] == "7" {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("audit lines: %d in %v", n, log)
	}
	d := r.ok(owner, "GET", "/api/users/7", nil)
	if d["balances"].(map[string]any)["IRT"].(float64) != 2000 || len(d["ledger"].([]any)) != 2 {
		t.Fatal(d)
	}
}

func TestUsersListSearchBlockAndTheirServicesWithoutTheSubscriptionLink(t *testing.T) {
	r := withMoney(t)
	ctx := context.Background()
	for i, name := range []string{"ali", "sara", "reza"} {
		r.customer(int64(10+i), name)
	}
	list := r.ok(owner, "GET", "/api/users", nil)["items"].([]any)
	if len(list) != 3 {
		t.Fatal(list)
	}
	if got := r.ok(owner, "GET", "/api/users?q=sar", nil)["items"].([]any); len(got) != 1 || got[0].(map[string]any)["username"] != "sara" {
		t.Fatal(got)
	}
	if got := r.ok(owner, "GET", "/api/users?q=11", nil)["items"].([]any); len(got) != 1 {
		t.Fatal(got)
	}
	page := r.ok(owner, "GET", "/api/users?limit=2", nil)
	if len(page["items"].([]any)) != 2 || page["next"] == nil {
		t.Fatal(page)
	}
	rest := r.ok(owner, "GET", "/api/users?limit=2&before="+page["next"].(string), nil)["items"].([]any)
	if len(rest) != 1 {
		t.Fatal(rest)
	}
	r.refused(owner, "GET", "/api/users?before=junk", nil, 400, "invalid")
	r.ok(owner, "PUT", "/api/users/10/blocked", map[string]any{"blocked": true})
	if u, _ := r.st.User(ctx, 10); !u.Blocked {
		t.Fatal("not blocked")
	}
	r.refused(owner, "PUT", "/api/users/999/blocked", map[string]any{"blocked": true}, 404, "not_found")

	p, _ := r.st.CreatePanel(ctx, store.PanelInput{Name: "p", Kind: "manual", Enabled: true})
	if _, _, err := r.st.CreateService(ctx, store.NewService{UserID: 10, ProductTitle: "ماهانه", Currency: "IRT", PanelID: p.ID,
		Username: "vpn_abc123", Status: "active", SubURL: "https://secret.example/sub/TOPSECRET"}); err != nil {
		t.Fatal(err)
	}
	code, _, raw := r.do(owner, "GET", "/api/services?user=10", nil)
	if code != 200 || !strings.Contains(raw, "vpn_abc123") || strings.Contains(raw, "TOPSECRET") || strings.Contains(raw, "sub_url") {
		t.Fatalf("%d %s", code, raw)
	}
	if d := r.ok(owner, "GET", "/api/users/10", nil)["services"].([]any); len(d) != 1 {
		t.Fatal(d)
	}
	if s := r.ok(owner, "GET", "/api/summary", nil)["services"].(map[string]any); s["active"].(float64) != 1 {
		t.Fatal(s)
	}
}

func TestThePaymentsQueueDecisionsAndTheReceiptRoute(t *testing.T) {
	r := withMoney(t)
	r.customer(7, "ali")
	r.customer(8, "sara")
	a := r.cardPayment(7, "k1", "IMG", "U1")
	b := r.cardPayment(8, "k2", "DOC", "U2")
	_ = r.cardPayment(7, "k3", "", "") // opened, no receipt yet: not in the queue

	q := r.ok(owner, "GET", "/api/payments?receipt=1&status=pending", nil)
	items := q["items"].([]any)
	if len(items) != 2 || q["waiting"].(float64) != 2 {
		t.Fatal(q)
	}
	if got := r.ok(owner, "GET", "/api/payments?user=8", nil)["items"].([]any); len(got) != 1 {
		t.Fatal(got)
	}
	if got := r.ok(owner, "GET", "/api/orders?kind=topup&status=pending", nil)["items"].([]any); len(got) != 3 {
		t.Fatal(got)
	}

	code := items[0].(map[string]any)["code"].(string)
	if got := r.ok(owner, "GET", "/api/payments?code="+strings.ToLower(code), nil)["items"].([]any); len(got) != 1 || got[0].(map[string]any)["code"] != code {
		t.Fatalf("by code %s: %v", code, got)
	}
	if got := r.ok(owner, "GET", "/api/payments?code=nothing", nil)["items"].([]any); len(got) != 0 {
		t.Fatalf("a code of no payment found %v", got)
	}

	// the receipt: an image is shown, anything else is a download
	req := httptest.NewRequest("GET", "/api/payments/1/receipt", nil)
	req.Header.Set(panelv1.HeaderIdentity, r.sign(owner))
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("%d %v", rec.Code, rec.Header())
	}
	req = httptest.NewRequest("GET", "/api/payments/2/receipt", nil)
	req.Header.Set(panelv1.HeaderIdentity, r.sign(owner))
	rec = httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Type") != "application/octet-stream" || !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("a document was rendered: %v", rec.Header())
	}
	r.refused(owner, "GET", "/api/payments/3/receipt", nil, 404, "not_found")
	r.refused(owner, "GET", "/api/payments/99/receipt", nil, 404, "not_found")

	// decisions
	got := r.ok(owner, "POST", "/api/payments/1/approve", nil)
	if got["changed"] != true || got["payment"].(map[string]any)["status"] != "approved" {
		t.Fatal(got)
	}
	if again := r.ok(owner, "POST", "/api/payments/1/approve", nil); again["changed"] != false {
		t.Fatal(again)
	}
	r.refused(owner, "POST", "/api/payments/1/reject", nil, 409, "not_decidable")
	r.refused(owner, "POST", "/api/payments/3/approve", nil, 409, "not_decidable") // no receipt
	if got := r.ok(owner, "POST", "/api/payments/"+strconv.FormatInt(b.ID, 10)+"/reject", nil); got["payment"].(map[string]any)["status"] != "rejected" {
		t.Fatal(got)
	}
	if bal, _ := r.st.WalletBalance(context.Background(), 7, "IRT"); bal != 5000 {
		t.Fatalf("the approved top-up credited %d", bal)
	}
	_ = a
	// the routes are off, not broken, on a bot without sales
	bare := setup(t)
	bare.refused(owner, "POST", "/api/payments/1/approve", nil, 503, "unavailable")
}
