package web

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// payFake is an in-memory store for the payment routes: it implements
// payWebStore and payment.Store on top of the shared fakeStore.
type payFake struct {
	*fakeStore
	mu      sync.Mutex
	plans   map[int64]pay.Plan
	pays    map[int64]store.Payment
	subs    []store.Subscription
	secrets map[string]string // plaintext only inside the fake; the real store encrypts
	nextP   int64
	nextPay int64
}

func newPayFake(f *fakeStore) *payFake {
	return &payFake{fakeStore: f, plans: map[int64]pay.Plan{}, pays: map[int64]store.Payment{}, secrets: map[string]string{}}
}

func (f *payFake) Plans(_ context.Context, only bool) ([]pay.Plan, error) {
	var out []pay.Plan
	for id := int64(1); id <= f.nextP; id++ {
		if p, ok := f.plans[id]; ok && (!only || p.Active) {
			out = append(out, p)
		}
	}
	return out, nil
}
func (f *payFake) Plan(_ context.Context, id int64) (pay.Plan, error) {
	p, ok := f.plans[id]
	if !ok {
		return p, store.ErrNotFound
	}
	return p, nil
}
func (f *payFake) CreatePlan(_ context.Context, p pay.Plan) (pay.Plan, error) {
	if err := p.Validate(); err != nil {
		return p, err
	}
	f.nextP++
	p.ID = f.nextP
	f.plans[p.ID] = p
	return p, nil
}
func (f *payFake) UpdatePlan(_ context.Context, p pay.Plan) (pay.Plan, error) {
	if _, ok := f.plans[p.ID]; !ok {
		return p, store.ErrNotFound
	}
	if err := p.Validate(); err != nil {
		return p, err
	}
	f.plans[p.ID] = p
	return p, nil
}
func (f *payFake) DeletePlan(_ context.Context, id int64) error {
	for _, p := range f.pays {
		if p.PlanID == id {
			return store.ErrPlanInUse
		}
	}
	if _, ok := f.plans[id]; !ok {
		return store.ErrNotFound
	}
	delete(f.plans, id)
	return nil
}
func (f *payFake) Subscribers(context.Context, bool, time.Time, int) ([]store.Subscription, error) {
	return f.subs, nil
}
func (f *payFake) RevokeSubscription(context.Context, int64, int64) error { return nil }
func (f *payFake) SetEntitlement(_ context.Context, id, ent string) error {
	for s, c := range f.codes {
		if string(c.ID) == id {
			c.Gates.Entitlement = ent
			f.codes[s] = c
			return nil
		}
	}
	return store.ErrNotFound
}
func (f *payFake) SetAllEntitlements(context.Context, string) (int, error) { return len(f.codes), nil }

// payment.Store
func (f *payFake) CreatePayment(_ context.Context, user, planID int64, m pay.Method, forCode string) (store.Payment, error) {
	p, ok := f.plans[planID]
	if !ok {
		return store.Payment{}, store.ErrNotFound
	}
	f.nextPay++
	x := store.Payment{ID: f.nextPay, TelegramID: user, PlanID: planID, PlanTitle: p.Title, Method: m, Currency: p.Currency, AmountMinor: p.PriceMinor, Status: pay.Pending, ForCode: forCode}
	f.pays[x.ID] = x
	return x, nil
}
func (f *payFake) SubmitReference(_ context.Context, id, user int64, ref string) (store.Payment, error) {
	p := f.pays[id]
	p.ExternalRef = ref
	f.pays[id] = p
	return p, nil
}
func (f *payFake) Payment(_ context.Context, id int64) (store.Payment, error) {
	p, ok := f.pays[id]
	if !ok {
		return p, store.ErrNotFound
	}
	return p, nil
}
func (f *payFake) move(id int64, to pay.Status) (store.Payment, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, ok := f.pays[id]
	if !ok {
		return p, false, store.ErrNotFound
	}
	if p.Status == to {
		return p, false, nil
	}
	if !pay.CanMove(p.Status, to) {
		return p, false, store.ErrNotPending
	}
	p.Status = to
	f.pays[id] = p
	return p, true, nil
}
func (f *payFake) ConfirmPayment(_ context.Context, id, _ int64, _ string, _ time.Time) (store.Payment, bool, error) {
	return f.move(id, pay.Confirmed)
}
func (f *payFake) RejectPayment(_ context.Context, id, _ int64, _ time.Time) (store.Payment, bool, error) {
	return f.move(id, pay.Rejected)
}
func (f *payFake) FailPayment(_ context.Context, id int64, _ time.Time) (store.Payment, bool, error) {
	return f.move(id, pay.Failed)
}
func (f *payFake) RefundPayment(_ context.Context, id, _ int64, _ time.Time) (store.Payment, bool, error) {
	return f.move(id, pay.Refunded)
}
func (f *payFake) GrantPlan(_ context.Context, user, planID, _ int64, _ time.Time) (store.Payment, error) {
	p, err := f.CreatePayment(context.Background(), user, planID, pay.Grant, "")
	p.Status = pay.Confirmed
	f.pays[p.ID] = p
	return p, err
}
func (f *payFake) UserSubscriptions(context.Context, int64, time.Time) ([]store.Subscription, error) {
	return nil, nil
}
func (f *payFake) GatewaySecret(_ context.Context, box *secretbox.Box, m string) (string, error) {
	if !box.Available() {
		return "", store.ErrNoKey
	}
	v, ok := f.secrets[m]
	if !ok {
		return "", store.ErrNotFound
	}
	return v, nil
}
func (f *payFake) GatewaySecretsSet(context.Context) (map[string]bool, error) {
	return map[string]bool{"zarinpal": f.secrets["zarinpal"] != "", "zibal": f.secrets["zibal"] != ""}, nil
}
func (f *payFake) PutGatewaySecret(_ context.Context, box *secretbox.Box, m, v string) error {
	if !box.Available() {
		return store.ErrNoKey
	}
	f.secrets[m] = v
	return nil
}
func (f *payFake) DeleteGatewaySecret(_ context.Context, m string) error {
	delete(f.secrets, m)
	return nil
}

type collectNotifier struct {
	mu   sync.Mutex
	sent []int64
}

func (c *collectNotifier) Notify(_ context.Context, chat int64, _ string, _ *tg.InlineKeyboardMarkup) error {
	c.mu.Lock()
	c.sent = append(c.sent, chat)
	c.mu.Unlock()
	return nil
}

func newPayHarness(t *testing.T, withKey bool) (*harness, *payFake, *collectNotifier) {
	t.Helper()
	h := newHarness(t)
	pf := newPayFake(h.st)
	box := &secretbox.Box{}
	if withKey {
		box, _ = secretbox.New("00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff")
	}
	n := &collectNotifier{}
	svc := payment.New(payment.Config{Store: pf, Box: box, Notifier: n, Now: func() time.Time { return h.now }})
	var err error
	h.h, err = New(Options{Store: pf, Sponsor: h.sp, Key: h.h.key, Instance: instance, TokenFingerprint: "fp-current-token",
		Messenger: h.tg, Status: status.New(nil, "test", func() time.Time { return h.now }), Now: func() time.Time { return h.now },
		Ext: map[string]any{ExtPayments: svc}})
	if err != nil {
		t.Fatal(err)
	}
	// 300: manages users only; 200 (codes, stats) already exists.
	h.st.admins[300] = admin.Admin{TelegramID: 300, Perms: admin.Perms{ManageUsers: true}}
	h.st.admins[400] = admin.Admin{TelegramID: 400, Perms: admin.Perms{ManageSettings: true}}
	return h, pf, n
}

func TestPlansCRUDAndPermissions(t *testing.T) {
	h, _, _ := newPayHarness(t, true)
	body := map[string]any{"title": "Monthly", "price": "50000", "currency": "IRT", "duration_days": 30, "active": true}
	// writing needs manage_settings
	expect(t, h.do(200, "POST", "/api/plans", body, nil), http.StatusForbidden)
	expect(t, h.do(300, "POST", "/api/plans", body, nil), http.StatusForbidden)
	var created subPlanView
	expect(t, h.do(400, "POST", "/api/plans", body, &created), http.StatusCreated)
	if created.ID == 0 || created.Price != "50000" {
		t.Fatalf("%+v", created)
	}
	// reading: codes, users or settings admins; a stats-only admin is refused
	h.st.admins[500] = admin.Admin{TelegramID: 500, Perms: admin.Perms{ViewStats: true}}
	expect(t, h.do(500, "GET", "/api/plans", nil, nil), http.StatusForbidden)
	var list struct{ Plans []subPlanView }
	expect(t, h.do(200, "GET", "/api/plans", nil, &list), http.StatusOK)
	if len(list.Plans) != 1 {
		t.Fatal(list)
	}
	bad := map[string]any{"title": "x", "price": "0", "currency": "IRT", "duration_days": 30}
	expect(t, h.do(400, "POST", "/api/plans", bad, nil), http.StatusBadRequest)
	expect(t, h.do(400, "POST", "/api/plans", map[string]any{"title": "x", "price": "1.5", "currency": "IRT", "duration_days": 30}, nil), http.StatusBadRequest)
	body["price"] = "60000"
	expect(t, h.do(400, "PUT", "/api/plans/1", body, nil), http.StatusOK)
	expect(t, h.do(400, "PUT", "/api/plans/99", body, nil), http.StatusNotFound)
	expect(t, h.do(400, "DELETE", "/api/plans/1", nil, nil), http.StatusOK)
}

func TestPaywallEndpointValidatesAndNeedsManageCodes(t *testing.T) {
	h, pf, _ := newPayHarness(t, true)
	plan, _ := pf.CreatePlan(context.Background(), pay.Plan{Title: "m", PriceMinor: 5, Currency: pay.IRT, DurationDays: 3, Active: true})
	expect(t, h.do(300, "PUT", "/api/codes/abc/paywall", map[string]any{"entitlement": "any"}, nil), http.StatusForbidden)
	expect(t, h.do(200, "PUT", "/api/codes/abc/paywall", map[string]any{"entitlement": "gold"}, nil), http.StatusBadRequest)
	expect(t, h.do(200, "PUT", "/api/codes/abc/paywall", map[string]any{"entitlement": "plan:99"}, nil), http.StatusBadRequest)
	var cv codeView
	expect(t, h.do(200, "PUT", "/api/codes/abc/paywall", map[string]any{"entitlement": "plan:" + itoa64(plan.ID)}, &cv), http.StatusOK)
	if cv.Entitlement != "plan:"+itoa64(plan.ID) {
		t.Fatalf("%+v", cv)
	}
	expect(t, h.do(200, "PUT", "/api/codes/nope/paywall", map[string]any{"entitlement": "any"}, nil), http.StatusNotFound)
	expect(t, h.do(200, "PUT", "/api/codes/abc/paywall", map[string]any{"entitlement": ""}, &cv), http.StatusOK)
	if cv.Entitlement != "" {
		t.Fatal("paywall not cleared")
	}
}

func TestPaymentRoutesAbsentWithoutService(t *testing.T) {
	h := newHarness(t) // no Ext, store is not a payWebStore
	expect(t, h.do(100, "GET", "/api/plans", nil, nil), http.StatusNotFound)
}
