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
	"testing"
	"time"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/member/internal/admin"
	"github.com/mrjvadi/products/member/internal/settings"
	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/testdb"
	"github.com/mrjvadi/products/member/internal/web"
)

const (
	hexKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	owner  = int64(1)
	inst   = "inst_M"
)

type fakeRecheck struct {
	st  *store.Store
	err error
}

func (f fakeRecheck) Recheck(ctx context.Context, chat int64) (store.Channel, error) {
	if f.err != nil {
		return store.Channel{}, f.err
	}
	return f.st.Channel(ctx, chat)
}

type rig struct {
	t    *testing.T
	h    *web.Handler
	st   *store.Store
	priv ed25519.PrivateKey
	now  time.Time
	rc   *fakeRecheck
}

func setup(t *testing.T) *rig {
	t.Helper()
	db := testdb.New(t)
	st, err := store.Open(context.Background(), db.AppDSN, inst)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	box, _ := secretbox.New(hexKey)
	r := &rig{t: t, st: st, priv: priv, now: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC), rc: &fakeRecheck{st: st}}
	r.h, err = web.New(web.Options{Words: newWords(t, st), Store: st, Rechecker: r.rc, Links: link.NewPGStore(st.Pool(), box),
		Self: link.Self{Address: link.AddressOf(inst), Product: "member", Username: func() string { return "my_member_bot" }},
		Key:  pub, Instance: inst, BotUsername: "my_member_bot", BusUp: func() bool { return true },
		Now: func() time.Time { return r.now }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureOwner(context.Background(), owner); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) do(user int64, method, path string, body any) (int, map[string]any) {
	r.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	if user != 0 {
		tok, err := panelv1.Sign(r.priv, panelv1.Identity{Instance: inst, TelegramID: user, IssuedAt: r.now, ExpiresAt: r.now.Add(time.Minute)})
		if err != nil {
			r.t.Fatal(err)
		}
		req.Header.Set(panelv1.HeaderIdentity, tok)
	}
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (r *rig) ok(user int64, method, path string, body any) map[string]any {
	r.t.Helper()
	code, out := r.do(user, method, path, body)
	if code/100 != 2 {
		r.t.Fatalf("%s %s: %d %v", method, path, code, out)
	}
	return out
}

func (r *rig) refused(user int64, method, path string, body any, want int, wantErr string) {
	r.t.Helper()
	code, out := r.do(user, method, path, body)
	if e, _ := out["error"].(string); code != want || (wantErr != "" && e != wantErr) {
		r.t.Fatalf("%s %s: got %d %v, want %d %s", method, path, code, out, want, wantErr)
	}
}

// addAdmin makes someone an admin directly in the store.
func (r *rig) addAdmin(id int64, p admin.Perms) {
	r.t.Helper()
	if _, err := r.st.ChangeAdmin(context.Background(), owner, id, &p); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) addChannel(chat int64, ok bool) {
	r.t.Helper()
	reason := ""
	if !ok {
		reason = "removed"
	}
	if _, err := r.st.Observe(context.Background(), store.Observation{ChatID: chat, Title: "Chan", OK: ok, Reason: reason, By: owner, At: r.now}); err != nil {
		r.t.Fatal(err)
	}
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
}

func TestMeShowsPermissionsAndBus(t *testing.T) {
	r := setup(t)
	me := r.ok(owner, "GET", "/api/me", nil)
	if me["owner"] != true || me["bus"] != true || me["bot_username"] != "my_member_bot" {
		t.Fatal(me)
	}
	r.addAdmin(2, admin.Perms{Stats: true})
	me = r.ok(2, "GET", "/api/me", nil)
	if me["owner"] == true || me["perms"].(map[string]any)["admins"] != false || me["perms"].(map[string]any)["stats"] != true {
		t.Fatal(me)
	}
}

func TestEveryEndpointChecksItsPermission(t *testing.T) {
	r := setup(t)
	r.addAdmin(2, admin.Perms{}) // an admin with nothing
	r.addChannel(-100, true)
	cases := []struct{ method, path string }{
		{"GET", "/api/status"}, {"GET", "/api/dashboard"}, {"GET", "/api/stats"},
		{"PATCH", "/api/channels/-100"}, {"POST", "/api/channels/-100/recheck"},
		{"GET", "/api/admins"}, {"POST", "/api/admins"}, {"PATCH", "/api/admins/5"}, {"DELETE", "/api/admins/5"},
		{"GET", "/api/settings"}, {"PUT", "/api/settings"},
		{"GET", "/api/links"}, {"GET", "/api/links/self"}, {"POST", "/api/links"}, {"DELETE", "/api/links/abc"},
	}
	for _, c := range cases {
		r.refused(2, c.method, c.path, map[string]any{}, 403, "")
	}
	r.ok(2, "GET", "/api/channels", nil) // the list is for every admin
}

func TestChannelsListPatchAndRecheck(t *testing.T) {
	r := setup(t)
	r.addChannel(-100, true)
	r.addChannel(-200, false)
	_ = r.st.Bump(context.Background(), r.now, -100, store.KindJoined, "")
	items := r.ok(owner, "GET", "/api/channels", nil)["items"].([]any)
	if len(items) != 2 {
		t.Fatal(items)
	}
	first := items[1].(map[string]any)
	if first["chat_id"].(float64) != -100 || first["accept_requests"] != true || first["today"].(map[string]any)["joined"].(float64) != 1 {
		t.Fatal(first)
	}
	if items[0].(map[string]any)["state"] != "lost" || items[0].(map[string]any)["reason"] != "removed" {
		t.Fatal(items[0])
	}
	ch := r.ok(owner, "PATCH", "/api/channels/-100", map[string]any{"accept_requests": false})["channel"].(map[string]any)
	if ch["accept_requests"] != false {
		t.Fatal(ch)
	}
	r.refused(owner, "PATCH", "/api/channels/-100", map[string]any{}, 400, "invalid")
	r.refused(owner, "PATCH", "/api/channels/-999", map[string]any{"accept_requests": true}, 404, "not_found")
	r.ok(owner, "POST", "/api/channels/-100/recheck", nil)
	r.rc.err = errors.New("telegram down")
	r.refused(owner, "POST", "/api/channels/-100/recheck", nil, 502, "telegram_unavailable")
	r.rc.err = store.ErrNotFound
	r.refused(owner, "POST", "/api/channels/-100/recheck", nil, 404, "not_found")
}

func TestDashboardCountsAndThirtyDaysFromTheCounters(t *testing.T) {
	r := setup(t)
	r.addChannel(-100, true)
	r.addChannel(-200, false)
	ctx := context.Background()
	_ = r.st.Bump(ctx, r.now, -100, store.KindJoined, "ads")
	_ = r.st.Bump(ctx, r.now, -100, store.KindLeft, "")
	_ = r.st.Bump(ctx, r.now.AddDate(0, 0, -3), -100, store.KindJoined, "")
	d := r.ok(owner, "GET", "/api/dashboard", nil)
	ch := d["channels"].(map[string]any)
	if ch["total"].(float64) != 2 || ch["ok"].(float64) != 1 || ch["lost"].(float64) != 1 || d["bus"] != true {
		t.Fatal(d)
	}
	days := d["days"].([]any)
	if len(days) != 30 || days[29].(map[string]any)["joined"].(float64) != 1 || days[26].(map[string]any)["joined"].(float64) != 1 {
		t.Fatal(days)
	}
	if d["today"].(map[string]any)["left"].(float64) != 1 {
		t.Fatal(d["today"])
	}
	att := d["attention"].([]any)
	if len(att) != 1 || att[0].(map[string]any)["kind"] != "channel_lost" {
		t.Fatal(att)
	}
}

func TestStatsPerLinkNameAndPerChannel(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	_ = r.st.Bump(ctx, r.now, -100, store.KindJoined, "ads")
	_ = r.st.Bump(ctx, r.now, -200, store.KindJoined, "ads")
	all := r.ok(owner, "GET", "/api/stats?days=7", nil)
	if len(all["days"].([]any)) != 7 || all["totals"].(map[string]any)["joined"].(float64) != 2 || len(all["links"].([]any)) != 2 {
		t.Fatal(all)
	}
	one := r.ok(owner, "GET", "/api/stats?days=7&chat=-100", nil)
	if one["totals"].(map[string]any)["joined"].(float64) != 1 || len(one["links"].([]any)) != 1 {
		t.Fatal(one)
	}
	r.refused(owner, "GET", "/api/stats?chat=5", nil, 400, "invalid")
}

// Audit defect 9: changing and removing follow the same rule, in both directions.
func TestAManagerCannotChangeOrRemoveAnAdminWhoHoldsMore(t *testing.T) {
	r := setup(t)
	r.addAdmin(2, admin.Perms{Admins: true, Channels: true})
	r.addAdmin(3, admin.Perms{Settings: true})
	r.addAdmin(4, admin.Perms{Channels: true})

	r.refused(2, "PATCH", "/api/admins/3", map[string]any{"perms": map[string]any{"settings": false}}, 403, "cannot_change")
	r.refused(2, "DELETE", "/api/admins/3", nil, 403, "cannot_change")
	r.refused(2, "POST", "/api/admins", map[string]any{"telegram_id": 9, "perms": map[string]any{"bots": true}}, 403, "cannot_change")
	r.refused(2, "PATCH", "/api/admins/4", map[string]any{"perms": map[string]any{"bots": true}}, 403, "cannot_change")
	r.refused(2, "PATCH", "/api/admins/1", map[string]any{"perms": map[string]any{"stats": false}}, 400, "owner_fixed")
	r.refused(2, "DELETE", "/api/admins/1", nil, 400, "owner_fixed")
	r.refused(2, "DELETE", "/api/admins/2", nil, 400, "not_yourself")

	// what the stronger admin held is untouched
	if a, _ := r.st.Admin(context.Background(), 3); a.Perms != (admin.Perms{Settings: true}) {
		t.Fatal(a)
	}
	// what they may do
	r.ok(2, "PATCH", "/api/admins/4", map[string]any{"perms": map[string]any{"channels": false}})
	r.ok(2, "DELETE", "/api/admins/4", nil)
	r.refused(2, "DELETE", "/api/admins/4", nil, 404, "not_found")
	made := r.ok(2, "POST", "/api/admins", map[string]any{"telegram_id": 9, "perms": map[string]any{"channels": true}})["admin"].(map[string]any)
	if made["telegram_id"].(float64) != 9 {
		t.Fatal(made)
	}
	r.refused(2, "POST", "/api/admins", map[string]any{"telegram_id": 9}, 409, "exists")
	r.refused(2, "POST", "/api/admins", map[string]any{"telegram_id": -1}, 400, "invalid")
}

func TestTheOwnerManagesAdminsFreely(t *testing.T) {
	r := setup(t)
	r.addAdmin(2, admin.Full())
	r.ok(owner, "PATCH", "/api/admins/2", map[string]any{"perms": map[string]any{"admins": false}})
	r.ok(owner, "DELETE", "/api/admins/2", nil)
	if items := r.ok(owner, "GET", "/api/admins", nil)["items"].([]any); len(items) != 1 {
		t.Fatal(items)
	}
}

func TestSettingsValidateAllBeforeWritingAny(t *testing.T) {
	r := setup(t)
	items := r.ok(owner, "GET", "/api/settings", nil)["items"].([]any)
	if len(items) != len(settings.All()) || items[0].(map[string]any)["on"] != true {
		t.Fatal(items)
	}
	r.refused(owner, "PUT", "/api/settings", map[string]any{"values": map[string]string{settings.KeyNotify: "0", "nope": "1"}}, 400, "invalid")
	if m, _ := r.st.Settings(context.Background()); len(m) != 0 {
		t.Fatal("a refused batch changed something", m)
	}
	out := r.ok(owner, "PUT", "/api/settings", map[string]any{"values": map[string]string{settings.KeyNotify: "0"}})
	if out["items"].([]any)[0].(map[string]any)["on"] != false {
		t.Fatal(out)
	}
	r.refused(owner, "PUT", "/api/settings", map[string]any{"values": map[string]string{}}, 400, "invalid")
}

func TestPairingRoutesAreMountedAndNeedTheBotsPermission(t *testing.T) {
	r := setup(t)
	self := r.ok(owner, "GET", "/api/links/self", nil)
	if self["address"] != link.AddressOf(inst) || self["product"] != "member" {
		t.Fatal(self)
	}
	if items := r.ok(owner, "GET", "/api/links", nil)["items"].([]any); len(items) != 0 {
		t.Fatal(items)
	}
	// Connecting bots is the "bots" page's job; settings alone is not enough.
	r.addAdmin(2, admin.Perms{Settings: true})
	r.refused(2, "GET", "/api/links", nil, 403, "")
	r.addAdmin(3, admin.Perms{Bots: true})
	r.ok(3, "GET", "/api/links", nil)
}
