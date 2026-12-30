package web_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	guardv1 "github.com/mrjvadi/platform-contracts/guard/v1"
	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/guardian/internal/admin"
	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/guardian/internal/testdb"
	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/guardian/internal/web"
	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/memberlink/memberlinktest"
	"github.com/mrjvadi/products/kit/secretbox"
)

const (
	hexKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	ownerU = int64(1)
	botID  = int64(999)
)

type fakeMsg struct {
	chats   map[string]tg.Chat
	members map[int64]string // chat -> bot status
}

func (f fakeMsg) GetChat(_ context.Context, ref string) (tg.Chat, error) {
	if c, ok := f.chats[ref]; ok {
		return c, nil
	}
	return tg.Chat{}, &tg.APIError{Method: "getChat", Code: 400, Description: "chat not found"}
}
func (f fakeMsg) GetChatMember(_ context.Context, chat, user int64) (tg.ChatMember, error) {
	if user != botID {
		panic("asked about someone other than the bot")
	}
	st, ok := f.members[chat]
	if !ok {
		return tg.ChatMember{}, &tg.APIError{Method: "getChatMember", Code: 403, Description: "Forbidden: bot is not a member"}
	}
	return tg.ChatMember{Status: st, CanInviteUsers: true}, nil
}
func (f fakeMsg) CreateChatInviteLink(_ context.Context, chat int64, _ tg.InviteLinkOpts) (tg.ChatInviteLink, error) {
	return tg.ChatInviteLink{InviteLink: "https://t.me/+invite" + strconv.FormatInt(-chat, 10)}, nil
}

// swap is a Messenger a test may replace after the panel is built.
type swap struct{ web.Messenger }

type rig struct {
	tg   *swap
	t    *testing.T
	h    *web.Handler
	st   *store.Store
	priv ed25519.PrivateKey
	box  *secretbox.Box
	msg  fakeMsg
	now  time.Time
}

func setup(t *testing.T) *rig {
	t.Helper()
	db := testdb.New(t)
	st, err := store.Open(context.Background(), db.AppDSN, "inst_G")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	box, _ := secretbox.New(hexKey)
	r := &rig{t: t, st: st, priv: priv, box: box, now: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC),
		msg: fakeMsg{chats: map[string]tg.Chat{
			"@pubchan":   {ID: -1001, Type: "channel", Title: "Public", Username: "pubchan"},
			"-1002":      {ID: -1002, Type: "supergroup", Title: "Private"},
			"@notadmin":  {ID: -1003, Type: "channel", Title: "Not admin", Username: "notadmin"},
			"@someoneyo": {ID: 5, Type: "private"},
		}, members: map[int64]string{-1001: "administrator", -1002: "creator"}}}
	r.msg.members[-1003] = "member"
	r.msg.chats["-1001"] = r.msg.chats["@pubchan"]
	r.msg.chats["-1003"] = r.msg.chats["@notadmin"]
	r.tg = &swap{r.msg}
	r.h, err = web.New(web.Options{Words: newWords(t, st), Store: st, Key: pub, Instance: "inst_G", BotUsername: "my_guard_bot", BotID: botID, Box: box, Messenger: r.tg, Links: memberlinktest.NewMemStore(), Self: link.Self{Address: link.AddressOf("g"), Product: "guardian"},
		Now: func() time.Time { return r.now }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureOwner(context.Background(), ownerU); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) do(user int64, method, path string, body any) (int, map[string]any, http.Header) {
	r.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, path, rd)
	if user != 0 {
		tok, err := panelv1.Sign(r.priv, panelv1.Identity{Instance: "inst_G", TelegramID: user, IssuedAt: r.now, ExpiresAt: r.now.Add(time.Minute)})
		if err != nil {
			r.t.Fatal(err)
		}
		req.Header.Set(panelv1.HeaderIdentity, tok)
	}
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out, rec.Header()
}

func (r *rig) ok(user int64, method, path string, body any) map[string]any {
	r.t.Helper()
	code, out, _ := r.do(user, method, path, body)
	if code/100 != 2 {
		r.t.Fatalf("%s %s: %d %v", method, path, code, out)
	}
	return out
}

func (r *rig) status(user int64, method, path string, body any) (int, string) {
	r.t.Helper()
	code, out, _ := r.do(user, method, path, body)
	e, _ := out["error"].(string)
	return code, e
}

func TestIdentityAndPermissions(t *testing.T) {
	r := setup(t)
	if c, _ := r.status(0, "GET", "/api/me", nil); c != 403 {
		t.Fatal("no identity accepted", c)
	}
	// forged by another key
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	tok, _ := panelv1.Sign(other, panelv1.Identity{Instance: "inst_G", TelegramID: ownerU, IssuedAt: r.now, ExpiresAt: r.now.Add(time.Minute)})
	req := httptest.NewRequest("GET", "/api/me", nil)
	req.Header.Set(panelv1.HeaderIdentity, tok)
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatal("forged identity accepted")
	}
	// another bot's token
	tok, _ = panelv1.Sign(r.priv, panelv1.Identity{Instance: "inst_OTHER", TelegramID: ownerU, IssuedAt: r.now, ExpiresAt: r.now.Add(time.Minute)})
	req = httptest.NewRequest("GET", "/api/me", nil)
	req.Header.Set(panelv1.HeaderIdentity, tok)
	rec = httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatal("token for another instance accepted")
	}
	// a real person who is not an admin
	if c, _ := r.status(77, "GET", "/api/me", nil); c != 403 {
		t.Fatal(c)
	}
	me := r.ok(ownerU, "GET", "/api/me", nil)
	if me["owner"] != true || me["bot_username"] != "my_guard_bot" {
		t.Fatal(me)
	}
	// a limited admin
	_, _ = r.st.ChangeAdmin(context.Background(), ownerU, 5, &admin.Perms{ViewStats: true})
	for _, c := range []struct{ m, p string }{
		{"POST", "/api/targets"}, {"POST", "/api/codes"}, {"POST", "/api/locks"}, {"PUT", "/api/settings"},
		{"GET", "/api/users"}, {"POST", "/api/users/9/ban"}, {"GET", "/api/admins"}, {"PUT", "/api/admins/9"},
		{"PATCH", "/api/targets/1"}, {"DELETE", "/api/codes/1"}, {"POST", "/api/targets/1/rotate"}, {"POST", "/api/locks/1/check"},
	} {
		if code, e := r.status(5, c.m, c.p, map[string]any{}); code != 403 {
			t.Errorf("%s %s: %d %s", c.m, c.p, code, e)
		}
	}
	if c, _ := r.status(5, "GET", "/api/stats", nil); c != 200 {
		t.Fatal(c)
	}
	if c, _ := r.status(5, "GET", "/api/targets", nil); c != 200 {
		t.Fatal("any admin may read targets", c)
	}
	// unknown fields are an error
	if c, _ := r.status(ownerU, "PATCH", "/api/targets/1", map[string]any{"enabled": true, "evil": 1}); c != 400 {
		t.Fatal(c)
	}
	if c, _ := r.status(ownerU, "GET", "/api/nope", nil); c != 404 {
		t.Fatal(c)
	}
}

func TestTargetPairingFlow(t *testing.T) {
	r := setup(t)
	out := r.ok(ownerU, "POST", "/api/targets", map[string]any{"kind": "uploader", "label": "Files", "bot_username": "@Files_Up_Bot", "instance": "inst-up-1"})
	tgt := out["target"].(map[string]any)
	id := int64(tgt["id"].(float64))
	if tgt["connected"] != false || tgt["bot_username"] != "files_up_bot" {
		t.Fatal(tgt)
	}
	p := out["pairing"].(map[string]any)
	if p["guardian_username"] != "my_guard_bot" || p["key_id"].(float64) != 1 {
		t.Fatal(p)
	}
	raw, err := base64.RawURLEncoding.DecodeString(p["key"].(string))
	if err != nil || len(raw) != 32 {
		t.Fatal(err, len(raw))
	}
	// the pasteable code carries the same key
	pc, err := guardv1.ParsePairing(p["code"].(string))
	if err != nil || pc.Guardian != "my_guard_bot" || !bytes.Equal(pc.Key[:], raw) {
		t.Fatal(pc, err)
	}
	// secrets are never cached
	_, _, h := r.do(ownerU, "POST", "/api/targets/"+strconv.FormatInt(id, 10)+"/pairing", nil)
	if h.Get("Cache-Control") != "no-store" {
		t.Fatal("pairing is cacheable")
	}
	// retry before it is connected returns the same key
	again := r.ok(ownerU, "POST", "/api/targets/"+strconv.FormatInt(id, 10)+"/pairing", nil)["pairing"].(map[string]any)
	if again["key"] != p["key"] {
		t.Fatal("retry gave a different key")
	}
	// the list never carries a key
	body, _ := json.Marshal(r.ok(ownerU, "GET", "/api/targets", nil))
	if strings.Contains(string(body), p["key"].(string)) || strings.Contains(string(body), "GP1.") {
		t.Fatal("key in the list")
	}
	// delivered
	c := r.ok(ownerU, "POST", "/api/targets/"+strconv.FormatInt(id, 10)+"/connected", nil)["target"].(map[string]any)
	if c["connected"] != true {
		t.Fatal(c)
	}
	// once connected the key is not shown again
	if code, e := r.status(ownerU, "POST", "/api/targets/"+strconv.FormatInt(id, 10)+"/pairing", nil); code != 409 || e != "already_connected" {
		t.Fatal(code, e)
	}
	// rotate: new key id, not connected again
	rot := r.ok(ownerU, "POST", "/api/targets/"+strconv.FormatInt(id, 10)+"/rotate", nil)
	if rot["target"].(map[string]any)["connected"] != false || rot["pairing"].(map[string]any)["key_id"].(float64) != 2 || rot["pairing"].(map[string]any)["key"] == p["key"] {
		t.Fatal(rot)
	}
	// a ticket made with the delivered key verifies on the "uploader" side
	_, k, _ := r.st.TargetKey(context.Background(), r.box, id)
	ticket, _ := guardv1.Sign(k, guardv1.Claims{KeyID: 2, Expires: r.now.Add(time.Minute), UserID: 5, Target: "files_up_bot", Slug: "x"})
	nk, _ := base64.RawURLEncoding.DecodeString(rot["pairing"].(map[string]any)["key"].(string))
	var key guardv1.Key
	copy(key[:], nk)
	if _, err := guardv1.Verify(ticket, func(uint16) (guardv1.Key, bool) { return key, true }, r.now, 5, "files_up_bot"); err != nil {
		t.Fatal("the key handed to the browser does not verify the guardian's tickets:", err)
	}
	// duplicates, bad input, external, patch, delete
	if code, e := r.status(ownerU, "POST", "/api/targets", map[string]any{"kind": "uploader", "label": "x", "bot_username": "files_up_bot", "instance": "i2"}); code != 409 || e != "conflict" {
		t.Fatal(code, e)
	}
	if code, e := r.status(ownerU, "POST", "/api/targets", map[string]any{"kind": "uploader", "label": "x", "bot_username": "bad name", "instance": "i2"}); code != 400 || e != "invalid" {
		t.Fatal(code, e)
	}
	if code, _ := r.status(ownerU, "POST", "/api/targets", map[string]any{"kind": "other"}); code != 400 {
		t.Fatal(code)
	}
	ext := r.ok(ownerU, "POST", "/api/targets", map[string]any{"kind": "external", "label": "Other", "bot_username": "t.me/other_bot"})
	if ext["pairing"] != nil || ext["target"].(map[string]any)["connected"] != true {
		t.Fatal(ext)
	}
	eid := strconv.FormatInt(int64(ext["target"].(map[string]any)["id"].(float64)), 10)
	if code, _ := r.status(ownerU, "POST", "/api/targets/"+eid+"/pairing", nil); code != 400 {
		t.Fatal("an external target has no pairing", code)
	}
	r.ok(ownerU, "PATCH", "/api/targets/"+eid, map[string]any{"label": "Renamed", "enabled": false})
	got := r.ok(ownerU, "GET", "/api/targets", nil)["items"].([]any)
	if len(got) != 2 {
		t.Fatal(got)
	}
	r.ok(ownerU, "DELETE", "/api/targets/"+eid, nil)
	if code, _ := r.status(ownerU, "DELETE", "/api/targets/"+eid, nil); code != 404 {
		t.Fatal(code)
	}
}

func TestNoEncryptionKeyRefusesKeys(t *testing.T) {
	r := setup(t)
	h, _ := web.New(web.Options{Words: newWords(r.t, r.st), Store: r.st, Key: r.priv.Public().(ed25519.PublicKey), Instance: "inst_G", BotUsername: "g_bot_x", Box: &secretbox.Box{}, Now: func() time.Time { return r.now }})
	r.h = h
	if code, e := r.status(ownerU, "POST", "/api/targets", map[string]any{"kind": "uploader", "label": "x", "bot_username": "files_up_bot", "instance": "i"}); code != 503 || e != "no_key" {
		t.Fatal(code, e)
	}
	// external targets need no key
	r.ok(ownerU, "POST", "/api/targets", map[string]any{"kind": "external", "label": "x", "bot_username": "other_bot"})
}

func TestCodes(t *testing.T) {
	r := setup(t)
	up := r.ok(ownerU, "POST", "/api/targets", map[string]any{"kind": "uploader", "label": "Files", "bot_username": "files_up_bot", "instance": "i1"})["target"].(map[string]any)
	tid := int64(up["id"].(float64))
	// bulk
	out := r.ok(ownerU, "POST", "/api/codes", map[string]any{"target_id": tid, "items": []map[string]string{{"slug": "film-1", "title": "Film"}, {"slug": "film-2", "title": "Film 2"}}})
	items := out["items"].([]any)
	if len(items) != 2 {
		t.Fatal(out)
	}
	c0 := items[0].(map[string]any)
	if !strings.HasPrefix(c0["link"].(string), "https://t.me/my_guard_bot?start=") || strings.Contains(c0["link"].(string), "film") || c0["created"] != true {
		t.Fatal("the uploader slug leaks into the link or no link", c0)
	}
	// again: same codes, created=false
	again := r.ok(ownerU, "POST", "/api/codes", map[string]any{"target_id": tid, "items": []map[string]string{{"slug": "film-1"}}})["items"].([]any)[0].(map[string]any)
	if again["code"] != c0["code"] || again["created"] != false {
		t.Fatal(again)
	}
	// custom code
	cc := r.ok(ownerU, "POST", "/api/codes", map[string]any{"target_id": tid, "code": "summer-1", "items": []map[string]string{{"slug": "film-3"}}})["items"].([]any)[0].(map[string]any)
	if cc["code"] != "summer-1" {
		t.Fatal(cc)
	}
	if code, e := r.status(ownerU, "POST", "/api/codes", map[string]any{"target_id": tid, "code": "summer-1", "items": []map[string]string{{"slug": "x"}}}); code != 409 {
		t.Fatal(code, e)
	}
	if code, _ := r.status(ownerU, "POST", "/api/codes", map[string]any{"target_id": tid, "code": "abcd", "items": []map[string]string{{"slug": "a"}, {"slug": "b"}}}); code != 400 {
		t.Fatal("custom code with two items", code)
	}
	if code, e := r.status(ownerU, "POST", "/api/codes", map[string]any{"target_id": tid, "items": []map[string]string{{"slug": "Bad Slug"}}}); code != 400 || e != "invalid" {
		t.Fatal(code, e)
	}
	if code, _ := r.status(ownerU, "POST", "/api/codes", map[string]any{"target_id": 9999, "items": []map[string]string{{"slug": "a"}}}); code != 404 {
		t.Fatal(code)
	}
	// list, search, page
	list := r.ok(ownerU, "GET", "/api/codes?q=film&limit=2", nil)
	if list["total"].(float64) != 3 || len(list["items"].([]any)) != 2 {
		t.Fatal(list)
	}
	if l := r.ok(ownerU, "GET", "/api/codes?q=%25", nil); l["total"].(float64) != 0 {
		t.Fatal("% matched everything")
	}
	// K3: re-point, same link
	id := strconv.FormatInt(int64(c0["id"].(float64)), 10)
	p := r.ok(ownerU, "PATCH", "/api/codes/"+id, map[string]any{"slug": "film-9"})["code"].(map[string]any)
	if p["code"] != c0["code"] || p["link"] != c0["link"] || p["slug"] != "film-9" {
		t.Fatal(p)
	}
	r.ok(ownerU, "DELETE", "/api/codes/"+id, nil)
	if code, _ := r.status(ownerU, "DELETE", "/api/codes/"+id, nil); code != 404 {
		t.Fatal(code)
	}
}

func TestLocks(t *testing.T) {
	r := setup(t)
	pub := r.ok(ownerU, "POST", "/api/locks", map[string]any{"ref": "https://t.me/pubchan"})["lock"].(map[string]any)
	if pub["title"] != "Public" || pub["url"] != "https://t.me/+invite1001" || pub["chat_id"].(float64) != -1001 {
		t.Fatal(pub)
	}
	priv := r.ok(ownerU, "POST", "/api/locks", map[string]any{"ref": "-1002", "title": "VIP"})["lock"].(map[string]any)
	if priv["title"] != "VIP" || !strings.HasPrefix(priv["url"].(string), "https://t.me/+invite") {
		t.Fatal("a private channel gets an invite link", priv)
	}
	for _, c := range []struct {
		ref, want string
	}{{"@notadmin", "not_admin"}, {"@nosuchchan", "no_chat"}, {"@someoneyo", "not_a_chat"}, {"nonsense", "invalid"}, {"https://t.me/+abcdef", "invalid"}} {
		if code, e := r.status(ownerU, "POST", "/api/locks", map[string]any{"ref": c.ref}); code != 400 || e != c.want {
			t.Errorf("%s: %d %s, want %s", c.ref, code, e, c.want)
		}
	}
	if code, e := r.status(ownerU, "POST", "/api/locks", map[string]any{"ref": "@pubchan"}); code != 409 {
		t.Fatal(code, e)
	}
	// live check follows reality
	id := strconv.FormatInt(int64(pub["id"].(float64)), 10)
	if c := r.ok(ownerU, "POST", "/api/locks/"+id+"/check", nil); c["ok"] != true || c["result"] != "ok" {
		t.Fatal(c)
	}
	r.msg.members[-1001] = "member" // the bot was demoted
	if c := r.ok(ownerU, "POST", "/api/locks/"+id+"/check", nil); c["ok"] != false || c["result"] != "not_admin" {
		t.Fatal(c)
	}
	delete(r.msg.members, -1001) // removed from the channel
	if c := r.ok(ownerU, "POST", "/api/locks/"+id+"/check", nil); c["result"] != "not_admin" {
		t.Fatal(c)
	}
	if code, _ := r.status(ownerU, "POST", "/api/locks/999/check", nil); code != 404 {
		t.Fatal(code)
	}
	r.ok(ownerU, "PATCH", "/api/locks/"+id, map[string]any{"active": false, "title": "Renamed"})
	items := r.ok(ownerU, "GET", "/api/locks", nil)["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["active"] != false {
		t.Fatal(items)
	}
	r.ok(ownerU, "DELETE", "/api/locks/"+id, nil)
}

func TestSettings(t *testing.T) {
	r := setup(t)
	list := r.ok(ownerU, "GET", "/api/settings", nil)["items"].([]any)
	if len(list) != len(texts.All()) {
		t.Fatal(len(list))
	}
	r.ok(ownerU, "PUT", "/api/settings", map[string]any{"values": map[string]string{texts.KeyRatePerMin: "9", texts.KeyRobotOn: "1"}})
	for _, v := range r.ok(ownerU, "GET", "/api/settings", nil)["items"].([]any) {
		m := v.(map[string]any)
		if m["key"] == texts.KeyRatePerMin && m["value"] != "9" {
			t.Fatal(m)
		}
	}
	// one bad value changes nothing
	code, out, _ := r.do(ownerU, "PUT", "/api/settings", map[string]any{"values": map[string]string{texts.KeyTicketMin: "5", texts.KeyRatePerMin: "9999"}})
	if code != 400 || out["key"] != texts.KeyRatePerMin {
		t.Fatal(code, out)
	}
	if v, _ := r.st.Setting(context.Background(), texts.KeyTicketMin); v != "" {
		t.Fatal("a rejected save changed something")
	}
	// only whitelisted keys, never internals
	if code, _ := r.status(ownerU, "PUT", "/api/settings", map[string]any{"values": map[string]string{"bot.paused": "1"}}); code != 400 {
		t.Fatal(code)
	}
	// reset to default
	r.ok(ownerU, "PUT", "/api/settings", map[string]any{"values": map[string]string{texts.KeyRatePerMin: ""}})
	if v, _ := r.st.Setting(context.Background(), texts.KeyRatePerMin); v != "" {
		t.Fatal(v)
	}
}

func TestUsersAndAdmins(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	_, _ = r.st.TouchUser(ctx, 100)
	_, _ = r.st.TouchUser(ctx, 101)
	r.ok(ownerU, "POST", "/api/users/100/ban", map[string]any{"reason": "spam"})
	l := r.ok(ownerU, "GET", "/api/users?banned=1", nil)
	if l["total"].(float64) != 1 || l["items"].([]any)[0].(map[string]any)["ban_reason"] != "spam" {
		t.Fatal(l)
	}
	if l := r.ok(ownerU, "GET", "/api/users?q=101", nil); l["total"].(float64) != 1 {
		t.Fatal(l)
	}
	if l := r.ok(ownerU, "GET", "/api/users?q=abc", nil); l["total"].(float64) != 0 {
		t.Fatal(l)
	}
	if code, e := r.status(ownerU, "POST", "/api/users/"+strconv.FormatInt(ownerU, 10)+"/ban", map[string]any{}); code != 400 || e != "cannot_ban_admin" {
		t.Fatal("an admin was banned", code, e)
	}
	r.ok(ownerU, "POST", "/api/users/100/unban", nil)
	if l := r.ok(ownerU, "GET", "/api/users?banned=1", nil); l["total"].(float64) != 0 {
		t.Fatal(l)
	}

	// admins: grant within your own rights only
	r.ok(ownerU, "PUT", "/api/admins/5", map[string]any{"perms": map[string]bool{"admins": true, "locks": true, "stats": true}})
	if code, e := r.status(5, "PUT", "/api/admins/6", map[string]any{"perms": map[string]bool{"texts": true}}); code != 403 || e != "cannot_grant" {
		t.Fatal("granted more than held", code, e)
	}
	r.ok(5, "PUT", "/api/admins/6", map[string]any{"perms": map[string]bool{"locks": true}})
	if code, e := r.status(5, "PUT", "/api/admins/"+strconv.FormatInt(ownerU, 10), map[string]any{"perms": map[string]bool{}}); code != 400 || e != "owner_fixed" {
		t.Fatal(code, e)
	}
	if code, e := r.status(5, "DELETE", "/api/admins/"+strconv.FormatInt(ownerU, 10), nil); code != 400 || e != "owner_fixed" {
		t.Fatal(code, e)
	}
	if code, e := r.status(5, "DELETE", "/api/admins/5", nil); code != 400 || e != "not_yourself" {
		t.Fatal(code, e)
	}
	list := r.ok(ownerU, "GET", "/api/admins", nil)["items"].([]any)
	if len(list) != 3 || list[0].(map[string]any)["owner"] != true {
		t.Fatal(list)
	}
	r.ok(ownerU, "DELETE", "/api/admins/6", nil)
	if code, _ := r.status(ownerU, "DELETE", "/api/admins/6", nil); code != 404 {
		t.Fatal(code)
	}
}

func TestStats(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		_ = r.st.Bump(ctx, store.KindEntered, "", 1, r.now)
	}
	_ = r.st.Bump(ctx, store.KindSent, "", 1, r.now)
	_ = r.st.Bump(ctx, store.KindRefused, "join", 1, r.now)
	_ = r.st.Bump(ctx, store.KindRefused, "join", 1, r.now.AddDate(0, 0, -10))
	_ = r.st.Bump(ctx, store.KindEntered, "", 1, r.now.AddDate(0, 0, -20))
	out := r.ok(ownerU, "GET", "/api/stats?days=14", nil)
	days := out["days"].([]any)
	if len(days) != 14 {
		t.Fatal(len(days))
	}
	today := days[13].(map[string]any)
	if today["day"] != "2026-12-10" || today["entered"].(float64) != 3 || today["sent"].(float64) != 1 || today["refused"].(float64) != 1 {
		t.Fatal(today)
	}
	l7, l14 := out["last7"].(map[string]any), out["last14"].(map[string]any)
	if l7["refused"].(float64) != 1 || l14["refused"].(float64) != 2 || l14["entered"].(float64) != 3 {
		t.Fatal(l7, l14)
	}
	if out["users"] == nil {
		t.Fatal("no users")
	}
	if code, _ := r.status(ownerU, "GET", "/api/status", nil); code != 200 {
		t.Fatal(code)
	}
}

var _ = errors.New

func TestMembershipChoiceOnATarget(t *testing.T) {
	r := setup(t)
	out := r.ok(ownerU, "POST", "/api/targets", map[string]any{"kind": "uploader", "label": "Files", "bot_username": "files_up_bot", "instance": "inst-up-1"})
	id := strconv.FormatInt(int64(out["target"].(map[string]any)["id"].(float64)), 10)
	if out["target"].(map[string]any)["membership"] != "guardian" || out["pairing"].(map[string]any)["check_locks"] != false {
		t.Fatalf("default: the guardian checks, so the uploader must not: %v", out)
	}
	got := r.ok(ownerU, "PATCH", "/api/targets/"+id, map[string]any{"membership": "uploader"})["target"].(map[string]any)
	if got["membership"] != "uploader" {
		t.Fatal(got)
	}
	again := r.ok(ownerU, "POST", "/api/targets/"+id+"/pairing", nil)["pairing"].(map[string]any)
	if again["check_locks"] != true {
		t.Fatalf("a retried pairing must carry the current choice: %v", again)
	}
	if code, e := r.status(ownerU, "PATCH", "/api/targets/"+id, map[string]any{"membership": "both"}); code != 400 || e != "invalid" {
		t.Fatal(code, e)
	}
	ext := r.ok(ownerU, "POST", "/api/targets", map[string]any{"kind": "external", "label": "Other", "bot_username": "other_bot"})
	eid := strconv.FormatInt(int64(ext["target"].(map[string]any)["id"].(float64)), 10)
	if code, _ := r.status(ownerU, "PATCH", "/api/targets/"+eid, map[string]any{"membership": "uploader"}); code != 400 {
		t.Fatal("an external bot is always checked by the guardian", code)
	}
}
