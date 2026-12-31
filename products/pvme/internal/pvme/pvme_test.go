package pvme

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newTestStore() *Store {
	s := NewStore(1, &FakeSender{})
	s.UpsertUser(User{ID: 101, Name: "Sara", Username: "sara", Lang: "fa"})
	s.UpsertUser(User{ID: 102, Name: "Ali", Username: "ali", Lang: "en"})
	return s
}

func TestRelayAndOwnerReplyRouting(t *testing.T) {
	s := newTestStore()
	m, err := s.CustomerMessage(101, "hello", "", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	r, err := s.OwnerReplyByCopy(m.RelayCopyID, "hi back", "", "")
	if err != nil || r.ChatID != 101 {
		t.Fatalf("reply routing: %v %+v", err, r)
	}
	if _, err := s.OwnerReplyByCopy(999999, "forged", "", ""); err == nil {
		t.Fatal("forged copy must not route")
	}
	// customer isolation
	if _, err := s.Thread(102, 101); err == nil {
		t.Fatal("customer must not read another chat")
	}
	if msgs, err := s.Thread(101, 101); err != nil || len(msgs) != 2 {
		t.Fatalf("own thread: %v %d", err, len(msgs))
	}
}

func TestBanMuteFloodForcedMembershipClosed(t *testing.T) {
	s := newTestStore()
	s.SetBan(101, true)
	if _, err := s.CustomerMessage(101, "x", "", "", 0); err != ErrBanned {
		t.Fatalf("ban: %v", err)
	}
	s.SetBan(101, false)
	s.SetMute(101, s.now()+3600)
	if _, err := s.CustomerMessage(101, "x", "", "", 0); err != ErrMuted {
		t.Fatalf("mute: %v", err)
	}
	s.SetMute(101, 0)
	st := s.Settings()
	st.ForcedChannels = []string{"channel1"}
	s.SetSettings(st)
	if _, err := s.CustomerMessage(101, "x", "", "", 0); err != ErrNotMember {
		t.Fatalf("forced membership: %v", err)
	}
	s.SetMembership(101, true)
	s.FloodMax = 2
	_, _ = s.CustomerMessage(101, "1", "", "", 0)
	_, _ = s.CustomerMessage(101, "2", "", "", 0)
	if _, err := s.CustomerMessage(101, "3", "", "", 0); err != ErrFlood {
		t.Fatalf("flood: %v", err)
	}
	st = s.Settings()
	st.RelayOpen = false
	s.SetSettings(st)
	s.FloodMax = 100
	if _, err := s.CustomerMessage(102, "x", "", "", 0); err != ErrClosed {
		t.Fatalf("closed: %v", err)
	}
}

func TestEditDeleteReactMediaLabelsSearch(t *testing.T) {
	s := newTestStore()
	m, _ := s.CustomerMessage(101, "price?", "photo", "ph1", 0)
	if err := s.Edit(m.ID, 1, "hacked"); err == nil {
		t.Fatal("owner must not edit customer message")
	}
	if err := s.Edit(m.ID, 101, "price please?"); err != nil {
		t.Fatal(err)
	}
	if err := s.React(m.ID, 1, "❤"); err != nil {
		t.Fatal(err)
	}
	s.AddLabel(101, "ads")
	s.SetNote(101, "vip")
	s.SetPin(101, true)
	if got := s.Chats("pinned", "price"); len(got) != 1 || got[0].Unread != 1 {
		t.Fatalf("search/pin/unread: %+v", got)
	}
	if _, err := s.Thread(1, 101); err != nil {
		t.Fatal(err)
	}
	if got := s.Chats("unread", ""); len(got) != 0 {
		t.Fatalf("unread cleared: %+v", got)
	}
	if err := s.Delete(m.ID, 101); err != nil {
		t.Fatal(err)
	}
}

func TestAdminPanelMassAndStats(t *testing.T) {
	s := newTestStore()
	m1, _ := s.CustomerMessage(101, "hello", "", "", 0)
	_, _ = s.CustomerMessage(102, "hi", "", "", 0)
	s.AddLabel(101, "ads")
	s.RecordRequest()
	s.RecordError(ErrFlood)
	if n, err := s.Broadcast("announce"); err != nil || n != 2 {
		t.Fatalf("broadcast: %d %v", n, err)
	}
	if n, err := s.BroadcastForward(m1.ID); err != nil || n != 2 {
		t.Fatalf("broadcast forward: %d %v", n, err)
	}
	if n, err := s.BroadcastPin("pinned news", false); err != nil || n != 2 || s.PinnedMessage(101) == 0 {
		t.Fatalf("broadcast pin: %d %v", n, err)
	}
	if n, err := s.BroadcastDelete(""); err != nil || n != 2 {
		t.Fatalf("broadcast delete pinned: %d %v", n, err)
	}
	if n, err := s.BroadcastDelete("announce"); err != nil || n != 2 {
		t.Fatalf("broadcast delete text: %d %v", n, err)
	}
	if n, err := s.BroadcastSegment("ads", "only ads"); err != nil || n != 1 {
		t.Fatalf("segment: %d %v", n, err)
	}
	s.ScheduleBroadcast(s.now()-10, "scheduled hi")
	if n := s.RunDueBroadcasts(); n != 2 {
		t.Fatalf("scheduled: %d", n)
	}
	if w := s.Warn(101); w != 1 {
		t.Fatalf("warn: %d", w)
	}
	r := s.Report()
	if r.Users != 2 || r.Requests != 1 || r.LastError == "" || r.WeekNewUsers != 2 || r.WeekMessages == 0 || r.PriceSet {
		t.Fatalf("report: %+v", r)
	}
	// settings: texts, buttons, forced channels; PriceSet forced false
	st := s.SetSettings(Settings{WelcomeFA: "سلام", RelayOpen: true,
		Buttons:        []Button{{Text: "کانال", URL: "https://t.me/x"}, {Text: "", URL: "bad"}},
		ForcedChannels: []string{"mychannel"}, PriceSet: true})
	if st.PriceSet || st.Sellable || len(st.Buttons) != 1 || st.ForcedChannels[0] != "@mychannel" {
		t.Fatalf("settings: %+v", st)
	}
	// backup/restore round trip, corrupt fails
	data, err := s.Backup()
	if err != nil {
		t.Fatal(err)
	}
	s2 := NewStore(1, &FakeSender{})
	if err := s2.Restore(data); err != nil || s2.Report().Users != 2 {
		t.Fatalf("restore: %v", err)
	}
	if err := s2.Restore([]byte("{bad")); err == nil {
		t.Fatal("corrupt restore must fail")
	}
	s.Audit(1, "broadcast", 0, "announce")
	if len(s.AuditLog()) != 1 {
		t.Fatal("audit")
	}
	s.SetAdmin(55, true)
	if !s.IsAdmin(55) || s.IsAdmin(101) {
		t.Fatal("admin roles")
	}
}

func TestInitDataValidation(t *testing.T) {
	now := time.Now()
	good := makeInitData(101, "test-token", now.Unix())
	id, err := ValidateInitData(good, "test-token", time.Hour, now)
	if err != nil || id != 101 {
		t.Fatalf("valid initData: %d %v", id, err)
	}
	if _, err := ValidateInitData(good, "wrong-token", time.Hour, now); err == nil {
		t.Fatal("wrong token must fail")
	}
	tampered := strings.Replace(good, "101", "102", 1)
	if _, err := ValidateInitData(tampered, "test-token", time.Hour, now); err == nil {
		t.Fatal("tampered initData must fail")
	}
	stale := makeInitData(101, "test-token", now.Unix()-7200)
	if _, err := ValidateInitData(stale, "test-token", time.Hour, now); err == nil {
		t.Fatal("stale initData must fail")
	}
}

func TestAPIAdminOnlyAndCustomerIsolation(t *testing.T) {
	s := newTestStore()
	_, _ = s.CustomerMessage(101, "hello", "", "", 0)
	api := &API{Store: s, BotToken: "test-token"}
	h := api.Handler(http.NotFoundHandler())
	cases := []struct {
		method, path, user string
		want               int
	}{
		{"GET", "/api/chats", "1", 200},
		{"GET", "/api/chats", "101", 403},
		{"GET", "/api/admin/report", "101", 403},
		{"GET", "/api/thread?customer=101", "102", 403},
		{"GET", "/api/thread?customer=101", "101", 200},
		{"GET", "/healthz", "", 200},
	}
	for _, c := range cases {
		req := httptest.NewRequest(c.method, c.path, nil)
		if c.user != "" {
			uid, _ := strconv.ParseInt(c.user, 10, 64)
			req.Header.Set("X-Init-Data", makeInitData(uid, "test-token", time.Now().Unix()))
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Fatalf("%s %s user=%s: %d want %d", c.method, c.path, c.user, rec.Code, c.want)
		}
	}
}

func TestInspectorFixes(t *testing.T) {
	s := newTestStore()
	// phantom recipient rejected
	if _, err := s.OwnerMessage(999, "hi", "", "", 0); err == nil {
		t.Fatal("phantom recipient must fail")
	}
	if _, err := s.OwnerMessage(0, "hi", "", "", 0); err == nil {
		t.Fatal("zero recipient must fail")
	}
	// cross-customer edit/delete forbidden
	m, _ := s.CustomerMessage(101, "mine", "", "", 0)
	if err := s.Edit(m.ID, 102, "hacked"); err == nil {
		t.Fatal("cross-customer edit must fail")
	}
	if err := s.Delete(m.ID, 102); err == nil {
		t.Fatal("cross-customer delete must fail")
	}
	// broadcast delete does not touch 1:1 same text
	_, _ = s.OwnerMessage(101, "same", "", "", 0)
	_, _ = s.Broadcast("same")
	if n, _ := s.BroadcastDelete("same"); n != 2 {
		t.Fatalf("broadcast delete scoped: %d", n)
	}
	msgs, _ := s.Thread(1, 101)
	found := false
	for _, x := range msgs {
		if x.Text == "same" && !x.Deleted {
			found = true
		}
	}
	if !found {
		t.Fatal("1:1 same-text message must survive broadcast delete")
	}
	// restore hardening
	if err := s.Restore([]byte(`{"settings":{"price_set":true,"sellable":true},"chats":null,"messages":null,"users":null}`)); err != nil {
		t.Fatal(err)
	}
	if s.Settings().PriceSet || s.Settings().Sellable {
		t.Fatal("restore must force PriceSet/Sellable false")
	}
	if err := s.Restore([]byte(`{"chats":{"5":null}}`)); err == nil {
		t.Fatal("nil chat restore must fail")
	}
	// settings validation: javascript URL + bad channel dropped, membership reset
	s2 := newTestStore()
	st := s2.SetSettings(Settings{RelayOpen: true,
		Buttons:        []Button{{Text: "x", URL: "javascript:alert(1)"}, {Text: "ok", URL: "https://t.me/x"}},
		ForcedChannels: []string{"https://t.me/x", "good_channel"}})
	if len(st.Buttons) != 1 || len(st.ForcedChannels) != 1 {
		t.Fatalf("settings validation: %+v", st)
	}
	s2.SetMembership(101, true)
	st.ForcedChannels = []string{"other_channel"}
	s2.SetSettings(st)
	if _, err := s2.CustomerMessage(101, "hi", "", "", 0); err != ErrNotMember {
		t.Fatalf("membership must reset on channel change: %v", err)
	}
	// deleted preview cleared
	s3 := newTestStore()
	dm, _ := s3.CustomerMessage(101, "secret", "", "", 0)
	_ = s3.Delete(dm.ID, 101)
	if got := s3.Chats("", ""); len(got) == 1 && got[0].LastText == "secret" {
		t.Fatal("deleted preview must clear")
	}
}

func TestInspectorRound2(t *testing.T) {
	s := newTestStore()
	_, _ = s.CustomerMessage(101, "hi", "", "", 0)
	s.SetAdmin(55, true)
	if _, err := s.Thread(55, 101); err != nil {
		t.Fatalf("scoped admin thread: %v", err)
	}
	s.SetBan(999, true)
	s.SetMute(999, 9999999999)
	s.SetPin(999, true)
	s.SetNote(999, "x")
	s.AddLabel(999, "x")
	s.RemoveLabel(999, "x")
	s.Warn(999)
	if _, err := s.OwnerMessage(999, "hi", "", "", 0); err == nil {
		t.Fatal("phantom chat from admin actions must not become sendable")
	}
	for _, c := range s.Chats("", "") {
		if c.CustomerID == 999 {
			t.Fatal("phantom chat must not appear in chat list")
		}
	}
}

type fakeEntitlement struct {
	ok  bool
	err error
}

func (f fakeEntitlement) PlanActive(string) (bool, error) { return f.ok, f.err }

func TestSharedPaymentOnly(t *testing.T) {
	if PaidFeatureAllowed(nil, "inst-1") {
		t.Fatal("no shared botpay wiring must fail closed")
	}
	if PaidFeatureAllowed(fakeEntitlement{ok: true}, "") {
		t.Fatal("empty instance must fail closed")
	}
	if !PaidFeatureAllowed(fakeEntitlement{ok: true}, "inst-1") {
		t.Fatal("active shared plan must allow")
	}
	if SubjectBotpayPlanGet != "botpay.plan.get" || SubjectKitPaymentsOpen != "kit.payments.open" {
		t.Fatal("payment subjects must be the shared platform ones")
	}
	// No duplicated payment implementation in this bot: source scan.
	for _, name := range []string{"store.go", "admin.go", "admin2.go", "api.go", "auth.go"} {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, banned := range []string{"func Charge", "func Debit", "func Credit", "cardToCard", "CardToCard", "type Ledger", "type Wallet"} {
			if strings.Contains(string(data), banned) {
				t.Fatalf("%s contains duplicated payment code %s", name, banned)
			}
		}
	}
}

// makeInitData builds signed initData for tests only.
func makeInitData(userID int64, botToken string, authDate int64) string {
	user := `{"id":` + strconv.FormatInt(userID, 10) + `,"first_name":"Test"}`
	vals := url.Values{}
	vals.Set("auth_date", strconv.FormatInt(authDate, 10))
	vals.Set("query_id", "test")
	vals.Set("user", user)
	parts := []string{"auth_date=" + vals.Get("auth_date"), "query_id=test", "user=" + user}
	secretMac := hmac.New(sha256.New, []byte("WebAppData"))
	secretMac.Write([]byte(botToken))
	mac := hmac.New(sha256.New, secretMac.Sum(nil))
	mac.Write([]byte(strings.Join(parts, "\n")))
	vals.Set("hash", hex.EncodeToString(mac.Sum(nil)))
	return vals.Encode()
}

func TestSimRoutesAbsentWithoutDemoEnv(t *testing.T) {
	s := newTestStore()
	api := &API{Store: s, BotToken: "test-token"}
	h := api.Handler(http.NotFoundHandler())
	req := httptest.NewRequest(http.MethodPost, "/api/sim/customer", strings.NewReader(`{"user":{"id":101},"text":"x"}`))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("sim route reachable without demo: %d", rec.Code)
	}
	req2 := httptest.NewRequest(http.MethodGet, "/api/chats", nil)
	req2.Header.Set("X-Demo-User", "1")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code == http.StatusOK {
		t.Fatalf("demo header accepted without demo: %d", rec2.Code)
	}
}
