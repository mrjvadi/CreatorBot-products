package bot_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/bot"
	"github.com/mrjvadi/products/promo/internal/botcopy"
	"github.com/mrjvadi/products/promo/internal/fleet"
	"github.com/mrjvadi/products/promo/internal/members"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/testdb"
	"github.com/mrjvadi/products/promo/internal/texts"
)

const (
	owner    = int64(1)
	viewer   = int64(2) // stats only
	stranger = int64(66)
)

var t0 = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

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
func (f *fakeTG) lastToast() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.toasts) == 0 {
		return ""
	}
	return f.toasts[len(f.toasts)-1]
}

type fakeMembers struct{ chs []linkv1.Channel }

func (f fakeMembers) Channels(context.Context) (members.Listing, error) {
	l := members.Listing{Enabled: true}
	for _, c := range f.chs {
		l.Channels = append(l.Channels, memberlink.Channel{Channel: c, Member: "member_bot"})
	}
	return l, nil
}

type fakeFleet struct{ n int }

func (f fakeFleet) Bots(context.Context) ([]fleet.Bot, error) {
	out := make([]fleet.Bot, f.n)
	for i := range out {
		out[i] = fleet.Bot{Pair: link.Pair{Address: fmt.Sprintf("%026d", i)}}
	}
	return out, nil
}

type rig struct {
	b  *bot.Bot
	tg *fakeTG
	st *store.Store
}

func setup(t *testing.T, panel string) *rig {
	t.Helper()
	return setupWith(t, panel, nil)
}

// setupWith is setup with the wizard's draft store chosen (nil: in memory).
func setupWith(t *testing.T, panel string, drafts botkit.Store) *rig {
	t.Helper()
	st, err := store.Open(context.Background(), testdb.New(t).AppDSN, "inst_B")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	ctx := context.Background()
	_ = st.EnsureOwner(ctx, owner)
	_, _ = st.ChangeAdmin(ctx, owner, viewer, &admin.Perms{Stats: true})
	r := &rig{tg: &fakeTG{}, st: st}
	chs := fakeMembers{[]linkv1.Channel{{ChatID: -100, Title: "News <b>", URL: "https://t.me/news", OK: true},
		{ChatID: -200, Title: "Lost", URL: "https://t.me/lost", OK: false}}}
	r.b, err = bot.New(r.tg, st, chs, fakeFleet{2}, bot.Config{Username: "promo_bot", PanelURL: panel, BusUp: func() bool { return true }, Drafts: drafts},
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

func hasButton(s sent, label string) *tg.InlineKeyboardButton {
	if s.kb == nil {
		return nil
	}
	for _, r := range s.kb.InlineKeyboard {
		for _, b := range r {
			if strings.Contains(b.Text, label) {
				return &b
			}
		}
	}
	return nil
}

func (r *rig) tap(user int64, data string) sent {
	r.b.Handle(context.Background(), press(user, data))
	return r.tg.last()
}

func TestAPersonWhoIsNotAnAdminGetsOneLineAndNothingElse(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	r.b.Handle(ctx, msg(stranger, "/start"))
	if got := r.tg.last(); got.text != strangerLine || got.kb != nil || r.tg.count() != 1 {
		t.Fatal(got)
	}
	r.b.Handle(ctx, press(stranger, "n"))
	if r.tg.count() != 1 || r.tg.lastToast() != strangerLine {
		t.Fatal("a stranger pressed a button and got a screen", r.tg.out)
	}
}

func TestTheBotNeverSpeaksInAChannelOrGroup(t *testing.T) {
	r := setup(t, "")
	r.b.Handle(context.Background(), tg.Update{Message: &tg.Message{From: &tg.User{ID: owner}, Chat: tg.Chat{ID: -100, Type: "channel"}, Text: "/start"}})
	if r.tg.count() != 0 {
		t.Fatal(r.tg.out)
	}
}

func TestTheBotAsksTelegramOnlyForMessagesAndButtons(t *testing.T) {
	if got := bot.AllowedUpdates(); len(got) != 2 {
		t.Fatal(got)
	}
}

func TestTheHomeShowsCountsAndTheDoors(t *testing.T) {
	r := setup(t, "https://hub/go/x")
	r.b.Handle(context.Background(), msg(owner, "/start"))
	got := r.tg.last()
	if !strings.Contains(got.text, "ربات‌های وصل: 2") || hasButton(got, fa.T(texts.BtnNewAd)) == nil || hasButton(got, fa.T(texts.BtnPanel)) == nil ||
		hasButton(got, fa.T(texts.BtnNewAd)).Style != "primary" {
		t.Fatal(got)
	}
	r2 := setup(t, "")
	r2.b.Handle(context.Background(), msg(owner, "/start"))
	if hasButton(r2.tg.last(), fa.T(texts.BtnPanel)) != nil {
		t.Fatal("a panel button with no panel")
	}
}

// The wizard: channel -> mode -> where -> when -> confirm.
func TestTheWizardMakesARunningAdInFourSteps(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	s := r.tap(owner, "n")
	if hasButton(s, "News") == nil || hasButton(s, "Lost") != nil {
		t.Fatal("only healthy channels are offered:", s)
	}
	if !strings.Contains(s.text, "&lt;b&gt;") && strings.Contains(s.text, "<b>News") {
		t.Fatal("a title became markup")
	}
	r.tap(owner, "wc:-100")
	r.tap(owner, "wm:1")
	r.tap(owner, "wa")
	s = r.tap(owner, "ww:"+texts.WhenNight)
	if hasButton(s, fa.T(texts.BtnStart)) == nil || !strings.Contains(s.text, fa.T("mode.must")) {
		t.Fatal(s)
	}
	s = r.tap(owner, "wy")
	list, _ := r.st.Ads(ctx)
	if len(list) != 1 || list[0].State != ads.Active || !list[0].Mandatory || list[0].ChatID != -100 || list[0].URL != "https://t.me/news" ||
		len(list[0].Windows) != 1 || list[0].Windows[0].From != 1200 || list[0].Windows[0].To != 120 || list[0].Target.Kind != ads.TargetAll {
		t.Fatal(list)
	}
	if hasButton(s, fa.T(texts.BtnPause)) == nil {
		t.Fatal("the new ad's page offers pause:", s)
	}
	// a second tap on the same button cannot make a second ad
	r.tap(owner, "wy")
	if list, _ := r.st.Ads(ctx); len(list) != 1 || r.tg.lastToast() != texts.WizardExpired(fa) {
		t.Fatal(len(list), r.tg.lastToast())
	}
}

func TestAChannelLinkTypedInTheChatMakesAnOptionalAd(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	r.tap(owner, "n")
	r.b.Handle(ctx, msg(owner, "https://t.me/mychannel"))
	s := r.tg.last()
	if hasButton(s, fa.T(texts.BtnMust)) == nil {
		t.Fatal(s)
	}
	r.tap(owner, "wm:1") // a typed link has no chat to check: it can only be a suggestion
	r.tap(owner, "wa")
	r.tap(owner, "ww:"+texts.WhenAlways)
	r.tap(owner, "wy")
	list, _ := r.st.Ads(ctx)
	if len(list) != 1 || list[0].Mandatory || list[0].ChatID != 0 || list[0].Title != "@mychannel" || len(list[0].Windows) != 0 {
		t.Fatal(list)
	}
	r.tap(owner, "n")
	r.b.Handle(ctx, msg(owner, "not a link"))
	if got := r.tg.last(); got.text != fa.T(texts.BadLink) {
		t.Fatal(got)
	}
}

func TestTheWizardCanTargetTags(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	vip, _ := r.st.CreateTag(ctx, "vip")
	r.tap(owner, "n")
	r.tap(owner, "wc:-100")
	r.tap(owner, "wm:0")
	s := r.tap(owner, "wg")
	if hasButton(s, "vip") == nil {
		t.Fatal(s)
	}
	if s = r.tap(owner, fmt.Sprintf("wt:%d", vip.ID)); hasButton(s, "✅ vip") == nil {
		t.Fatal(s)
	}
	r.tap(owner, "wd")
	s = r.tap(owner, "ww:"+texts.WhenFriday)
	if !strings.Contains(s.text, "vip") {
		t.Fatal(s)
	}
	r.tap(owner, "wy")
	list, _ := r.st.Ads(ctx)
	if len(list) != 1 || list[0].Target.Kind != ads.TargetTags || len(list[0].Target.Tags) != 1 || list[0].Windows[0].Days != 1<<5 {
		t.Fatal(list)
	}
}

func TestChoosingNoTagsStaysOnTheTagStep(t *testing.T) {
	r := setup(t, "")
	vip, _ := r.st.CreateTag(context.Background(), "vip")
	_ = vip
	r.tap(owner, "n")
	r.tap(owner, "wc:-100")
	r.tap(owner, "wm:0")
	r.tap(owner, "wg")
	if s := r.tap(owner, "wd"); !strings.Contains(s.text, "برچسب‌ها را انتخاب کنید") {
		t.Fatal(s)
	}
}

func TestAWizardButtonWithNoDraftSaysItIsOver(t *testing.T) {
	r := setup(t, "")
	r.tap(owner, "wm:1")
	if r.tg.lastToast() != texts.WizardExpired(fa) {
		t.Fatal(r.tg.lastToast())
	}
	r.tap(owner, "n")
	r.b.Handle(context.Background(), msg(owner, "/cancel"))
	r.tap(owner, "wa")
	if r.tg.lastToast() != texts.WizardExpired(fa) {
		t.Fatal("a cancelled wizard went on")
	}
}

func TestOnlyAnAdminWithTheAdsRightMakesOrChangesAds(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	spec, _ := ads.Spec{ChatID: -100, Title: "News", URL: "https://t.me/news"}.Normalize()
	a, _ := r.st.CreateAd(ctx, spec, owner)
	for _, data := range []string{"n", "wa", "l:0", fmt.Sprintf("a:%d", a.ID), fmt.Sprintf("r:%d", a.ID), fmt.Sprintf("E:%d", a.ID)} {
		before := r.tg.count()
		r.b.Handle(ctx, press(viewer, data))
		if r.tg.count() != before || r.tg.lastToast() != fa.T(texts.NoPermission) && r.tg.lastToast() != texts.WizardExpired(fa) {
			t.Errorf("%s: the stats-only admin got through (%q)", data, r.tg.lastToast())
		}
	}
	if got, _ := r.st.Ad(ctx, a.ID); got.State != ads.Draft {
		t.Fatal("the state changed", got.State)
	}
	if s := r.tap(viewer, "s"); !strings.Contains(s.text, "آمار") {
		t.Fatal("stats are for the stats right:", s)
	}
}

func TestPauseResumeAndEndFromTheAdPage(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	spec, _ := ads.Spec{ChatID: -100, Title: "News", URL: "https://t.me/news"}.Normalize()
	a, _ := r.st.CreateAd(ctx, spec, owner)
	id := fmt.Sprint(a.ID)
	if s := r.tap(owner, "r:"+id); hasButton(s, fa.T(texts.BtnPause)) == nil || r.tg.lastToast() != fa.T(texts.UpdatedButton) {
		t.Fatal(s, r.tg.lastToast())
	}
	if s := r.tap(owner, "p:"+id); hasButton(s, fa.T(texts.BtnResume)) == nil || !strings.Contains(s.text, "متوقف") {
		t.Fatal(s)
	}
	if s := r.tap(owner, "e:"+id); hasButton(s, fa.T(texts.BtnConfirm)) == nil || hasButton(s, fa.T(texts.BtnConfirm)).Style != "danger" {
		t.Fatal("ending asks first:", s)
	}
	if got, _ := r.st.Ad(ctx, a.ID); got.State != ads.Paused {
		t.Fatal("asking changed the state", got.State)
	}
	s := r.tap(owner, "E:"+id)
	got, _ := r.st.Ad(ctx, a.ID)
	if got.State != ads.Ended || hasButton(s, fa.T(texts.BtnPause)) != nil || hasButton(s, fa.T(texts.BtnEnd)) != nil {
		t.Fatal(got.State, s)
	}
	if r.tap(owner, "r:"+id); r.tg.lastToast() != fa.T(texts.Stale) {
		t.Fatal("resuming an ended ad:", r.tg.lastToast())
	}
}

func TestTheListIsPagedAndTheEmptyListPointsToTheNextStep(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	if s := r.tap(owner, "l:0"); s.text != texts.NoAds(fa) || hasButton(s, fa.T(texts.BtnNewAd)) == nil {
		t.Fatal(s)
	}
	spec, _ := ads.Spec{ChatID: -100, Title: "News", URL: "https://t.me/news"}.Normalize()
	for i := 0; i < 8; i++ {
		_, _ = r.st.CreateAd(ctx, spec, owner)
	}
	s := r.tap(owner, "l:0")
	if !strings.Contains(s.text, "صفحهٔ 1 از 2") || hasButton(s, "▶️") == nil || hasButton(s, "◀️") != nil {
		t.Fatal(s)
	}
	if s = r.tap(owner, "l:1"); hasButton(s, "◀️") == nil || hasButton(s, "▶️") != nil {
		t.Fatal(s)
	}
}

func TestStatsShowJoinsAndTheBestAds(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	spec, _ := ads.Spec{ChatID: -100, Title: "Best", URL: "https://t.me/news"}.Normalize()
	a, _ := r.st.CreateAd(ctx, spec, owner)
	_ = r.st.SaveInvite(ctx, store.Invite{Ad: a.ID, Bot: "aaaaaaaaaaaaaaaaaaaaaaaaaa", Name: "p1b1", URL: "https://t.me/+x"})
	_ = r.st.SetJoins(ctx, "p1b1", t0.Format("2006-01-02"), 12, 0)
	s := r.tap(owner, "s")
	if !strings.Contains(s.text, "ورود امروز: 12") || !strings.Contains(s.text, "Best: 12") {
		t.Fatal(s.text)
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
