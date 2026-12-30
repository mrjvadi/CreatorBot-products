package webapp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/vpn/internal/bot"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/delivery"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/fake"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
	"github.com/mrjvadi/products/vpn/internal/webapp"
)

const (
	botToken = "123456:test-token-not-real"
	owner    = int64(7_000_000_001)
	// as big as real Telegram ids, so a 32-bit parameter fails here
	alice = int64(7_000_000_007)
	eve   = int64(7_000_000_666)
)

// chat is the bot side the app shares: the wall and the word to the admins.
type chat struct {
	mu       sync.Mutex
	wall     []bot.Join
	level    string // "", "buying" or "all"
	receipts []store.Payment
}

func (c *chat) About(ctx context.Context, _ int64) context.Context { return ctx }

func (c *chat) Locked(_ context.Context, _ int64, purchase bool) ([]bot.Join, bool, error) {
	if c.level == "all" || (c.level == "buying" && purchase) {
		return c.wall, true, nil
	}
	return nil, false, nil
}

func (c *chat) ReceiptReceived(_ context.Context, _ int64, p store.Payment) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.receipts = append(c.receipts, p)
}

// telegram takes the uploads and makes invoice links.
type telegram struct {
	mu       sync.Mutex
	photos   []int64 // the chats written to
	docs     []int64
	invoices []string
	fail     error
}

func (f *telegram) SendPhoto(_ context.Context, chatID int64, _ string, _ []byte, _ string, _ *tg.InlineKeyboardMarkup) (tg.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return tg.Message{}, f.fail
	}
	f.photos = append(f.photos, chatID)
	id := fmt.Sprintf("photo-%d", len(f.photos))
	return tg.Message{Photo: []tg.FileRef{{FileID: id, FileUniqueID: id}}}, nil
}

func (f *telegram) SendDocument(_ context.Context, chatID int64, _ string, _ []byte, _ string) (tg.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return tg.Message{}, f.fail
	}
	f.docs = append(f.docs, chatID)
	return tg.Message{Document: &tg.FileRef{FileID: fmt.Sprintf("doc-%d", len(f.docs))}}, nil
}

func (f *telegram) CreateInvoiceLink(_ context.Context, _, _, payload string, _ int64) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invoices = append(f.invoices, payload)
	return "https://t.me/$invoice", nil
}

type rig struct {
	links  *delivery.Resolver
	t      *testing.T
	st     *store.Store
	s      *sales.Sales
	h      http.Handler
	chat   *chat
	tg     *telegram
	panels map[int]*fake.Panel
	loc    store.Location
	prod   store.Product
	off    map[string]bool // switches turned off
	mu     sync.Mutex
	now    time.Time
	nameN  int
	tokens map[int64]string
}

func (r *rig) clock() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.now
}

func (r *rig) tick(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.now = r.now.Add(d)
}

func newRig(t *testing.T) *rig {
	t.Helper()
	ctx := context.Background()
	box, err := secretbox.New(strings.Repeat("ab", 32))
	must(t, err)
	st, err := store.Open(ctx, testdb.New(t).AppDSN, "inst_W", box)
	must(t, err)
	t.Cleanup(st.Close)
	r := &rig{t: t, st: st, chat: &chat{}, tg: &telegram{}, panels: map[int]*fake.Panel{}, off: map[string]bool{},
		tokens: map[int64]string{}, now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
	must(t, st.EnsureOwner(ctx, owner))
	r.seed()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	r.s, err = sales.New(sales.Options{Store: st, Notifier: bot.NewNotifier(), Now: r.clock, Log: quiet,
		Open: func(_ context.Context, p store.Panel) (panel.Panel, error) { return r.panels[p.ID], nil },
		Rand: func(n int) string { r.nameN++; return fmt.Sprintf("%0*d", n, r.nameN) }})
	must(t, err)
	r.links = &delivery.Resolver{Tokens: st, PublicURL: "https://shop.example.com"}
	r.h, err = webapp.New(webapp.Options{Store: st, Sales: r.s, Bot: r.chat, Words: botcopy.Default(), Files: r.tg, Invoices: r.tg,
		Links: r.links, BotToken: botToken, Username: "my_vpn_bot",
		Title: "Shop", Now: r.clock, Log: quiet,
		On:       func(_ context.Context, key string) bool { return !r.off[key] },
		Language: func(context.Context) string { return "fa" }})
	must(t, err)
	return r
}

// seed makes one panel, location and product.
func (r *rig) seed() {
	r.t.Helper()
	ctx := context.Background()
	p, err := r.st.CreatePanel(ctx, store.PanelInput{Name: "de", Kind: panel.KindMarzban, Enabled: true, Inbounds: []string{"vless"},
		Secrets: store.Secrets{BaseURL: "https://x.example.com", Username: "a", Password: "b"}})
	must(r.t, err)
	r.panels[p.ID] = fake.New(r.clock)
	must(r.t, r.st.SetHealth(ctx, p.ID, store.HealthResult{Healthy: true, At: r.now, NextAt: r.now.Add(time.Hour)}))
	r.loc, err = r.st.CreateLocation(ctx, store.LocationInput{Label: "Germany", Visible: true, PanelIDs: []int{p.ID}})
	must(r.t, err)
	gb := 10
	r.prod, err = r.st.CreateProduct(ctx, store.ProductInput{Title: "Monthly", VolumeGB: &gb, Days: 30, PriceMinor: 1000,
		Currency: "IRT", Visible: true, LocationIDs: []int{r.loc.ID}})
	must(r.t, err)
}

func (r *rig) set(key, value string) {
	r.t.Helper()
	must(r.t, r.st.SetSetting(context.Background(), key, value))
}

func (r *rig) fund(user, amount int64) {
	r.t.Helper()
	_, _, err := r.st.EnsureUser(context.Background(), user, "u")
	must(r.t, err)
	_, _, err = r.st.AdjustWallet(context.Background(), user, "IRT", amount, owner, "seed")
	must(r.t, err)
}

// send is one request with a token; body may be nil, []byte or JSON.
func (r *rig) send(method, path, token string, body any) answer {
	r.t.Helper()
	r.tick(time.Second)
	var in io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		in = bytes.NewReader(b)
	case string:
		in = strings.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		must(r.t, err)
		in = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, "/app/api/"+path, in)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	r.h.ServeHTTP(w, req)
	out := answer{status: w.Code, raw: w.Body.String()}
	_ = json.Unmarshal(w.Body.Bytes(), &out.body)
	return out
}

func (r *rig) login(user int64) string {
	r.t.Helper()
	if t, ok := r.tokens[user]; ok {
		return t
	}
	got := r.send("POST", "session", "", map[string]string{"init_data": launch(botToken, user, r.clock())})
	token, _ := got.body["token"].(string)
	if token == "" {
		r.t.Fatalf("no session: %d %s", got.status, got.raw)
	}
	r.tokens[user] = token
	return token
}

// as is one request of a signed-in user.
func (r *rig) as(user int64, method, path string, body any) answer {
	r.t.Helper()
	return r.send(method, path, r.login(user), body)
}

func (r *rig) expect(got answer, status int, code string) {
	r.t.Helper()
	if got.status != status || got.code() != code {
		r.t.Fatalf("want %d %q, got %d %s", status, code, got.status, got.raw)
	}
}

// order opens a purchase of the seeded product and returns its id.
func (r *rig) order(user int64, key string) int64 {
	r.t.Helper()
	got := r.as(user, "POST", "orders", map[string]any{"key": key, "kind": "buy", "product_id": r.prod.ID, "location_id": r.loc.ID})
	r.expect(got, 200, "")
	return id(r.t, got.body["order"])
}

func (r *rig) accounts() int {
	n := 0
	for _, p := range r.panels {
		n += len(p.Users())
	}
	return n
}

func (r *rig) balance(user int64) int64 {
	r.t.Helper()
	b, err := r.st.WalletBalance(context.Background(), user, "IRT")
	must(r.t, err)
	return b
}

func id(t *testing.T, v any) int64 {
	t.Helper()
	m, _ := v.(map[string]any)
	n, ok := m["id"].(float64)
	if !ok {
		t.Fatalf("no id in %v", v)
	}
	return int64(n)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
