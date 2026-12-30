package service

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"
	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"
	"github.com/mrjvadi/platform-sdk-go/servicekey"
	"github.com/mrjvadi/products/kit/pgstore/testdb"

	"github.com/mrjvadi/platformbots/internal/lang"
	"github.com/mrjvadi/platformbots/internal/store"
	"github.com/mrjvadi/platformbots/migrations"
)

const owner = 111

type pool struct {
	mu      sync.Mutex
	in      map[int64]bool // user
	down    bool
	covered map[int64]bool // chat
}

func (p *pool) set(f func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f()
}

func (p *pool) Check(_ context.Context, chat, user int64) (memberv1.CheckReply, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.down {
		return memberv1.CheckReply{}, errors.New("nobody is serving")
	}
	return memberv1.CheckReply{Member: p.in[user], Unverifiable: !p.covered[chat]}, nil
}

func (p *pool) Standing(_ context.Context, chat int64) (memberv1.StandingReply, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return memberv1.StandingReply{Covered: p.covered[chat] && !p.down}, nil
}

func (p *pool) Suggest(context.Context) (memberv1.SuggestReply, error) {
	return memberv1.SuggestReply{Bots: []memberv1.Suggestion{{Username: "pool_bot", AddURL: memberv1.AddURL("pool_bot")}}}, nil
}

type rig struct {
	pool *pool
	s    *Service
	h    http.Handler
	key  ed25519.PrivateKey
	now  time.Time
}

func setup(t *testing.T) *rig {
	t.Helper()
	db := testdb.New(t, testdb.Spec{Product: "platformbots", EnvOwner: "PLATFORMBOTS_TEST_OWNER_DSN", AppRole: "platformbots_app", FS: migrations.FS})
	stores := map[string]*store.Store{}
	for _, bot := range pbotv1.Bots() {
		st, err := store.Open(context.Background(), db.AppDSN, bot)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(st.Close)
		stores[bot] = st
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	words, err := lang.New(quiet)
	if err != nil {
		t.Fatal(err)
	}
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	r := &rig{pool: &pool{in: map[int64]bool{}, covered: map[int64]bool{-1001: true}}, key: key, now: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)}
	r.s, err = New(Config{Secret: "secret", PlatformKey: pub, Admins: []int64{owner}, Words: words, Log: quiet,
		Now: func() time.Time { return r.now }, Pool: r.pool}, stores)
	if err != nil {
		t.Fatal(err)
	}
	r.h = r.s.Handler(fstest.MapFS{"index.html": {Data: []byte("app")}})
	return r
}

func caller(bot string) pbotv1.Caller {
	id := pbotv1.Service(bot)
	return pbotv1.Caller{ServiceID: id, ServiceKey: servicekey.Derive("secret", id)}
}

// call asks the page API of bot as user, signed for the instance signedFor.
func (r *rig) call(t *testing.T, user int64, signedFor, method, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	token, err := panelv1.Sign(r.key, panelv1.Identity{Instance: signedFor, TelegramID: user, IssuedAt: r.now, ExpiresAt: r.now.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set(panelv1.HeaderIdentity, token)
	w := httptest.NewRecorder()
	r.h.ServeHTTP(w, req)
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestANewServiceAnswersExactlyTodaysBehaviour(t *testing.T) {
	r := setup(t)
	for _, bot := range pbotv1.Bots() {
		got, ok := r.s.config(context.Background(), bot, caller(bot))
		if !ok {
			t.Fatal(bot)
		}
		for _, key := range pbotv1.Keys(bot) {
			if got.Features[key] != pbotv1.Default(key) || got.Features[key] == startsOff(key) || got.Join {
				t.Fatalf("%s %s = %v", bot, key, got.Features[key])
			}
		}
	}
}

// startsOff names what a new service leaves off until the operator turns it on.
func startsOff(key string) bool {
	return slices.Contains([]string{pbotv1.KeyForceJoin, pbotv1.KeyRichPages}, key)
}

func TestABotReadsOnlyItsOwnSwitches(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	if _, ok := r.s.config(ctx, pbotv1.Wallet, caller(pbotv1.Ads)); ok {
		t.Fatal("adsbot read the wallet's switches")
	}
	bad := caller(pbotv1.Wallet)
	bad.ServiceKey = "no"
	if _, ok := r.s.config(ctx, pbotv1.Wallet, bad); ok {
		t.Fatal("a wrong key was accepted")
	}
}

func TestOnlyAnOperatorOfThatPageChangesASwitch(t *testing.T) {
	r := setup(t)
	const path = "/b/wallet/api/features/transfer"
	if code, _ := r.call(t, owner, "platform-ads", "PUT", path, `{"value":"0"}`); code != http.StatusUnauthorized {
		t.Fatal("a token for another bot", code)
	}
	if code, _ := r.call(t, 222, "platform-wallet", "PUT", path, `{"value":"0"}`); code != http.StatusForbidden {
		t.Fatal("not an admin", code)
	}
	if code, _ := r.call(t, owner, "platform-wallet", "PUT", path, `{"value":"0"}`); code != http.StatusOK {
		t.Fatal(code)
	}
	got, _ := r.s.config(context.Background(), pbotv1.Wallet, caller(pbotv1.Wallet))
	if got.Features["transfer"] || !got.Features["withdraw"] {
		t.Fatalf("%v", got.Features)
	}
	// the other bots are untouched
	other, _ := r.s.config(context.Background(), pbotv1.Ads, caller(pbotv1.Ads))
	if !other.Features["active"] {
		t.Fatal(other)
	}
	_, o := r.call(t, owner, "platform-wallet", "GET", "/b/wallet/api/overview", "")
	if o["switched_off"] != 1.0 || o["active"] != true {
		t.Fatal(o)
	}
}

func TestEveryBotsPageListsItsSwitchesInTwoLanguages(t *testing.T) {
	r := setup(t)
	for _, bot := range pbotv1.Bots() {
		for _, lang := range []string{"fa", "en"} {
			code, out := r.call(t, owner, PanelInstance(bot), "GET", "/b/"+bot+"/api/features?lang="+lang, "")
			items, _ := out["items"].([]any)
			if code != 200 || len(items) != len(pbotv1.Keys(bot)) {
				t.Fatal(bot, lang, code, out)
			}
			for _, it := range items {
				m := it.(map[string]any)
				if m["fa"] == "" || m["help_fa"] == "" || strings.HasPrefix(m["fa"].(string), "feature.") {
					t.Fatal(bot, lang, m)
				}
			}
		}
	}
}

// A stopped wallet bot still takes withdrawals; its "active" switch must say
// so and name the switch that closes them.
func TestOnlyTheWalletsActiveSwitchSpeaksOfWithdrawal(t *testing.T) {
	words, err := lang.New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	for _, bot := range pbotv1.Bots() {
		f := Catalogue(words, bot)[0]
		for _, text := range []string{f.HelpFa, f.Warn} {
			if !strings.Contains(text, "«پیام همگانی»") {
				t.Fatalf("%s: a stopped bot still sends broadcasts: %q", bot, text)
			}
			if said := strings.Contains(text, "برداشت"); said != (bot == pbotv1.Wallet) || said != strings.Contains(text, "«برداشت تازه»") {
				t.Fatalf("%s %s: %q", bot, f.Key, text)
			}
		}
	}
}

func TestARealStartClearsTheHistoryMark(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	body := `{"users":[{"id":5,"first":"2026-10-01T00:00:00Z","last":"2026-11-01T00:00:00Z"},{"id":6,"first":"2026-10-02T00:00:00Z","last":"2026-10-02T00:00:00Z"}]}`
	if code, out := r.call(t, owner, "platform-wallet", "POST", "/b/wallet/api/history", body); code != 200 || out["added"] != 2.0 {
		t.Fatal(code, out)
	}
	r.s.seen(ctx, pbotv1.Wallet, pbotv1.Seen{Caller: caller(pbotv1.Wallet), User: 5})
	r.s.seen(ctx, pbotv1.Wallet, pbotv1.Seen{Caller: caller(pbotv1.Wallet), User: 7})
	// another bot cannot write here
	r.s.seen(ctx, pbotv1.Wallet, pbotv1.Seen{Caller: caller(pbotv1.Ads), User: 8})
	_, o := r.call(t, owner, "platform-wallet", "GET", "/b/wallet/api/overview", "")
	c := o["counts"].(map[string]any)
	if c["users"] != 2.0 || c["history"] != 1.0 || c["active_30d"] != 2.0 {
		t.Fatal(c)
	}
	// importing again neither adds nor marks a real user
	if _, out := r.call(t, owner, "platform-wallet", "POST", "/b/wallet/api/history", body); out["added"] != 0.0 {
		t.Fatal(out)
	}
	_, live := r.call(t, owner, "platform-wallet", "GET", "/b/wallet/api/users", "")
	_, past := r.call(t, owner, "platform-wallet", "GET", "/b/wallet/api/users?group=history", "")
	if live["total"] != 2.0 || past["total"] != 1.0 {
		t.Fatal(live, past)
	}
	_, one := r.call(t, owner, "platform-wallet", "GET", "/b/wallet/api/users?q=6", "")
	if one["total"] != 1.0 {
		t.Fatal(one)
	}
	_, other := r.call(t, owner, "platform-ads", "GET", "/b/ads/api/users", "")
	if other["total"] != 0.0 || other["items"] == nil {
		t.Fatal(other)
	}
}

// The older records of the ads bot know no times: they are shown as unknown,
// and the first real use is then the first time seen.
func TestAnUnknownTimeFromHistoryIsNeverADate(t *testing.T) {
	r := setup(t)
	body := `{"users":[{"id":5,"first":"0001-01-01T00:00:00Z","last":"0001-01-01T00:00:00Z"}]}`
	if code, out := r.call(t, owner, "platform-ads", "POST", "/b/ads/api/history", body); code != 200 || out["added"] != 1.0 {
		t.Fatal(code, out)
	}
	first := func(group string) map[string]any {
		_, o := r.call(t, owner, "platform-ads", "GET", "/b/ads/api/users?group="+group, "")
		return o["items"].([]any)[0].(map[string]any)
	}
	if u := first("history"); u["first_seen"] != nil || u["last_seen"] != nil {
		t.Fatal(u)
	}
	r.s.seen(context.Background(), pbotv1.Ads, pbotv1.Seen{Caller: caller(pbotv1.Ads), User: 5})
	u := first("live")
	at := r.now.Format(time.RFC3339)
	if u["first_seen"] == nil || u["last_seen"] == nil || !strings.HasPrefix(u["first_seen"].(string), at[:10]) {
		t.Fatal(u)
	}
}
