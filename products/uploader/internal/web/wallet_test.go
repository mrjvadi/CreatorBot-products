package web

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// walletFake adds an in-memory wallet and series to payFake. The real store's
// behaviour (atomic debits, ledger sums, entitlements) is tested against
// Postgres in internal/store; here the routes' own rules are.
type walletFake struct {
	*payFake
	wmu      sync.Mutex
	balances map[pay.Currency]int64
	ledger   []store.LedgerRow
	series   map[int64]store.Series
	nextS    int64
	sold     map[int64]bool
	episodes []store.Episode
	ordered  []code.ID
	granted  []string
	refunded []int64
}

func (f *walletFake) WalletBalances(context.Context, int64) (map[pay.Currency]int64, error) {
	f.wmu.Lock()
	defer f.wmu.Unlock()
	out := map[pay.Currency]int64{}
	for c, n := range f.balances {
		if n > 0 {
			out[c] = n
		}
	}
	return out, nil
}

func (f *walletFake) WalletLedger(_ context.Context, _ int64, _ pay.Currency, before int64, limit int) ([]store.LedgerRow, error) {
	f.wmu.Lock()
	defer f.wmu.Unlock()
	var out []store.LedgerRow
	for i := len(f.ledger) - 1; i >= 0 && len(out) < limit; i-- {
		if before == 0 || f.ledger[i].ID < before {
			out = append(out, f.ledger[i])
		}
	}
	return out, nil
}

func (f *walletFake) AdjustWallet(_ context.Context, user int64, c pay.Currency, delta, by int64, note string) (int64, int64, error) {
	f.wmu.Lock()
	defer f.wmu.Unlock()
	if strings.TrimSpace(note) == "" {
		return 0, 0, store.ErrInvalid
	}
	if f.balances[c]+delta < 0 {
		return 0, 0, store.ErrInsufficientFunds
	}
	f.balances[c] += delta
	id := int64(len(f.ledger) + 1)
	f.ledger = append(f.ledger, store.LedgerRow{ID: id, TelegramID: user, Currency: c, Delta: delta, BalanceAfter: f.balances[c],
		Reason: store.ReasonAdminAdjust, Actor: by, Note: note, At: time.Unix(1700000000, 0)})
	return id, f.balances[c], nil
}

func (f *walletFake) RefundPaymentToWallet(ctx context.Context, id, by int64, _ time.Time) (store.Payment, bool, error) {
	p, changed, err := f.payFake.move(id, pay.Refunded)
	if changed {
		f.refunded = append(f.refunded, id)
	}
	return p, changed, err
}

func (f *walletFake) Series(_ context.Context, id int64) (store.Series, error) {
	v, ok := f.series[id]
	if !ok {
		return v, store.ErrNotFound
	}
	return v, nil
}
func (f *walletFake) SeriesList(context.Context, bool) ([]store.Series, error) {
	var out []store.Series
	for _, v := range f.series {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (f *walletFake) CreateSeries(_ context.Context, v store.Series) (store.Series, error) {
	if err := v.Validate(); err != nil {
		return v, err
	}
	for _, o := range f.series {
		if o.FolderID == v.FolderID {
			return v, store.ErrConflict
		}
	}
	f.nextS++
	v.ID = f.nextS
	f.series[v.ID] = v
	return v, nil
}
func (f *walletFake) UpdateSeries(_ context.Context, v store.Series) (store.Series, error) {
	o, ok := f.series[v.ID]
	if !ok {
		return v, store.ErrNotFound
	}
	v.FolderID, v.Cover = o.FolderID, o.Cover
	f.series[v.ID] = v
	return v, nil
}
func (f *walletFake) DeleteSeries(_ context.Context, id int64) error {
	if f.sold[id] {
		return store.ErrSeriesSold
	}
	delete(f.series, id)
	return nil
}
func (f *walletFake) SetSeriesCover(_ context.Context, id int64, c code.Cover) error {
	v, ok := f.series[id]
	if !ok {
		return store.ErrNotFound
	}
	v.Cover = c
	f.series[id] = v
	return nil
}
func (f *walletFake) SeriesEpisodes(context.Context, int64) ([]store.Episode, error) {
	return f.episodes, nil
}
func (f *walletFake) SeriesStatsFor(_ context.Context, id int64) (store.SeriesStats, error) {
	return store.SeriesStats{Episodes: len(f.episodes), WholeBuyers: 2, Revenue: 1500}, nil
}
func (f *walletFake) GrantSeries(_ context.Context, user, id int64, codeID string, _ int64) error {
	f.granted = append(f.granted, strings.Join([]string{itoa64(user), itoa64(id), codeID}, ":"))
	return nil
}
func (f *walletFake) SetCodeOrder(_ context.Context, ids []code.ID) error {
	f.ordered = ids
	return nil
}

// The payment.Store methods the wallet and series added; the fake needs them
// to keep satisfying the interface, the tests above override the ones that matter.
func (f *payFake) CreateSubjectPayment(_ context.Context, user int64, s pay.Subject, m pay.Method, forCode string) (store.Payment, error) {
	f.nextPay++
	x := store.Payment{ID: f.nextPay, TelegramID: user, Kind: s.Kind, Method: m, Currency: s.Currency, AmountMinor: s.Amount, Status: pay.Pending, ForCode: forCode}
	f.pays[x.ID] = x
	return x, nil
}
func (f *payFake) RefundPaymentToWallet(_ context.Context, id, _ int64, _ time.Time) (store.Payment, bool, error) {
	return f.move(id, pay.Refunded)
}
func (f *payFake) WalletBalance(context.Context, int64, pay.Currency) (int64, error) { return 0, nil }
func (f *payFake) PayWithWallet(context.Context, store.WalletPurchase, time.Time) (store.WalletReceipt, error) {
	return store.WalletReceipt{}, store.ErrInsufficientFunds
}
func (f *payFake) Series(context.Context, int64) (store.Series, error) {
	return store.Series{}, store.ErrNotFound
}
func (f *payFake) SeriesEpisodes(context.Context, int64) ([]store.Episode, error) { return nil, nil }

func walletHarness(t *testing.T) (*harness, *walletFake) {
	t.Helper()
	h := newHarness(t)
	wf := &walletFake{payFake: newPayFake(h.st), balances: map[pay.Currency]int64{}, series: map[int64]store.Series{}, sold: map[int64]bool{}}
	svc := payment.New(payment.Config{Store: wf, Notifier: &collectNotifier{}, Now: func() time.Time { return h.now }})
	var err error
	h.h, err = New(Options{Store: wf, Sponsor: h.sp, Key: h.h.key, Instance: instance, TokenFingerprint: "fp-current-token",
		Messenger: h.tg, Status: status.New(nil, "test", func() time.Time { return h.now }), Now: func() time.Time { return h.now },
		Ext: map[string]any{ExtPayments: svc, ExtSeriesCover: SeriesCoverRequester(func(context.Context, int64, int64) error { return nil })}})
	if err != nil {
		t.Fatal(err)
	}
	h.st.admins[300] = admin.Admin{TelegramID: 300, Perms: admin.Perms{ManageUsers: true}}
	h.st.admins[400] = admin.Admin{TelegramID: 400, Perms: admin.Perms{ManageSettings: true}}
	return h, wf
}

func TestWalletAdjustNeedsANoteAndUsersPermissionAndNeverGoesNegative(t *testing.T) {
	h, wf := walletHarness(t)
	body := func(amount, note string) map[string]any {
		return map[string]any{"currency": "IRT", "amount": amount, "note": note}
	}
	path := "/api/users/7/wallet/adjust"
	expect(t, h.do(400, "POST", path, body("100", "gift"), nil), http.StatusForbidden)
	expect(t, h.do(0, "POST", path, body("100", "gift"), nil), http.StatusForbidden)
	expect(t, h.do(300, "POST", path, body("100", " "), nil), http.StatusBadRequest)
	expect(t, h.do(300, "POST", path, body("abc", "gift"), nil), http.StatusBadRequest)
	var after balanceView
	expect(t, h.do(300, "POST", path, body("50000", "welcome gift"), &after), http.StatusOK)
	if after.Amount != "50000" || after.Currency != "IRT" {
		t.Fatalf("%+v", after)
	}
	expect(t, h.do(300, "POST", path, body("-60000", "too much"), nil), http.StatusConflict)
	expect(t, h.do(300, "POST", path, body("-20000", "chargeback"), &after), http.StatusOK)
	if after.Amount != "30000" {
		t.Fatalf("%+v", after)
	}
	var w walletView
	expect(t, h.do(300, "GET", "/api/users/7/wallet", nil, &w), http.StatusOK)
	if len(w.Balances) != 1 || w.Balances[0].Amount != "30000" || len(w.Ledger) != 2 {
		t.Fatalf("%+v", w)
	}
	if first := w.Ledger[0]; first.Delta != "-20000" || first.Actor != 300 || first.Note != "chargeback" || first.Reason != "admin_adjust" {
		t.Fatalf("newest row first, with the admin and the note: %+v", first)
	}
	expect(t, h.do(200, "GET", "/api/users/7/wallet", nil, nil), http.StatusForbidden) // codes only
	_ = wf
}

func TestWalletLedgerPages(t *testing.T) {
	h, wf := walletHarness(t)
	for i := 0; i < 25; i++ {
		_, _, _ = wf.AdjustWallet(context.Background(), 7, pay.IRT, 1, 300, "n")
	}
	var p1, p2 walletView
	expect(t, h.do(300, "GET", "/api/users/7/wallet", nil, &p1), http.StatusOK)
	if len(p1.Ledger) != 20 || p1.Next == 0 {
		t.Fatalf("first page: %d rows, next %d", len(p1.Ledger), p1.Next)
	}
	expect(t, h.do(300, "GET", "/api/users/7/wallet?before="+itoa64(p1.Next), nil, &p2), http.StatusOK)
	if len(p2.Ledger) != 5 || p2.Next != 0 {
		t.Fatalf("second page: %d rows, next %d", len(p2.Ledger), p2.Next)
	}
}

func TestWalletSettingsRoundTripAndValidation(t *testing.T) {
	h, _ := walletHarness(t)
	var v walletSettingsView
	expect(t, h.do(300, "GET", "/api/settings/wallet", nil, nil), http.StatusForbidden)
	expect(t, h.do(400, "GET", "/api/settings/wallet", nil, &v), http.StatusOK)
	if !v.TopupOn || v.Limits["IRT"].Min != "10000" || len(v.Limits["IRT"].Presets) != 4 {
		t.Fatalf("defaults: %+v", v)
	}
	off := false
	put := map[string]any{"topup_on": off, "limits": map[string]any{"IRT": map[string]any{"min": "5000", "max": "900000", "presets": []string{"10000", "20000"}}}}
	expect(t, h.do(400, "PUT", "/api/settings/wallet", put, &v), http.StatusOK)
	if v.TopupOn || v.Limits["IRT"].Max != "900000" || strings.Join(v.Limits["IRT"].Presets, ",") != "10000,20000" {
		t.Fatalf("saved: %+v", v)
	}
	bad := map[string]any{"limits": map[string]any{"IRT": map[string]any{"min": "5000", "max": "1000", "presets": []string{}}}}
	expect(t, h.do(400, "PUT", "/api/settings/wallet", bad, nil), http.StatusBadRequest)
	expect(t, h.do(400, "PUT", "/api/settings/wallet", map[string]any{"limits": map[string]any{"IRT": map[string]any{"min": "x", "max": "1", "presets": []string{}}}}, nil), http.StatusBadRequest)
}

func TestRefundToWalletRoute(t *testing.T) {
	h, wf := walletHarness(t)
	plan, _ := wf.CreatePlan(context.Background(), pay.Plan{Title: "m", PriceMinor: 5, Currency: pay.IRT, DurationDays: 3, Active: true})
	p, _ := wf.CreatePayment(context.Background(), 7, plan.ID, pay.Card, "")
	_, _, _ = wf.ConfirmPayment(context.Background(), p.ID, 1, "", h.now)
	path := "/api/payments/" + itoa64(p.ID) + "/refund-wallet"
	expect(t, h.do(400, "POST", path, nil, nil), http.StatusForbidden)
	var out struct {
		Payment paymentView
		Changed bool
	}
	expect(t, h.do(300, "POST", path, nil, &out), http.StatusOK)
	if !out.Changed || out.Payment.Status != "refunded" || len(wf.refunded) != 1 {
		t.Fatalf("%+v", out)
	}
	expect(t, h.do(300, "POST", "/api/payments/999/refund-wallet", nil, nil), http.StatusNotFound)
}

func TestSeriesRoutes(t *testing.T) {
	h, wf := walletHarness(t)
	body := map[string]any{"folder_id": "f1", "title": "Show", "description": "d", "currency": "IRT", "price_series": "200000", "price_episode": "", "visible": true}
	// writing needs manage_codes; reading any of codes/users/settings
	expect(t, h.do(300, "POST", "/api/series", body, nil), http.StatusForbidden)
	var v seriesView
	expect(t, h.do(200, "POST", "/api/series", body, &v), http.StatusCreated)
	if v.ID == 0 || v.PriceSeries != "200000" || v.PriceEpisode != "" || v.Free || v.Revenue != "1500" || v.WholeBuyers != 2 {
		t.Fatalf("%+v", v)
	}
	expect(t, h.do(200, "POST", "/api/series", body, nil), http.StatusConflict) // the folder is already a series
	expect(t, h.do(200, "POST", "/api/series", map[string]any{"folder_id": "f2", "title": "X", "currency": "IRT", "price_series": "12x", "visible": true}, nil), http.StatusBadRequest)

	// both prices empty: a free series; either price alone is fine.
	var free seriesView
	expect(t, h.do(200, "PUT", "/api/series/"+itoa64(v.ID), map[string]any{"title": "Show", "currency": "IRT", "price_series": "", "price_episode": "", "visible": true}, &free), http.StatusOK)
	if !free.Free {
		t.Fatalf("no price at all means free: %+v", free)
	}
	expect(t, h.do(200, "PUT", "/api/series/"+itoa64(v.ID), map[string]any{"title": "Show", "currency": "IRT", "price_series": "", "price_episode": "30000", "visible": true}, &v), http.StatusOK)
	if v.Free || v.PriceEpisode != "30000" || v.PriceSeries != "" {
		t.Fatalf("per-episode only: %+v", v)
	}

	wf.episodes = []store.Episode{{CodeID: "c1", Slug: "ep1", Title: "E1", FolderID: "f1s1", FolderTitle: "S1", Items: 1}}
	var d seriesDetail
	expect(t, h.do(300, "GET", "/api/series/"+itoa64(v.ID), nil, &d), http.StatusOK)
	if len(d.EpisodeList) != 1 || d.EpisodeList[0].Slug != "ep1" {
		t.Fatalf("%+v", d)
	}
	var list struct{ Series []seriesView }
	expect(t, h.do(400, "GET", "/api/series", nil, &list), http.StatusOK)
	if len(list.Series) != 1 {
		t.Fatalf("%+v", list)
	}

	// order: only this series' episodes
	order := "/api/series/" + itoa64(v.ID) + "/episodes/order"
	expect(t, h.do(200, "PUT", order, map[string]any{"codes": []string{"nope"}}, nil), http.StatusBadRequest)
	expect(t, h.do(200, "PUT", order, map[string]any{"codes": []string{"c1"}}, nil), http.StatusOK)
	if len(wf.ordered) != 1 || wf.ordered[0] != "c1" {
		t.Fatalf("%v", wf.ordered)
	}

	// a gift needs manage_users
	grant := "/api/series/" + itoa64(v.ID) + "/grant"
	expect(t, h.do(200, "POST", grant, map[string]any{"telegram_id": 9}, nil), http.StatusForbidden)
	expect(t, h.do(300, "POST", grant, map[string]any{"telegram_id": 9, "code_id": "c1"}, nil), http.StatusOK)
	if len(wf.granted) != 1 || !strings.HasSuffix(wf.granted[0], ":c1") {
		t.Fatalf("%v", wf.granted)
	}

	// cover: asks the bot; delete refused once there are buyers
	expect(t, h.do(200, "POST", "/api/series/"+itoa64(v.ID)+"/cover", nil, nil), http.StatusOK)
	wf.sold[v.ID] = true
	expect(t, h.do(200, "DELETE", "/api/series/"+itoa64(v.ID), nil, nil), http.StatusConflict)
	delete(wf.sold, v.ID)
	expect(t, h.do(200, "DELETE", "/api/series/"+itoa64(v.ID), nil, nil), http.StatusOK)
	expect(t, h.do(200, "GET", "/api/series/"+itoa64(v.ID), nil, nil), http.StatusNotFound)
}
