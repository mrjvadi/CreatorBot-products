package bot_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	guardv1 "github.com/mrjvadi/platform-contracts/guard/v1"
	"github.com/mrjvadi/platform-sdk-go/textkeys"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/guardian/internal/bot"
	"github.com/mrjvadi/products/guardian/internal/botcopy"
	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/guardian/internal/testdb"
	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/kit/htmlcheck"
	"github.com/mrjvadi/products/kit/joinlink"
	"github.com/mrjvadi/products/kit/secretbox"
)

const (
	hexKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	owner  = int64(1)
	alice  = int64(100)
)

var t0 = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

type sent struct {
	chat int64
	edit bool
	text string
	kb   *tg.InlineKeyboardMarkup
}

// fakeTG is a fake Bot API.
type fakeTG struct {
	mu      sync.Mutex
	out     []sent
	members map[[2]int64]string // (chat,user) -> status
	failing map[int64]bool      // chat -> getChatMember errors
	chats   map[int64]tg.Chat
	toasts  []string
	nextMsg int64
	// refuseSends makes every new message fail.
	refuseSends bool
}

func (f *fakeTG) GetUpdates(ctx context.Context, _ int64, _ time.Duration) ([]tg.Update, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (f *fakeTG) SendMessage(_ context.Context, chat int64, text string, kb *tg.InlineKeyboardMarkup) (tg.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuseSends {
		return tg.Message{}, errors.New("blocked by the user")
	}
	f.nextMsg++
	f.out = append(f.out, sent{chat: chat, text: text, kb: kb})
	return tg.Message{MessageID: f.nextMsg}, nil
}
func (f *fakeTG) EditMessageText(_ context.Context, chat, _ int64, text string, kb *tg.InlineKeyboardMarkup) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.out = append(f.out, sent{chat: chat, edit: true, text: text, kb: kb})
	return nil
}
func (f *fakeTG) AnswerCallbackQuery(_ context.Context, _, text string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if text != "" {
		f.toasts = append(f.toasts, text)
	}
	return nil
}
func (f *fakeTG) GetChatMember(_ context.Context, chat, user int64) (tg.ChatMember, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failing[chat] {
		return tg.ChatMember{}, &tg.APIError{Method: "getChatMember", Code: 400, Description: "Bad Request: chat not found"}
	}
	st := f.members[[2]int64{chat, user}]
	if st == "" {
		st = "left"
	}
	return tg.ChatMember{Status: st}, nil
}
func (f *fakeTG) GetChat(_ context.Context, ref string) (tg.Chat, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, c := range f.chats {
		if ref == itoa(id) {
			return c, nil
		}
	}
	return tg.Chat{}, errors.New("no chat")
}
func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func (f *fakeTG) last() sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.out[len(f.out)-1]
}
func (f *fakeTG) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.out) }

type rig struct {
	seen  seenLog
	t     *testing.T
	tg    *fakeTG
	st    *store.Store
	bot   *bot.Bot
	box   *secretbox.Box
	words *botcopy.Copy
	now   time.Time
	up    store.Target
	code  store.Code
	nextU int64
}

func setup(t *testing.T) *rig {
	t.Helper()
	ctx := context.Background()
	db := testdb.New(t)
	st, err := store.Open(ctx, db.AppDSN, "inst_G")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	box, _ := secretbox.New(hexKey)
	f := &fakeTG{members: map[[2]int64]string{}, failing: map[int64]bool{}, chats: map[int64]tg.Chat{}}
	r := &rig{t: t, tg: f, st: st, box: box, now: t0}
	r.words = newWords(t, st, nil)
	b, err := bot.New(f, st, bot.Config{Username: "my_guard_bot", PanelURL: "https://panel.example/go/inst_G", Box: box, Limiter: &bot.MemoryLimiter{}, Words: r.words},
		func() time.Time { return r.now }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	_ = st.EnsureOwner(ctx, owner)
	r.up, err = st.AddUploaderTarget(ctx, box, "Files", "files_up_bot", "inst-up")
	if err != nil {
		t.Fatal(err)
	}
	_ = st.MarkConnected(ctx, r.up.ID)
	r.code, err = st.AddCode(ctx, r.up.ID, "movie-1", "Movie", "")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *rig) say(user int64, text string) {
	r.bot.Handle(context.Background(), tg.Update{Message: &tg.Message{MessageID: 1, From: &tg.User{ID: user}, Chat: tg.Chat{ID: user, Type: "private"}, Text: text}})
}
func (r *rig) press(user int64, data string) {
	r.bot.Handle(context.Background(), tg.Update{CallbackQuery: &tg.CallbackQuery{ID: "q", From: tg.User{ID: user}, Data: data,
		Message: &tg.Message{MessageID: 77, Chat: tg.Chat{ID: user, Type: "private"}}}})
}
func (r *rig) start(user int64, payload string) { r.say(user, "/start "+payload) }

func (r *rig) setting(k, v string) {
	r.t.Helper()
	if err := r.st.SetSetting(context.Background(), k, v); err != nil {
		r.t.Fatal(err)
	}
	if r.words != nil {
		r.words.Forget() // the bot keeps the words for a few seconds
	}
}

func (r *rig) lock(chat int64, title, link string) store.Lock {
	l, err := r.st.AddLock(context.Background(), chat, title, joinlink.State{Source: joinlink.Own, URL: link})
	if err != nil {
		r.t.Fatal(err)
	}
	return l
}

func (r *rig) refusals(reason string) int64 {
	st, err := r.st.Stats(context.Background(), 1, r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	var n int64
	for _, d := range st {
		if d.Kind == store.KindRefused && d.Reason == reason {
			n += d.N
		}
	}
	return n
}
func (r *rig) counter(kind string) int64 {
	st, _ := r.st.Stats(context.Background(), 1, r.now)
	var n int64
	for _, d := range st {
		if d.Kind == kind {
			n += d.N
		}
	}
	return n
}

// ticketOf pulls the ticket out of the "get" button and verifies it as the
// uploader would.
func (r *rig) ticketOf(s sent, user int64) (guardv1.Claims, error) {
	r.t.Helper()
	b := s.kb.InlineKeyboard[0][0]
	u, err := url.Parse(b.URL)
	if err != nil || u.Host != "t.me" || u.Path != "/files_up_bot" {
		r.t.Fatalf("button %q", b.URL)
	}
	_, key, err := r.st.TargetKey(context.Background(), r.box, r.up.ID)
	if err != nil {
		r.t.Fatal(err)
	}
	return guardv1.Verify(u.Query().Get("start"), func(id uint16) (guardv1.Key, bool) { return key, id == r.up.KeyID }, r.now, user, "files_up_bot")
}

func TestStartAlone(t *testing.T) {
	r := setup(t)
	r.say(alice, "/start")
	if got := r.tg.last().text; got != r.def(texts.KeyWelcome) {
		t.Fatal(got)
	}
	r.say(alice, "/help")
	r.say(alice, "hello there")
}

func TestHappyPathNoLocks(t *testing.T) {
	r := setup(t)
	r.start(alice, r.code.Code)
	s := r.tg.last()
	if !strings.Contains(s.text, "Movie") {
		t.Fatalf("title missing: %q", s.text)
	}
	c, err := r.ticketOf(s, alice)
	if err != nil || c.Slug != "movie-1" || c.UserID != alice {
		t.Fatal(c, err)
	}
	if !c.Expires.Equal(r.now.Add(10 * time.Minute)) {
		t.Fatal("ttl", c.Expires)
	}
	if r.counter(store.KindEntered) != 1 || r.counter(store.KindSent) != 1 {
		t.Fatal("counters")
	}
	got, _ := r.st.CodeByID(context.Background(), r.code.ID)
	if got.Entered != 1 || got.Sent != 1 {
		t.Fatal(got)
	}
	// the ticket is for alice only, and only for that uploader
	if _, err := r.ticketOf(s, alice+1); !errors.Is(err, guardv1.ErrBadSignature) {
		t.Fatal(err)
	}
	// it expires
	r.now = r.now.Add(11 * time.Minute)
	if _, err := r.ticketOf(s, alice); !errors.Is(err, guardv1.ErrExpired) {
		t.Fatal(err)
	}
	// the slug never appears in the visible text or the link, only inside the ticket
	if strings.Contains(s.text, "movie-1") {
		t.Fatal("uploader slug visible")
	}
}

func TestJoinWallAndRecheck(t *testing.T) {
	r := setup(t)
	r.lock(-1001, "Main channel", "https://t.me/mainchan")
	r.lock(-1002, "", "") // no title, no link: taken from getChat
	r.tg.chats[-1002] = tg.Chat{ID: -1002, Title: "Second", Username: "second"}
	r.start(alice, r.code.Code)
	s := r.tg.last()
	if s.kb == nil || len(s.kb.InlineKeyboard) != 3 {
		t.Fatalf("%+v", s.kb)
	}
	if b := s.kb.InlineKeyboard[0][0]; b.URL != "https://t.me/mainchan" || !strings.Contains(b.Text, "Main channel") {
		t.Fatal(b)
	}
	if b := s.kb.InlineKeyboard[1][0]; b.URL != "https://t.me/second" || !strings.Contains(b.Text, "Second") {
		t.Fatal(b)
	}
	recheck := s.kb.InlineKeyboard[2][0]
	if recheck.CallbackData != "ck:"+r.code.Code || recheck.Style != "success" {
		t.Fatal(recheck)
	}
	if r.counter(store.KindSent) != 0 || r.refusals(bot.ReasonJoin) != 1 {
		t.Fatal("counters")
	}
	// presses "joined" while only in one channel: the wall edits in place with the remaining one
	r.tg.members[[2]int64{-1001, alice}] = "member"
	r.press(alice, recheck.CallbackData)
	s = r.tg.last()
	if !s.edit || len(s.kb.InlineKeyboard) != 2 || !strings.Contains(s.kb.InlineKeyboard[0][0].Text, "Second") {
		t.Fatalf("%+v", s)
	}
	// joined both: the ticket
	r.tg.members[[2]int64{-1002, alice}] = "restricted"
	r.press(alice, recheck.CallbackData)
	s = r.tg.last()
	if _, err := r.ticketOf(s, alice); err != nil || !s.edit {
		t.Fatal(err, s.edit)
	}
	// "entered" counted once, not on each re-check
	if r.counter(store.KindEntered) != 1 || r.counter(store.KindSent) != 1 {
		t.Fatal("entered/sent", r.counter(store.KindEntered), r.counter(store.KindSent))
	}
	// an inactive lock is not enforced
	ls, _ := r.st.Locks(context.Background())
	off := false
	_, _ = r.st.PatchLock(context.Background(), ls[0].ID, store.LockPatch{Active: &off})
	delete(r.tg.members, [2]int64{-1002, alice})
	r.start(alice, r.code.Code)
	if b := r.tg.last().kb.InlineKeyboard[0][0]; !strings.Contains(b.Text, "Second") {
		t.Fatal(b)
	}
}

func TestUnverifiableLockFailsClosedAndWarnsOnce(t *testing.T) {
	r := setup(t)
	r.lock(-1001, "Chan", "https://t.me/chan")
	r.tg.failing[-1001] = true
	r.start(alice, r.code.Code)
	s := r.tg.last()
	if s.text != r.def(texts.KeyCannotCheck) || s.kb == nil || s.kb.InlineKeyboard[0][0].CallbackData != "ck:"+r.code.Code {
		t.Fatalf("%+v", s)
	}
	for _, row := range s.kb.InlineKeyboard {
		for _, b := range row {
			if b.URL != "" {
				t.Fatal("a ticket or link was given although the lock could not be checked")
			}
		}
	}
	if r.refusals(bot.ReasonUnverifiable) != 1 || r.counter(store.KindSent) != 0 {
		t.Fatal("counters")
	}
	// the owner is told once, not on every user
	warns := 0
	r.start(alice+1, r.code.Code)
	r.start(alice+2, r.code.Code)
	for _, o := range r.tg.out {
		if o.chat == owner && strings.Contains(o.text, "ادمین") {
			warns++
		}
	}
	if warns != 1 {
		t.Fatalf("owner warned %d times, want once", warns)
	}
	// ...and again after the quiet period
	r.now = r.now.Add(4 * time.Hour)
	r.start(alice+3, r.code.Code)
	n := 0
	for _, o := range r.tg.out {
		if o.chat == owner && strings.Contains(o.text, "ادمین") {
			n++
		}
	}
	if n != 2 {
		t.Fatal(n)
	}
	// recovers once the bot is admin
	r.tg.failing[-1001] = false
	r.tg.members[[2]int64{-1001, alice}] = "creator"
	r.press(alice, "ck:"+r.code.Code)
	if _, err := r.ticketOf(r.tg.last(), alice); err != nil {
		t.Fatal(err)
	}
}

func TestMixedMissingAndUnverifiableShowsTheWall(t *testing.T) {
	r := setup(t)
	r.lock(-1001, "A", "https://t.me/a")
	r.lock(-1002, "B", "https://t.me/b")
	r.tg.failing[-1002] = true
	r.start(alice, r.code.Code)
	s := r.tg.last()
	if len(s.kb.InlineKeyboard) != 2 || s.kb.InlineKeyboard[0][0].URL != "https://t.me/a" {
		t.Fatalf("%+v", s.kb)
	}
}

func TestBannedAndPanel(t *testing.T) {
	r := setup(t)
	_ = r.st.Ban(context.Background(), alice, owner, "spam")
	r.start(alice, r.code.Code)
	if r.tg.last().text != r.def(texts.KeyBanned) || r.tg.last().kb != nil {
		t.Fatal(r.tg.last())
	}
	r.say(alice, "/start")
	r.say(alice, "/panel")
	if r.tg.last().text != r.def(texts.KeyBanned) {
		t.Fatal("banned user got something else")
	}
	// and a button pressed from an old message
	r.press(alice, "ck:"+r.code.Code)
	if r.tg.last().text != r.def(texts.KeyBanned) {
		t.Fatal("banned user passed through a button")
	}
	_ = r.st.Unban(context.Background(), alice)
	r.start(alice, r.code.Code)
	if _, err := r.ticketOf(r.tg.last(), alice); err != nil {
		t.Fatal(err)
	}
	// /panel: admin gets the link, a stranger gets what any unknown command gets
	r.say(owner, "/panel")
	if s := r.tg.last(); s.kb == nil || s.kb.InlineKeyboard[0][0].URL != "https://panel.example/go/inst_G" {
		t.Fatalf("%+v", s)
	}
	r.say(alice, "/panel")
	if r.tg.last().text != r.def(texts.KeyWelcome) || r.tg.last().kb != nil {
		t.Fatal("a stranger learned that /panel exists")
	}
}

func TestRateLimit(t *testing.T) {
	r := setup(t)
	r.setting(texts.KeyRatePerMin, "3")
	for i := 0; i < 3; i++ {
		r.start(alice, r.code.Code)
		if _, err := r.ticketOf(r.tg.last(), alice); err != nil {
			t.Fatal(i, err)
		}
	}
	r.start(alice, r.code.Code)
	if r.tg.last().text != r.def(texts.KeyRate) {
		t.Fatal(r.tg.last().text)
	}
	if r.refusals(bot.ReasonRate) != 1 {
		t.Fatal("not counted")
	}
	// another user is not affected; the next minute resets
	r.start(alice+1, r.code.Code)
	if _, err := r.ticketOf(r.tg.last(), alice+1); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(time.Minute)
	r.start(alice, r.code.Code)
	if _, err := r.ticketOf(r.tg.last(), alice); err != nil {
		t.Fatal(err)
	}
	// 0 = no limit
	r.setting(texts.KeyRatePerMin, "0")
	for i := 0; i < 20; i++ {
		r.start(alice, r.code.Code)
	}
	if _, err := r.ticketOf(r.tg.last(), alice); err != nil {
		t.Fatal(err)
	}
}

func TestRobotCheck(t *testing.T) {
	r := setup(t)
	r.setting(texts.KeyRobotOn, "1")
	r.start(alice, r.code.Code)
	s := r.tg.last()
	b := s.kb.InlineKeyboard[0][0]
	if b.CallbackData != "rb:"+r.code.Code || strings.Contains(s.text, "movie") {
		t.Fatal(s)
	}
	r.press(alice, b.CallbackData)
	s = r.tg.last()
	if !s.edit {
		t.Fatal("not edited in place")
	}
	if _, err := r.ticketOf(s, alice); err != nil {
		t.Fatal(err)
	}
	// verified once: not asked again
	r.start(alice, r.code.Code)
	if _, err := r.ticketOf(r.tg.last(), alice); err != nil {
		t.Fatal(err)
	}
	// another user is asked
	r.start(alice+1, r.code.Code)
	if r.tg.last().kb.InlineKeyboard[0][0].CallbackData != "rb:"+r.code.Code {
		t.Fatal("second user not asked")
	}
	// robot, then the join wall
	r.lock(-1001, "Chan", "https://t.me/chan")
	r.press(alice+1, "rb:"+r.code.Code)
	if s := r.tg.last(); len(s.kb.InlineKeyboard) != 2 || s.kb.InlineKeyboard[0][0].URL != "https://t.me/chan" {
		t.Fatalf("%+v", s.kb)
	}
}

func TestBadLinksAndTargets(t *testing.T) {
	r := setup(t)
	for _, p := range []string{"nosuchcode", "x", strings.Repeat("a", 60), "a b", "../etc"} {
		r.start(alice, p)
		if r.tg.last().text != r.def(texts.KeyUnknown) {
			t.Fatalf("%q: %q", p, r.tg.last().text)
		}
	}
	// the uploader's own slug is not a guardian code
	r.start(alice, "movie-1")
	if r.tg.last().text != r.def(texts.KeyUnknown) {
		t.Fatal("the uploader slug opened something")
	}
	// disabled target
	_ = r.st.SetTargetEnabled(context.Background(), r.up.ID, false)
	r.start(alice, r.code.Code)
	if r.tg.last().text != r.def(texts.KeyUnavailable) || r.refusals(bot.ReasonTargetOff) != 1 {
		t.Fatal(r.tg.last())
	}
	_ = r.st.SetTargetEnabled(context.Background(), r.up.ID, true)
	// rotated, key not yet delivered: unavailable, never a ticket the uploader would reject
	if _, err := r.st.RotateTarget(context.Background(), r.box, r.up.ID); err != nil {
		t.Fatal(err)
	}
	r.start(alice, r.code.Code)
	if r.tg.last().text != r.def(texts.KeyUnavailable) {
		t.Fatal("ticket given with an undelivered key")
	}
	_ = r.st.MarkConnected(context.Background(), r.up.ID)
	r.up.KeyID = 2
	r.start(alice, r.code.Code)
	if _, err := r.ticketOf(r.tg.last(), alice); err != nil {
		t.Fatal(err)
	}
	// code removed: the link says so
	_ = r.st.DeleteCode(context.Background(), r.code.ID)
	r.start(alice, r.code.Code)
	if r.tg.last().text != r.def(texts.KeyUnknown) {
		t.Fatal(r.tg.last())
	}
}

func TestPointedElsewhereKeepsTheLink(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	slug := "another-file"
	if _, err := r.st.PatchCode(ctx, r.code.ID, store.CodePatch{Slug: &slug}); err != nil {
		t.Fatal(err)
	}
	r.start(alice, r.code.Code)
	c, err := r.ticketOf(r.tg.last(), alice)
	if err != nil || c.Slug != "another-file" {
		t.Fatal(c, err)
	}
}

func TestExternalTargetNoTicket(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	ext, _ := r.st.AddExternalTarget(ctx, "Other", "other_service_bot")
	c1, _ := r.st.AddCode(ctx, ext.ID, "ref_Abc", "", "")
	c2, _ := r.st.AddCode(ctx, ext.ID, "", "Home", "")
	r.start(alice, c1.Code)
	if u := r.tg.last().kb.InlineKeyboard[0][0].URL; u != "https://t.me/other_service_bot?start=ref_Abc" {
		t.Fatal(u)
	}
	r.start(alice, c2.Code)
	if u := r.tg.last().kb.InlineKeyboard[0][0].URL; u != "https://t.me/other_service_bot" {
		t.Fatal(u)
	}
	// checks still apply to an external target
	_ = r.st.Ban(ctx, alice, owner, "")
	r.start(alice, c1.Code)
	if r.tg.last().kb != nil {
		t.Fatal("banned user got a link")
	}
}

func TestNoEncryptionKeyIsATryLaterNotALeak(t *testing.T) {
	r := setup(t)
	b, _ := bot.New(r.tg, r.st, bot.Config{Username: "g", Box: &secretbox.Box{}, Limiter: &bot.MemoryLimiter{}, Words: r.words}, func() time.Time { return r.now }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	b.Handle(context.Background(), tg.Update{Message: &tg.Message{From: &tg.User{ID: alice}, Chat: tg.Chat{ID: alice, Type: "private"}, Text: "/start " + r.code.Code}})
	s := r.tg.last()
	if s.text != r.def(texts.KeyTryLater) {
		t.Fatal(s.text)
	}
}

func TestOwnerTextsAreEscapedAndEditable(t *testing.T) {
	r := setup(t)
	r.setting(texts.KeyWelcome, "Hi <b>there</b> & welcome")
	r.say(alice, "/start")
	if got := r.tg.last().text; got != "Hi &lt;b&gt;there&lt;/b&gt; &amp; welcome" || htmlcheck.ValidateHTML(got) != "" {
		t.Fatal(got)
	}
	r.setting(texts.KeyReady, "Go: {title}")
	r.setting(texts.KeyBtnGet, "GET")
	r.start(alice, r.code.Code)
	s := r.tg.last()
	if s.text != "Go: Movie" || s.kb.InlineKeyboard[0][0].Text != "GET" {
		t.Fatal(s)
	}
}

// Every message the bot can produce is valid Telegram HTML, every callback is
// ≤ 64 bytes and has a handler, rows have at most two buttons and a page has
// at most one coloured button.
func TestEveryScreenValid(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.lock(-1001, "Chan <&>", "https://t.me/chan")
	r.lock(-1002, "", "")
	r.setting(texts.KeyRobotOn, "1")
	r.setting(texts.KeyRatePerMin, "2")
	ext, _ := r.st.AddExternalTarget(ctx, "E", "ext_service_bot")
	ce, _ := r.st.AddCode(ctx, ext.ID, "p", "", "")
	check := func(label string) {
		t.Helper()
		r.tg.mu.Lock()
		defer r.tg.mu.Unlock()
		for _, o := range r.tg.out {
			if m := htmlcheck.ValidateHTML(o.text); m != "" {
				t.Errorf("%s: invalid HTML (%s): %q", label, m, o.text)
			}
			if strings.TrimSpace(o.text) == "" {
				t.Errorf("%s: empty message", label)
			}
			if o.kb == nil {
				continue
			}
			colored := 0
			for _, row := range o.kb.InlineKeyboard {
				if len(row) > 2 {
					t.Errorf("%s: %d buttons in a row", label, len(row))
				}
				for _, b := range row {
					if b.Style != "" {
						colored++
					}
					if b.Text == "" || (b.URL == "") == (b.CallbackData == "") {
						t.Errorf("%s: malformed button %+v", label, b)
					}
					if len(b.CallbackData) > 64 {
						t.Errorf("%s: callback too long %q", label, b.CallbackData)
					}
					if b.CallbackData != "" && !strings.HasPrefix(b.CallbackData, "ck:") && !strings.HasPrefix(b.CallbackData, "rb:") {
						t.Errorf("%s: no handler for %q", label, b.CallbackData)
					}
				}
			}
			if colored > 1 {
				t.Errorf("%s: %d coloured buttons", label, colored)
			}
		}
		r.tg.out = nil
	}
	// replay every kind of screen
	r.say(alice, "/start")
	r.say(alice, "/help")
	r.say(alice, "/panel")
	r.say(owner, "/panel")
	r.start(alice, "unknown1")
	r.start(alice, r.code.Code)       // robot
	r.press(alice, "rb:"+r.code.Code) // wall (getChat fails for -1002: default button)
	r.press(alice, "ck:"+r.code.Code)
	r.start(alice, r.code.Code) // rate limited (limit 2)
	check("wall/robot/rate")
	r.setting(texts.KeyRatePerMin, "0")
	r.tg.failing[-1001] = true
	r.start(alice, r.code.Code)
	check("unverifiable")
	r.tg.failing[-1001] = false
	r.tg.members[[2]int64{-1001, alice}] = "member"
	r.tg.members[[2]int64{-1002, alice}] = "member"
	r.start(alice, r.code.Code)
	r.start(alice, ce.Code)
	_ = r.st.SetTargetEnabled(ctx, r.up.ID, false)
	r.start(alice, r.code.Code)
	_ = r.st.Ban(ctx, alice, owner, "")
	r.start(alice, r.code.Code)
	r.press(alice, "zz:1")
	r.bot.Handle(ctx, tg.Update{CallbackQuery: &tg.CallbackQuery{ID: "x", From: tg.User{ID: alice}, Data: "ck:x"}}) // no message
	check("ok/off/banned")
}

func TestStatusAndLogsHoldNoKeys(t *testing.T) {
	// the pairing key must never reach a log line: build a ticket with a
	// logging bot and make sure nothing printed contains key bytes.
	r := setup(t)
	var sb strings.Builder
	log := slog.New(slog.NewTextHandler(&sb, &slog.HandlerOptions{Level: slog.LevelDebug}))
	b, _ := bot.New(r.tg, r.st, bot.Config{Username: "g", Box: r.box, Limiter: &bot.MemoryLimiter{}, Words: r.words}, func() time.Time { return r.now }, log)
	b.Handle(context.Background(), tg.Update{Message: &tg.Message{From: &tg.User{ID: alice}, Chat: tg.Chat{ID: alice, Type: "private"}, Text: "/start " + r.code.Code}})
	_, key, _ := r.st.TargetKey(context.Background(), r.box, r.up.ID)
	p := guardv1.Pairing{Guardian: "g_bot_x", KeyID: 1, Key: key}.Encode()
	if strings.Contains(sb.String(), p) || strings.Contains(sb.String(), string(key[:])) {
		t.Fatal("key in log")
	}
}

// SPEC section 7: membership is checked in exactly one place. With
// "uploader" the guardian shows no wall (and does not ask Telegram) and goes
// straight to the button; the robot check and bans still apply.
func TestMembershipCheckedInTheUploaderSkipsTheGuardiansLocks(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.lock(-1001, "Main channel", "https://t.me/mainchan")

	r.start(alice, r.code.Code) // default: the guardian checks
	if r.tg.last().kb.InlineKeyboard[0][0].URL != "https://t.me/mainchan" {
		t.Fatalf("the guardian must show its wall: %+v", r.tg.last())
	}
	if err := r.st.SetTargetMembership(ctx, r.up.ID, store.MembershipUploader); err != nil {
		t.Fatal(err)
	}
	r.tg.failing[-1001] = true // would be "cannot check" if the guardian asked
	r.start(alice, r.code.Code)
	if _, err := r.ticketOf(r.tg.last(), alice); err != nil {
		t.Fatalf("straight to the button: %+v %v", r.tg.last(), err)
	}
	// the robot check is still the guardian's
	r.setting(texts.KeyRobotOn, "1")
	r.start(alice+1, r.code.Code)
	if r.counter(store.KindSent) != 1 || r.refusals(bot.ReasonRobot) != 1 {
		t.Fatal("the robot check must still apply")
	}
	// back to the guardian: the wall returns
	if err := r.st.SetTargetMembership(ctx, r.up.ID, store.MembershipGuardian); err != nil {
		t.Fatal(err)
	}
	r.tg.failing[-1001] = false
	r.setting(texts.KeyRobotOn, "0")
	r.start(alice+2, r.code.Code)
	if r.tg.last().kb.InlineKeyboard[0][0].URL != "https://t.me/mainchan" {
		t.Fatal("the wall must be back")
	}
}

func TestAnExternalBotIsAlwaysCheckedByTheGuardian(t *testing.T) {
	r := setup(t)
	ext, err := r.st.AddExternalTarget(context.Background(), "Other", "other_bot")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.st.SetTargetMembership(context.Background(), ext.ID, store.MembershipUploader); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("an external target cannot move membership to itself: %v", err)
	}
	if err := r.st.SetTargetMembership(context.Background(), ext.ID, "x"); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("%v", err)
	}
	if err := r.st.SetTargetMembership(context.Background(), 9999, store.MembershipGuardian); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("%v", err)
	}
}

func TestOwnerTextsFillServiceKeysEscaped(t *testing.T) {
	r := setup(t)
	var asked []string
	req := textkeys.RequesterFunc(func(_ context.Context, keys []string) (textkeys.Reply, error) {
		asked = append(asked, keys...)
		rep := textkeys.Reply{Values: map[string]string{}}
		for _, k := range keys {
			if k == "currency.bitcoin" {
				rep.Values[k] = "<120> & co"
			} else {
				rep.Unknown = append(rep.Unknown, k)
			}
		}
		return rep, nil
	})
	b, err := bot.New(r.tg, r.st, bot.Config{Username: "g", Box: r.box, Limiter: &bot.MemoryLimiter{}, Words: newWords(t, r.st, textkeys.New(req))},
		func() time.Time { return r.now }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot, r.words = b, nil
	r.setting(texts.KeyWelcome, "BTC {{currency.bitcoin}} <b> {{no.such}}")
	r.say(alice, "/start")
	got := r.tg.last().text
	if got != "BTC &lt;120&gt; &amp; co &lt;b&gt; {{no.such}}" || htmlcheck.ValidateHTML(got) != "" {
		t.Fatal(got)
	}
	// What a user types is never run through the keys: the replies to it
	// ask for the owner's keys only.
	asked = nil
	r.say(alice, "{{user.typed}}")
	for _, k := range asked {
		if k == "user.typed" {
			t.Fatal("a user's message was sent to the key service")
		}
	}
}
