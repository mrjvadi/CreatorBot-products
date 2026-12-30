package payment_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
)

const testCard = "6037991234567893"
const keyHex = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
const secretValue = "ZIBAL-MERCHANT-SECRET-123"

var t0 = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
var clockVal = t0
var clock = &clockVal

type note struct {
	chat int64
	text string
	kb   *tg.InlineKeyboardMarkup
}
type notifier struct {
	mu   sync.Mutex
	list []note
}

func (n *notifier) Notify(_ context.Context, chat int64, text string, kb *tg.InlineKeyboardMarkup) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.list = append(n.list, note{chat, text, kb})
	return nil
}
func (n *notifier) to(chat int64) (c int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, x := range n.list {
		if x.chat == chat {
			c++
		}
	}
	return
}

type fakeStars struct {
	mu       sync.Mutex
	invoices []string
	answers  []bool
	refunds  []string
}

func (f *fakeStars) SendInvoice(_ context.Context, _ int64, _, _, payload string, _ int64) error {
	f.mu.Lock()
	f.invoices = append(f.invoices, payload)
	f.mu.Unlock()
	return nil
}
func (f *fakeStars) AnswerPreCheckout(_ context.Context, _ string, ok bool, _ string) error {
	f.mu.Lock()
	f.answers = append(f.answers, ok)
	f.mu.Unlock()
	return nil
}
func (f *fakeStars) RefundStarPayment(_ context.Context, _ int64, ch string) error {
	f.mu.Lock()
	f.refunds = append(f.refunds, ch)
	f.mu.Unlock()
	return nil
}

func appDSN() string   { return os.Getenv("UPLOADER_TEST_DSN") }
func ownerDSN() string { return os.Getenv("UPLOADER_TEST_OWNER_DSN") }

func (r *rig) now() time.Time { return *clock }

type rig struct {
	svc   *payment.Service
	st    *store.Store
	note  *notifier
	stars *fakeStars
	logs  *bytes.Buffer
	zibal *fakeZibal
	plan  pay.Plan
}

type fakeZibal struct {
	mu     sync.Mutex
	paid   bool
	amount int64 // reported on verify; 0 = the requested one
	asked  int
	reqAmt int64
}

// toServer sends every gateway request to the fake, whatever host it names.
func toServer(srv *httptest.Server) *http.Client {
	return &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		u, _ := url.Parse(srv.URL)
		r = r.Clone(r.Context())
		r.URL.Scheme, r.URL.Host = u.Scheme, u.Host
		return http.DefaultTransport.RoundTrip(r)
	})}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newRig(t *testing.T, withKey bool) *rig {
	t.Helper()
	app, owner := appDSN(), ownerDSN()
	if app == "" || owner == "" {
		t.Skip("UPLOADER_TEST_DSN and UPLOADER_TEST_OWNER_DSN are not both set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Exec(ctx, `select set_config('uploader.instance','inst_pay',false)`)
	if _, err := conn.Exec(ctx, `delete from pay_deposits; delete from pay_events; delete from pay_details; delete from pay_access; delete from pay_cards; delete from pay_methods; delete from codes; delete from admins; delete from settings; delete from series_entitlements; delete from wallet_ledger; delete from wallet_balances; delete from discount_uses; delete from discount_selections; delete from discount_codes; delete from code_tries; delete from referral_rewards; delete from payments; delete from subscriptions; delete from gateway_secrets; delete from sub_plans`); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close(ctx)
	st, err := store.Open(ctx, app, "inst_pay")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if err := st.EnsureOwner(ctx, 1); err != nil {
		t.Fatal(err)
	}
	fz := &fakeZibal{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		fz.mu.Lock()
		defer fz.mu.Unlock()
		if in["merchant"] != secretValue {
			w.Write([]byte(`{"result":102}`))
			return
		}
		switch r.URL.Path {
		case "/v1/request":
			fz.reqAmt = int64(in["amount"].(float64))
			w.Write([]byte(`{"result":100,"trackId":555}`))
		case "/v1/verify":
			fz.asked++
			if !fz.paid {
				w.Write([]byte(`{"result":202}`))
				return
			}
			amt := fz.amount
			if amt == 0 {
				amt = fz.reqAmt
			}
			b, _ := json.Marshal(map[string]any{"result": 100, "amount": amt, "refNumber": 9})
			w.Write(b)
		}
	}))
	t.Cleanup(srv.Close)

	var box *secretbox.Box
	if withKey {
		box, _ = secretbox.New(keyHex)
	} else {
		box = &secretbox.Box{}
	}
	r := &rig{st: st, note: &notifier{}, stars: &fakeStars{}, logs: &bytes.Buffer{}, zibal: fz}
	r.svc = payment.New(payment.Config{
		Store: st, Box: box, Notifier: r.note, Stars: r.stars, HTTP: toServer(srv), PublicURL: "https://bot.example",
		BotUser: "mybot", Now: func() time.Time { return *clock }, Log: slog.New(slog.NewTextHandler(r.logs, nil)),
	})
	r.plan, err = st.CreatePlan(ctx, pay.Plan{Title: "Monthly", PriceMinor: 50000, Currency: pay.IRT, DurationDays: 30, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) enable(t *testing.T, ms ...pay.Method) {
	t.Helper()
	on := map[pay.Method]bool{}
	for _, m := range ms {
		on[m] = true
	}
	card := testCard
	if err := r.svc.SaveSettings(context.Background(), payment.SettingsPatch{On: on, CardNumber: &card}); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) entitled(t *testing.T, user int64) bool {
	ok, err := r.st.HasEntitlement(context.Background(), user, 0, *clock)
	if err != nil {
		t.Fatal(err)
	}
	return ok
}
