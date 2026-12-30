package web

import (
	"context"
	"crypto/ed25519"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/tgfiles"
)

// «تعویض ربات», preflight: what happens to the files if the owner moves the bot
// to this token. Nothing is changed and the token is not kept.

const candTok = "555555555:CANDtokenCANDtokenCANDtokenCAND_1"

func (f *fakeStore) ActiveLocks(context.Context) ([]forcejoin.Lock, error) { return f.activeLocks, nil }

type fakeProbe struct {
	me     map[string]tgfiles.Me
	rights map[int64]tgfiles.Rights
	calls  int
	tokens []string
}

func (p *fakeProbe) Me(_ context.Context, token string) (tgfiles.Me, error) {
	p.calls++
	p.tokens = append(p.tokens, token)
	m, ok := p.me[token]
	if !ok {
		return tgfiles.Me{}, &tg.APIError{Code: 401, Description: "Unauthorized"}
	}
	return m, nil
}

func (p *fakeProbe) Rights(_ context.Context, _ string, chat int64) (tgfiles.Rights, error) {
	r, ok := p.rights[chat]
	if !ok {
		return tgfiles.Rights{ChatID: chat, Reason: tgfiles.ReasonNotAdmin}, nil
	}
	return r, nil
}

func swapHarness(t *testing.T, probe *fakeProbe) *harness {
	t.Helper()
	h := newHarness(t)
	wired, err := New(Options{Store: h.st, Sponsor: h.sp, Key: h.key.Public().(ed25519.PublicKey), Instance: instance, TokenFingerprint: "fp-current-token",
		BotUsername: "@CurrentBot", Messenger: h.tg, Status: status.New(nil, "test", h.h.now), Now: h.h.now,
		Ext: map[string]any{ExtBotProbe: CandidateBot(probe)}})
	if err != nil {
		t.Fatal(err)
	}
	h.h = wired
	return h
}

func item(pos int, uid string, ref code.StorageRef) code.Item {
	return code.Item{Position: pos, Kind: "document", FileID: "f" + uid, FileUniqueID: uid, TokenFingerprint: "fp-current-token", Storage: ref}
}

func TestPreflightCountsWhatSurvivesAndWhatIsLost(t *testing.T) {
	probe := &fakeProbe{
		me:     map[string]tgfiles.Me{candTok: {ID: 555555555, Username: "NewBot"}},
		rights: map[int64]tgfiles.Rights{-900: {ChatID: -900, Title: "Storage", Reason: tgfiles.ReasonOK}, -700: {ChatID: -700, Title: "Lock A", Reason: tgfiles.ReasonOK}},
	}
	h := swapHarness(t, probe)
	c := h.st.codes["abc"]
	c.Items = []code.Item{
		item(0, "a", code.StorageRef{ChatID: -900, MessageID: 1}),
		item(1, "b", code.StorageRef{ChatID: -900, MessageID: 2}),
		item(2, "c", code.StorageRef{ChatID: -123, MessageID: 3}), // a copy in another channel: not used
		item(3, "d", code.StorageRef{}),                           // no copy: lost
	}
	h.st.codes["abc"] = c
	h.st.storageChat = -900
	h.st.activeLocks = []forcejoin.Lock{{Kind: forcejoin.KindChat, ChatID: -700, Title: "Lock A"}, {Kind: forcejoin.KindChat, ChatID: -701, Title: "Lock B"}, {Kind: forcejoin.KindLink, URL: "https://t.me/x"}}

	var v preflightView
	expect(t, h.do(100, "POST", "/api/botswap/preflight", map[string]string{"token": candTok}, &v), http.StatusOK)
	if !v.Valid || v.Username != "NewBot" || v.SameBot || v.CurrentUsername != "CurrentBot" {
		t.Fatalf("identity: %+v", v)
	}
	if v.Files.Total != 4 || v.Files.Kept != 2 || v.Files.Lost != 2 || v.Files.WithCopy != 3 {
		t.Fatalf("files: %+v", v.Files)
	}
	if !v.Storage.On || !v.Storage.BotOK || v.Storage.Title != "Storage" {
		t.Fatalf("storage: %+v", v.Storage)
	}
	if len(v.Locks) != 2 || !v.Locks[0].OK || v.Locks[1].OK || v.Locks[1].Reason != tgfiles.ReasonNotAdmin {
		t.Fatalf("locks: %+v", v.Locks)
	}
	// Nothing changed.
	if h.st.storageChat != -900 || len(h.st.codes["abc"].Items) != 4 {
		t.Fatal("the preflight changed something")
	}
}

func TestPreflightWithTheNewBotNotYetAdminOrStorageOffLosesEverything(t *testing.T) {
	probe := &fakeProbe{me: map[string]tgfiles.Me{candTok: {ID: 5, Username: "NewBot"}}}
	h := swapHarness(t, probe)
	c := h.st.codes["abc"]
	c.Items = []code.Item{item(0, "a", code.StorageRef{ChatID: -900, MessageID: 1})}
	h.st.codes["abc"] = c

	var v preflightView
	h.st.storageChat = -900 // on, but the new bot is not an admin there yet
	expect(t, h.do(100, "POST", "/api/botswap/preflight", map[string]string{"token": candTok}, &v), http.StatusOK)
	if v.Files.Kept != 0 || v.Files.Lost != 1 || v.Storage.BotOK || v.Storage.Reason != tgfiles.ReasonNotAdmin {
		t.Fatalf("not admin: %+v", v)
	}
	h.st.storageChat = 0 // off
	expect(t, h.do(100, "POST", "/api/botswap/preflight", map[string]string{"token": candTok}, &v), http.StatusOK)
	if v.Storage.On || v.Files.Kept != 0 || v.Files.Lost != 1 {
		t.Fatalf("storage off: %+v", v)
	}
}

func TestPreflightForTheSameBotLosesNothing(t *testing.T) {
	probe := &fakeProbe{me: map[string]tgfiles.Me{candTok: {ID: 5, Username: "currentbot"}}}
	h := swapHarness(t, probe)
	var v preflightView
	expect(t, h.do(100, "POST", "/api/botswap/preflight", map[string]string{"token": candTok}, &v), http.StatusOK)
	if !v.SameBot || v.Files.Lost != 0 || v.Files.Kept != v.Files.Total || v.Files.Total == 0 {
		t.Fatalf("same bot: %+v", v)
	}
}

func TestPreflightIsOwnerOnlyAnswersBadTokensInWordsAndIsRateLimited(t *testing.T) {
	probe := &fakeProbe{me: map[string]tgfiles.Me{candTok: {ID: 5, Username: "NewBot"}}}
	h := swapHarness(t, probe)
	body := map[string]string{"token": candTok}
	expect(t, h.do(0, "POST", "/api/botswap/preflight", body, nil), http.StatusForbidden)
	// An admin with every permission but not the owner.
	h.st.admins[300] = admin.Admin{TelegramID: 300, Perms: admin.All()}
	expect(t, h.do(300, "POST", "/api/botswap/preflight", body, nil), http.StatusForbidden)
	expect(t, h.do(200, "POST", "/api/botswap/preflight", body, nil), http.StatusForbidden)
	if probe.calls != 0 {
		t.Fatal("a non-owner made the bot look at a token")
	}

	var v preflightView
	expect(t, h.do(100, "POST", "/api/botswap/preflight", map[string]string{"token": "junk"}, &v), http.StatusOK)
	if v.Valid || v.Reason != "bad_token" || probe.calls != 0 {
		t.Fatalf("junk: %+v calls=%d", v, probe.calls)
	}
	refused := "444444444:REFUSEDrefusedREFUSEDrefusedREF_1"
	w := h.do(100, "POST", "/api/botswap/preflight", map[string]string{"token": refused}, &v)
	expect(t, w, http.StatusOK)
	if v.Valid || v.Reason != "bad_token" || strings.Contains(w.Body.String(), refused) {
		t.Fatalf("refused: %+v body=%s", v, w.Body.String())
	}
	// The valid token is never echoed either.
	w = h.do(100, "POST", "/api/botswap/preflight", body, nil)
	if strings.Contains(w.Body.String(), candTok) || strings.Contains(w.Body.String(), "CANDtoken") {
		t.Fatalf("the token was echoed: %s", w.Body.String())
	}
	// Bounded: six checks a minute, then 429.
	var last *int
	for i := 0; i < 8; i++ {
		rw := h.do(100, "POST", "/api/botswap/preflight", body, nil)
		c := rw.Code
		last = &c
	}
	if *last != http.StatusTooManyRequests {
		t.Fatalf("not rate limited: %d", *last)
	}
	_ = errors.New
}
