package bot_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/features"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/member/internal/admin"
	"github.com/mrjvadi/products/member/internal/bot"
	"github.com/mrjvadi/products/member/internal/botcopy"
	"github.com/mrjvadi/products/member/internal/lang"
	"github.com/mrjvadi/products/member/internal/settings"
	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/testdb"
	"github.com/mrjvadi/products/member/internal/texts"
)

const (
	owner    = int64(1)
	viewer   = int64(2) // admin with stats only
	stranger = int64(66)
	chat     = int64(-100)
)

var t0 = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

type sent struct {
	chat int64
	edit bool
	text string
	kb   *tg.InlineKeyboardMarkup
}

type fakeTG struct {
	mu     sync.Mutex
	out    []sent
	toasts []string
}

func (f *fakeTG) GetUpdatesFor(ctx context.Context, _ int64, _ time.Duration, _ []string) ([]tg.Update, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (f *fakeTG) SendMessage(_ context.Context, c int64, text string, kb *tg.InlineKeyboardMarkup) (tg.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.out = append(f.out, sent{chat: c, text: text, kb: kb})
	return tg.Message{MessageID: 1}, nil
}
func (f *fakeTG) EditMessageText(_ context.Context, c, _ int64, text string, kb *tg.InlineKeyboardMarkup) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.out = append(f.out, sent{chat: c, edit: true, text: text, kb: kb})
	return nil
}
func (f *fakeTG) AnswerCallbackQuery(_ context.Context, _, text string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.toasts = append(f.toasts, text)
	return nil
}
func (f *fakeTG) last() sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.out) == 0 {
		return sent{}
	}
	return f.out[len(f.out)-1]
}
func (f *fakeTG) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.out) }

type fakeReg struct{ my, rechecked []int64 }

func (f *fakeReg) OnMyChatMember(_ context.Context, u tg.ChatMemberUpdated) {
	f.my = append(f.my, u.Chat.ID)
}
func (f *fakeReg) Recheck(ctx context.Context, c int64) (store.Channel, error) {
	f.rechecked = append(f.rechecked, c)
	return store.Channel{ChatID: c}, nil
}

type fakeEv struct{ members, requests int }

func (f *fakeEv) OnChatMember(context.Context, tg.ChatMemberUpdated) { f.members++ }
func (f *fakeEv) OnJoinRequest(context.Context, tg.ChatJoinRequest)  { f.requests++ }

type fakeCache struct{ n int }

func (f *fakeCache) OnMyChatMember(tg.ChatMemberUpdated) { f.n++ }

type rig struct {
	b     *bot.Bot
	tg    *fakeTG
	st    *store.Store
	reg   *fakeReg
	ev    *fakeEv
	cache *fakeCache
}

func setup(t *testing.T, panel string) *rig { return setupWith(t, panel, nil) }

// setupWith lets a test give the bot more of the Bot API than fakeTG has.
func setupWith(t *testing.T, panel string, wrap func(*fakeTG) any) *rig {
	t.Helper()
	st, err := store.Open(context.Background(), testdb.New(t).AppDSN, "inst_B")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	ctx := context.Background()
	_ = st.EnsureOwner(ctx, owner)
	_, _ = st.ChangeAdmin(ctx, owner, viewer, &admin.Perms{Stats: true})
	_, _ = st.Observe(ctx, store.Observation{ChatID: chat, Title: "News <b>", OK: true, By: owner, At: t0})
	r := &rig{tg: &fakeTG{}, st: st, reg: &fakeReg{}, ev: &fakeEv{}, cache: &fakeCache{}}
	sw, err := features.New(settings.Features(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	speech, err := botcopy.NewLang(ctx, st, kitlang.BotOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var api bot.Telegram = r.tg
	if wrap != nil {
		api = wrap(r.tg).(bot.Telegram)
	}
	r.b, err = bot.New(api, st, r.reg, r.ev, r.cache, bot.Config{Lang: speech, Users: kitlang.PGUsers{Pool: st.Pool()}, Username: "my_member_bot", PanelURL: panel, Features: sw,
		BusUp: func() bool { return true }, Paired: func(context.Context) ([]string, error) { return []string{"up_bot"}, nil }},
		func() time.Time { return t0 }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func msg(from int64, text string) tg.Update {
	return tg.Update{Message: &tg.Message{From: &tg.User{ID: from}, Chat: tg.Chat{ID: from, Type: "private"}, Text: text}}
}

func press(from int64, data string) tg.Update {
	return tg.Update{CallbackQuery: &tg.CallbackQuery{ID: "q", From: tg.User{ID: from}, Data: data,
		Message: &tg.Message{MessageID: 5, Chat: tg.Chat{ID: from, Type: "private"}}}}
}

func buttons(s sent) []tg.InlineKeyboardButton {
	var out []tg.InlineKeyboardButton
	if s.kb == nil {
		return nil
	}
	for _, r := range s.kb.InlineKeyboard {
		out = append(out, r...)
	}
	return out
}

func hasButton(s sent, label string) *tg.InlineKeyboardButton {
	for _, b := range buttons(s) {
		if strings.Contains(b.Text, label) {
			return &b
		}
	}
	return nil
}

func TestTheBotAsksTelegramForEveryUpdateKindItNeeds(t *testing.T) {
	want := map[string]bool{"message": true, "callback_query": true, "my_chat_member": true, "chat_member": true, "chat_join_request": true}
	for _, a := range bot.AllowedUpdates() {
		delete(want, a)
	}
	if len(want) != 0 {
		t.Fatal("missing from allowed_updates:", want)
	}
}

// M9
func TestAPersonWhoIsNotAnAdminGetsOneLineAndNothingElse(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	r.b.Handle(ctx, msg(stranger, "/start"))
	got := r.tg.last()
	if got.text != strangerLine || got.kb != nil || r.tg.count() != 1 {
		t.Fatal(got)
	}
	r.b.Handle(ctx, press(stranger, "cs:0"))
	if r.tg.count() != 1 || r.tg.toasts[0] != strangerLine {
		t.Fatal("a stranger pressed a button and got a screen", r.tg.out)
	}
	if strings.Contains(got.text, "News") {
		t.Fatal("leaked a channel")
	}
}

// M9
func TestTheBotNeverSpeaksInAChannelOrGroup(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	r.b.Handle(ctx, tg.Update{Message: &tg.Message{From: &tg.User{ID: owner}, Chat: tg.Chat{ID: chat, Type: "channel"}, Text: "/start"}})
	r.b.Handle(ctx, tg.Update{Message: &tg.Message{From: &tg.User{ID: owner}, Chat: tg.Chat{ID: -5, Type: "supergroup"}, Text: "/panel"}})
	if r.tg.count() != 0 {
		t.Fatal("the bot wrote outside a private chat", r.tg.out)
	}
}

// M10
func TestJoinRequestsAndMembershipEventsGetNoReplyAndNoAction(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	r.b.Handle(ctx, tg.Update{ChatJoinRequest: &tg.ChatJoinRequest{Chat: tg.Chat{ID: chat}, From: tg.User{ID: 7}}})
	r.b.Handle(ctx, tg.Update{ChatMember: &tg.ChatMemberUpdated{Chat: tg.Chat{ID: chat}}})
	if r.tg.count() != 0 || r.ev.requests != 1 || r.ev.members != 1 {
		t.Fatal(r.tg.out, r.ev)
	}
}

func TestTheBotsOwnStandingGoesToTheCacheAndTheRegistry(t *testing.T) {
	r := setup(t, "")
	r.b.Handle(context.Background(), tg.Update{MyChatMember: &tg.ChatMemberUpdated{Chat: tg.Chat{ID: chat, Type: "channel"}}})
	if r.cache.n != 1 || len(r.reg.my) != 1 {
		t.Fatal(r.cache, r.reg)
	}
}

func TestHomeShowsCountsHealthAndTheAddToChannelLinkWithInviteRights(t *testing.T) {
	r := setup(t, "https://panel.example/go/x")
	r.b.Handle(context.Background(), msg(owner, "/start"))
	s := r.tg.last()
	add := hasButton(s, "افزودن به کانال")
	if add == nil || add.URL != "https://t.me/my_member_bot?startchannel&admin=invite_users" {
		t.Fatal(add)
	}
	for _, label := range []string{"کانال‌ها", "ربات‌های وصل", "آمار", "پنل وب"} {
		if hasButton(s, label) == nil {
			t.Errorf("no %q button", label)
		}
	}
	if !strings.Contains(s.text, "1") || !strings.Contains(s.text, "همه‌چیز آماده است") {
		t.Fatal(s.text)
	}
	primary := 0
	for _, b := range buttons(s) {
		if b.Style != "" {
			primary++
		}
	}
	if primary != 1 {
		t.Fatal("one colored button per screen, got", primary)
	}
}

func TestWithoutAPanelThereIsNoPanelButton(t *testing.T) {
	r := setup(t, "")
	r.b.Handle(context.Background(), msg(owner, "/start"))
	if hasButton(r.tg.last(), "پنل وب") != nil {
		t.Fatal("a panel button without a panel")
	}
}

func TestHomeAdmitsWhenTheBusIsDownAndWhenAChannelIsLost(t *testing.T) {
	r := setup(t, "")
	_, _ = r.st.Observe(context.Background(), store.Observation{ChatID: -200, Title: "Gone", Reason: "removed", By: owner, At: t0})
	r.b.Handle(context.Background(), msg(owner, "/start"))
	if !strings.Contains(r.tg.last().text, "در دسترس نیست") {
		t.Fatal(r.tg.last().text)
	}
}

func TestChannelPageShowsStateEscapedTitleAndToggles(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	r.b.Handle(ctx, press(owner, "c:-100"))
	s := r.tg.last()
	if !s.edit || !strings.Contains(s.text, "News &lt;b&gt;") || strings.Contains(s.text, "<b>News <b>") {
		t.Fatal("the title must be escaped", s.text)
	}
	if hasButton(s, "درخواست عضویت: قبول") == nil || hasButton(s, "بررسی دوباره") == nil {
		t.Fatal(buttons(s))
	}
	r.b.Handle(ctx, press(owner, "t:-100"))
	if c, _ := r.st.Channel(ctx, chat); c.AcceptRequests {
		t.Fatal("not toggled")
	}
	if hasButton(r.tg.last(), "درخواست عضویت: رد") == nil {
		t.Fatal("the button did not flip")
	}
	r.b.Handle(ctx, press(owner, "r:-100"))
	if len(r.reg.rechecked) != 1 {
		t.Fatal("no re-check")
	}
}

func TestAnAdminWithoutThePermissionSeesNoEditButtonsAndCannotPressThem(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	r.b.Handle(ctx, press(viewer, "c:-100"))
	if hasButton(r.tg.last(), "بررسی دوباره") != nil {
		t.Fatal("an edit button for a viewer")
	}
	n := r.tg.count()
	r.b.Handle(ctx, press(viewer, "t:-100"))
	r.b.Handle(ctx, press(viewer, "r:-100"))
	r.b.Handle(ctx, press(viewer, "b"))
	if c, _ := r.st.Channel(ctx, chat); !c.AcceptRequests || len(r.reg.rechecked) != 0 || r.tg.count() != n {
		t.Fatal("a viewer changed something")
	}
	for _, toast := range r.tg.toasts[1:] {
		if toast != fa(texts.NoPermission) {
			t.Fatal(toast)
		}
	}
	r.b.Handle(ctx, press(viewer, "s"))
	if !strings.Contains(r.tg.last().text, "آمار") {
		t.Fatal("a stats admin cannot see stats")
	}
}

func TestChannelListIsPagedAndEmptyStateHasTheNextStep(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	for i := int64(2); i <= 8; i++ {
		_, _ = r.st.Observe(ctx, store.Observation{ChatID: -100 * i, Title: "Ch", OK: true, By: owner, At: t0})
	}
	r.b.Handle(ctx, press(owner, "cs:0"))
	s := r.tg.last()
	if hasButton(s, "▶️ بعدی") == nil || !strings.Contains(s.text, "صفحهٔ 1 از 2") {
		t.Fatal(s.text, buttons(s))
	}
	r.b.Handle(ctx, press(owner, "cs:1"))
	if hasButton(r.tg.last(), "◀️ قبلی") == nil {
		t.Fatal("no way back")
	}
	r.b.Handle(ctx, press(owner, "cs:99")) // a stale page is clamped, not an error
	if r.tg.last().text == "" {
		t.Fatal("empty screen")
	}

	empty := setup(t, "")
	_, _ = empty.st.Channels(ctx)
	st2, _ := store.Open(ctx, testdb.New(t).AppDSN, "inst_empty")
	t.Cleanup(st2.Close)
	_ = st2.EnsureOwner(ctx, owner)
	sw2, _ := features.New(settings.Features(), st2, nil)
	speech2, _ := botcopy.NewLang(ctx, st2, kitlang.BotOptions{})
	e, _ := bot.New(empty.tg, st2, empty.reg, empty.ev, empty.cache, bot.Config{Username: "b", Features: sw2, Lang: speech2}, func() time.Time { return t0 }, nil)
	e.Handle(ctx, press(owner, "cs:0"))
	if hasButton(empty.tg.last(), "افزودن به کانال") == nil {
		t.Fatal("an empty list without a next step")
	}
}

func TestMalformedButtonDataDoesNothing(t *testing.T) {
	r := setup(t, "")
	for _, d := range []string{"", "zzz", "c:abc", "c:5", "t:", "x:-100"} {
		r.b.Handle(context.Background(), press(owner, d))
	}
	if r.tg.count() != 0 {
		t.Fatal(r.tg.out)
	}
}

func TestStatsScreenSumsTheWeekAndNamesTheLinks(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	_ = r.st.Bump(ctx, t0, chat, store.KindJoined, "ads")
	_ = r.st.Bump(ctx, t0.AddDate(0, 0, -2), chat, store.KindJoined, "")
	r.b.Handle(ctx, press(owner, "s"))
	s := r.tg.last().text
	if !strings.Contains(s, "ads") || !strings.Contains(s, "ورود 1") || !strings.Contains(s, "ورود 2") {
		t.Fatal(s)
	}
}

func TestPanicInOneUpdateDoesNotStopTheLoop(t *testing.T) {
	r := setup(t, "")
	r.b.Handle(context.Background(), tg.Update{CallbackQuery: &tg.CallbackQuery{ID: "q", From: tg.User{ID: owner}, Data: "h"}}) // no message
	r.b.Handle(context.Background(), msg(owner, "/help"))
	if !strings.Contains(r.tg.last().text, "راهنما") {
		t.Fatal(r.tg.last())
	}
}

// strangerLine is the default line for a person who does not run the bot; the
// tests' people have no name.
var strangerLine = func() string {
	var out string
	words := botcopy.Defaults()
	_ = words.Say(context.Background(), 0, botcopy.KeyStranger, nil, func(html string) error { out = html; return nil })
	return out
}()

func TestWithStatsOffTheButtonTheScreenAndTodaysNumbersAreGone(t *testing.T) {
	r := setup(t, "")
	if err := r.st.SetSetting(t.Context(), "feature.stats", "0"); err != nil {
		t.Fatal(err)
	}
	r.b.Handle(t.Context(), msg(owner, "/start"))
	for _, row := range r.tg.last().kb.InlineKeyboard {
		for _, b := range row {
			if b.CallbackData == "s" {
				t.Fatal("the statistics button is still there")
			}
		}
	}
	r.b.Handle(t.Context(), press(owner, "s")) // an old button
	if last := r.tg.toasts[len(r.tg.toasts)-1]; !strings.Contains(last, "خاموش") || strings.Contains(r.tg.last().text, "آمار</b>") {
		t.Fatal(last, r.tg.last().text)
	}
	r.b.Handle(t.Context(), press(owner, "c:-100"))
	if strings.Contains(r.tg.last().text, "امروز") {
		t.Fatal(r.tg.last().text)
	}
}

// fa is the default Persian words of a key.
func fa(key string) string {
	b, err := lang.New(nil)
	if err != nil {
		panic(err)
	}
	return b.Printer("fa").T(key)
}
