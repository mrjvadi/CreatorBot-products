package web_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/broadcast"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/announce"
	"github.com/mrjvadi/products/vpn/internal/backup"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/health"
	"github.com/mrjvadi/products/vpn/internal/legs"
	"github.com/mrjvadi/products/vpn/internal/monitor"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/fake"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/switches"
	"github.com/mrjvadi/products/vpn/internal/testdb"
	"github.com/mrjvadi/products/vpn/internal/web"
)

const (
	owner = int64(1)
	inst  = "inst_V"
)

// lockedBuffer collects the log of a whole test, so a leak into a log line is
// caught as surely as one into a reply.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type rig struct {
	keeper *legs.Keeper
	t      *testing.T
	h      *web.Handler
	st     *store.Store
	priv   ed25519.PrivateKey
	now    time.Time
	logs   *lockedBuffer
	// fakes are the panels the handler talks to, by stored panel id.
	fakes map[int]*fake.Panel
	// plain hides a panel's optional power tools, like a software without them.
	plain map[int]bool
	said  *said
	news  *announce.Service
}

// said is what the bot told customers.
type said struct {
	mu    sync.Mutex
	texts map[int64][]string
}

func (s *said) Notify(_ context.Context, u int64, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.texts[u] = append(s.texts[u], text)
}

func (s *said) Tell(ctx context.Context, u int64, note botcopy.Note) {
	s.Notify(ctx, u, shipped.HTML(ctx, u, note.Key, note.Values))
}

// SendMessage is the broadcast's way to Telegram.
func (s *said) SendMessage(ctx context.Context, chat int64, text string, _ *tg.InlineKeyboardMarkup) (tg.Message, error) {
	s.Notify(ctx, chat, text)
	return tg.Message{MessageID: 1}, nil
}

func (s *said) NotifyAdmins(context.Context, func(context.Context) string) {}
func (s *said) Speaking(ctx context.Context, _ int64) context.Context      { return ctx }
func (s *said) Delivered(context.Context, sales.Outcome)                   {}
func (s *said) ReceiptSubmitted(context.Context, store.Payment)            {}
func (s *said) PaymentDecided(context.Context, store.Payment, bool, int64) {}

func (s *said) to(u int64) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.texts[u]...)
}

func setup(t *testing.T) *rig {
	t.Helper()
	db := testdb.New(t)
	box, err := secretbox.New(strings.Repeat("ef", 32))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), db.AppDSN, inst, box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	r := &rig{t: t, st: st, priv: priv, now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC), logs: &lockedBuffer{},
		fakes: map[int]*fake.Panel{}, plain: map[int]bool{}, said: &said{texts: map[int64][]string{}}}
	open := func(_ context.Context, p store.Panel) (panel.Panel, error) {
		if f := r.fakes[p.ID]; f != nil {
			if r.plain[p.ID] {
				return struct{ panel.Panel }{f}, nil
			}
			return f, nil
		}
		return nil, errors.New("no such fake panel")
	}
	sell, err := sales.New(sales.Options{Store: st, Open: open, Notifier: r.said, Now: func() time.Time { return r.now }})
	if err != nil {
		t.Fatal(err)
	}
	sw, err := switches.New(st, nil)
	if err != nil {
		t.Fatal(err)
	}
	news, err := announce.New(announce.Options{Store: st, Telegram: broadcast.Telegram{Client: r.said}, Sleep: func(context.Context, time.Duration) {},
		Enabled: func(ctx context.Context) bool { return sw.On(ctx, switches.Broadcast) }})
	if err != nil {
		t.Fatal(err)
	}
	r.news = news
	keeper, err := legs.New(legs.Options{Store: st, Open: open, Now: func() time.Time { return r.now }})
	if err != nil {
		t.Fatal(err)
	}
	r.keeper = keeper
	r.h, err = web.New(web.Options{Keeper: keeper, Broadcasts: news, Store: st, Key: pub, Instance: inst, BotUsername: "my_vpn_bot",
		Open: open, Notify: r.said, Grant: sell, PublicURL: "https://shop.example.com", APIOn: true,
		Backup:  backup.Service{Store: st, Instance: inst, Now: func() time.Time { return r.now }},
		Monitor: monitor.New(monitor.Options{Panels: st.Panels, Open: open, Class: health.Class, Now: func() time.Time { return r.now }}),
		Now:     func() time.Time { return r.now }, Log: slog.New(slog.NewTextHandler(r.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureOwner(context.Background(), owner); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) sign(user int64) string {
	r.t.Helper()
	tok, err := panelv1.Sign(r.priv, panelv1.Identity{Instance: inst, TelegramID: user, IssuedAt: r.now, ExpiresAt: r.now.Add(time.Minute)})
	if err != nil {
		r.t.Fatal(err)
	}
	return tok
}

// do returns the status, the decoded body and the raw body.
func (r *rig) do(user int64, method, path string, body any) (int, map[string]any, string) {
	r.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	if user != 0 {
		req.Header.Set(panelv1.HeaderIdentity, r.sign(user))
	}
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Body.String()
}

func (r *rig) ok(user int64, method, path string, body any) map[string]any {
	r.t.Helper()
	code, out, raw := r.do(user, method, path, body)
	if code/100 != 2 {
		r.t.Fatalf("%s %s: %d %s", method, path, code, raw)
	}
	return out
}

// refused expects a failure with the status and, when given, the error code.
func (r *rig) refused(user int64, method, path string, body any, want int, wantCode string) map[string]any {
	r.t.Helper()
	code, out, raw := r.do(user, method, path, body)
	if c, _ := out["code"].(string); code != want || (wantCode != "" && c != wantCode) {
		r.t.Fatalf("%s %s: got %d %s, want %d %s", method, path, code, raw, want, wantCode)
	}
	return out
}

func (r *rig) addAdmin(id int64, p admin.Perms) {
	r.t.Helper()
	if _, err := r.st.ChangeAdmin(context.Background(), owner, id, &p); err != nil {
		r.t.Fatal(err)
	}
}

// marzban is a valid create body.
func marzban(name string) map[string]any {
	return map[string]any{"name": name, "kind": "marzban", "base_url": "https://de1.example.com:8443/", "username": "admin",
		"password": "Sup3r-Secret-pw", "token": "", "inbounds": []string{"vless"}, "enabled": true}
}

func TestOnlyAnAdminWithAValidIdentityGetsIn(t *testing.T) {
	r := setup(t)
	r.refused(0, "GET", "/api/me", nil, 403, "")
	r.refused(77, "GET", "/api/me", nil, 403, "") // signed, but no admin
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	tok, _ := panelv1.Sign(other, panelv1.Identity{Instance: inst, TelegramID: owner, IssuedAt: r.now, ExpiresAt: r.now.Add(time.Minute)})
	req := httptest.NewRequest("GET", "/api/me", nil)
	req.Header.Set(panelv1.HeaderIdentity, tok)
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatal("an identity signed by another key was accepted")
	}
	me := r.ok(owner, "GET", "/api/me", nil)
	if me["owner"] != true || me["bot_username"] != "my_vpn_bot" || me["perms"].(map[string]any)["panels"] != true {
		t.Fatal(me)
	}
}

func TestEveryEndpointChecksItsPermissionAndAnswersInPersian(t *testing.T) {
	r := setup(t)
	r.addAdmin(2, admin.Perms{}) // an admin with nothing
	cases := []struct{ method, path string }{
		{"GET", "/api/status"}, {"GET", "/api/audit"},
		{"GET", "/api/panels"}, {"POST", "/api/panels"}, {"PUT", "/api/panels/1"}, {"DELETE", "/api/panels/1"}, {"POST", "/api/panels/1/stock"},
		{"GET", "/api/locations"}, {"POST", "/api/locations"}, {"PUT", "/api/locations/1"}, {"DELETE", "/api/locations/1"},
		{"GET", "/api/categories"}, {"POST", "/api/categories"}, {"PUT", "/api/categories/1"}, {"DELETE", "/api/categories/1"},
		{"GET", "/api/products"}, {"POST", "/api/products"}, {"PUT", "/api/products/1"}, {"DELETE", "/api/products/1"},
		{"GET", "/api/settings"}, {"PUT", "/api/settings"},
		{"GET", "/api/admins"}, {"POST", "/api/admins"}, {"PATCH", "/api/admins/5"}, {"DELETE", "/api/admins/5"},
		{"GET", "/api/summary"}, {"GET", "/api/users"}, {"GET", "/api/users/7"}, {"POST", "/api/users/7/wallet"}, {"PUT", "/api/users/7/blocked"},
		{"GET", "/api/services"}, {"GET", "/api/services/export"}, {"POST", "/api/services/import"}, {"POST", "/api/services/bulk"},
		{"GET", "/api/services/1"}, {"GET", "/api/services/1/qr"}, {"POST", "/api/services/1/action"}, {"POST", "/api/users/7/services"},
		{"GET", "/api/orders"}, {"GET", "/api/payments"}, {"POST", "/api/payments/1/approve"},
		{"POST", "/api/payments/1/reject"}, {"GET", "/api/payments/1/receipt"},
		{"GET", "/api/texts"}, {"PUT", "/api/texts"}, {"DELETE", "/api/texts/welcome?version=0"}, {"POST", "/api/texts/preview"},
		{"GET", "/api/texts/welcome/history"}, {"POST", "/api/texts/welcome/restore"},
	}
	for _, c := range cases {
		out := r.refused(2, c.method, c.path, map[string]any{}, 403, "forbidden")
		if msg, _ := out["error"].(string); !strings.Contains(msg, "دسترسی") {
			t.Errorf("%s %s: the refusal is not Persian: %q", c.method, c.path, msg)
		}
	}
}

func TestABadBodyAndABadIdAreRefusedInPersian(t *testing.T) {
	r := setup(t)
	out := r.refused(owner, "POST", "/api/categories", map[string]any{"title": "x", "surprise": 1}, 400, "bad_body")
	if !strings.Contains(out["error"].(string), "درخواست") {
		t.Fatal(out)
	}
	r.refused(owner, "PUT", "/api/categories/abc", map[string]any{}, 400, "bad_id")
	r.refused(owner, "DELETE", "/api/products/0", nil, 400, "bad_id")
	r.refused(owner, "DELETE", "/api/products/999", nil, 404, "not_found")
}

func adminPerms() admin.Perms { return admin.Perms{} }

// shipped is the words as they ship, built once.
var shipped = botcopy.Default()
