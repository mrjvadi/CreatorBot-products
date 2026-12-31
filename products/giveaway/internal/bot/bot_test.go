package bot_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/giveaway/internal/bot"
	"github.com/mrjvadi/products/giveaway/internal/domain"
	"github.com/mrjvadi/products/giveaway/internal/i18n"
	"github.com/mrjvadi/products/giveaway/internal/service"
	"github.com/mrjvadi/products/giveaway/internal/store"
	"github.com/mrjvadi/products/giveaway/internal/testfake"
)

type harness struct {
	b     *bot.Bot
	tg    *testfake.Telegram
	svc   *service.Service
	st    *store.Memory
	clock *testfake.Clock
	cmp   *domain.Campaign
	ctx   context.Context
}

func newHarness(plan domain.Plan, premium bool) *harness {
	clock := &testfake.Clock{T: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)}
	st := store.NewMemory()
	svc := service.New(service.Deps{
		Store: st, Membership: testfake.NewMembership(), Clock: clock,
		Seal:   func(b []byte) ([]byte, error) { return append([]byte("s:"), b...), nil },
		Unseal: func(b []byte) ([]byte, error) { return b[2:], nil },
	})
	_ = st.PutInstance(&domain.Instance{ID: "inst", OwnerID: 1, BotUsername: "GiveBot",
		Plan: plan, DefaultLang: "fa", Premium: premium, Settings: domain.DefaultSettings()})
	h := &harness{tg: &testfake.Telegram{}, svc: svc, st: st, clock: clock, ctx: context.Background()}
	h.b = &bot.Bot{InstanceID: "inst", Svc: svc, Store: st, TG: h.tg,
		Secret: []byte("test-secret"), Clock: clock, AdText: "کانال اسپانسر", PremiumIcon: "123"}
	c, err := svc.CreateCampaign(h.ctx, "inst", 1, service.CreateCampaignInput{
		Title: "قرعه‌کشی", PrizeText: "جایزه", WinnersCount: 1,
		StartsAt: clock.T, EndsAt: clock.T.Add(7 * 24 * time.Hour),
		Channels:    []domain.Channel{{ChatID: -100, Title: "کانال", InviteLink: "https://t.me/x"}},
		BaseTickets: 1, InvitePoints: 2,
	})
	if err != nil {
		panic(err)
	}
	h.cmp, err = svc.PublishCampaign(h.ctx, "inst", c.ID, 1)
	if err != nil {
		panic(err)
	}
	return h
}

// callbackData دکمه‌ای با متن داده‌شده را از آخرین پیام پیدا می‌کند.
func (h *harness) callbackData(textPart string) string {
	for _, m := range append(h.tg.Sent, h.tg.Edited...) {
		for _, row := range m.Buttons {
			for _, btn := range row {
				if strings.Contains(btn.Text, textPart) && btn.CallbackData != "" {
					return btn.CallbackData
				}
			}
		}
	}
	return ""
}

func (h *harness) click(t *testing.T, user int64, data string) {
	t.Helper()
	err := h.b.Handle(h.ctx, bot.Update{
		UpdateID: time.Now().UnixNano(), ChatID: user, UserID: user, DisplayName: "کاربر",
		CallbackID: "cb", CallbackData: data, MessageID: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
}

// ناوبری با edit همان پیام است و answerCallback قبل از هر کار دیگری می‌آید.
func TestNavigationEditsAndAnswersFirst(t *testing.T) {
	h := newHarness(domain.PlanPro, false)
	if err := h.b.Handle(h.ctx, bot.Update{UpdateID: 1, ChatID: 100, UserID: 100, Text: "/start"}); err != nil {
		t.Fatal(err)
	}
	data := h.callbackData("کمپین")
	if data == "" {
		t.Fatal("campaigns button not found")
	}
	h.tg.Calls = nil
	h.click(t, 100, data)
	if len(h.tg.Calls) < 2 || h.tg.Calls[0] != "answer" || h.tg.Calls[1] != "edit" {
		t.Fatalf("calls = %v, want [answer edit ...]", h.tg.Calls)
	}
}

// شرکت موفق: لینک دعوت با پیام جدید (ماندگار) و منوی قبلی خنثی با edit.
func TestJoinSendsNewMessageWithInviteLink(t *testing.T) {
	h := newHarness(domain.PlanPro, false)
	_ = h.b.Handle(h.ctx, bot.Update{UpdateID: 1, ChatID: 100, UserID: 100,
		Text: "/start g_" + h.cmp.ID})
	data := h.callbackData("شرکت")
	if data == "" {
		t.Fatal("join button not found")
	}
	h.tg.Calls, h.tg.Sent, h.tg.Edited = nil, nil, nil
	h.click(t, 100, data)
	joined := false
	for _, c := range h.tg.Calls {
		if c == "send" {
			joined = true
		}
	}
	if !joined || len(h.tg.Sent) == 0 || !strings.Contains(h.tg.Sent[0].Text, "t.me/GiveBot?start=g_") {
		t.Fatalf("calls=%v sent=%+v", h.tg.Calls, h.tg.Sent)
	}
	// دابل‌تپ همان دکمه امتیاز دوبل نمی‌سازد.
	h.click(t, 100, data)
	if got := len(h.svc.Participants("inst", h.cmp.ID)); got != 1 {
		t.Fatalf("participants after double tap = %d", got)
	}
}

// callback جعلی، متعلق به کاربر دیگر و منقضی هیچ عملی انجام نمی‌دهد.
func TestForgedAndExpiredCallbackRejected(t *testing.T) {
	h := newHarness(domain.PlanPro, false)
	_ = h.b.Handle(h.ctx, bot.Update{UpdateID: 1, ChatID: 100, UserID: 100, Text: "/start g_" + h.cmp.ID})
	data := h.callbackData("شرکت")
	// جعلی
	h.click(t, 100, "join."+h.cmp.ID+".0.9999999999.deadbeefdeadbeef")
	// دکمه کاربر 100 را کاربر 200 می‌زند
	h.click(t, 200, data)
	// منقضی: ساعت را جلو می‌بریم
	h.clock.Advance(31 * time.Minute)
	h.click(t, 100, data)
	if got := len(h.svc.Participants("inst", h.cmp.ID)); got != 0 {
		t.Fatalf("forged/expired callback joined %d users", got)
	}
}

// اعلام برنده همیشه پیام جدید است.
func TestWinnerAnnouncementIsNewMessage(t *testing.T) {
	h := newHarness(domain.PlanPro, false)
	_, _ = h.svc.Join(h.ctx, "inst", h.cmp.ID, service.JoinInput{TelegramID: 100, DisplayName: "برنده", AccountAgeDays: 365})
	h.tg.Calls = nil
	if err := h.b.AnnounceWinners(h.ctx, -100, i18n.Fa, h.cmp, []int64{100}); err != nil {
		t.Fatal(err)
	}
	if len(h.tg.Calls) != 1 || h.tg.Calls[0] != "send" {
		t.Fatalf("calls = %v, want [send]", h.tg.Calls)
	}
}

// پریمیوم: استایل دکمه برای ربات Premium می‌رود و اگر API رد کند fallback امن دارد؛
// غیرپریمیوم اصلاً استایل نمی‌فرستد.
func TestPremiumButtonStyleAndFallback(t *testing.T) {
	h := newHarness(domain.PlanPro, true)
	h.tg.RejectPremium = true
	if err := h.b.Handle(h.ctx, bot.Update{UpdateID: 1, ChatID: 100, UserID: 100, Text: "/start"}); err != nil {
		t.Fatal(err)
	}
	if len(h.tg.Sent) != 1 {
		t.Fatalf("sent = %d, want 1 after fallback", len(h.tg.Sent))
	}
	for _, row := range h.tg.Sent[0].Buttons {
		for _, btn := range row {
			if btn.Style != "" || btn.IconCustomEmojiID != "" {
				t.Fatal("fallback message still carries premium fields")
			}
		}
	}
	// غیرپریمیوم
	h2 := newHarness(domain.PlanPro, false)
	_ = h2.b.Handle(h2.ctx, bot.Update{UpdateID: 1, ChatID: 100, UserID: 100, Text: "/start"})
	for _, row := range h2.tg.Sent[0].Buttons {
		for _, btn := range row {
			if btn.Style != "" {
				t.Fatal("non-premium bot sent button style")
			}
		}
	}
}

// نسخه رایگان تبلیغ پلتفرم دارد (بدون برچسب «اجباری»)؛ پولی بدون تأیید مالک ندارد.
func TestAdsFreeVsPaid(t *testing.T) {
	free := newHarness(domain.PlanFree, false)
	_ = free.b.Handle(free.ctx, bot.Update{UpdateID: 1, ChatID: 100, UserID: 100, Text: "/start"})
	if !strings.Contains(free.tg.Sent[0].Text, "کانال اسپانسر") {
		t.Fatal("free plan missing platform ad")
	}
	if strings.Contains(free.tg.Sent[0].Text, "اجباری") {
		t.Fatal("mandatory-ad label shown to free user")
	}
	paid := newHarness(domain.PlanPro, false)
	_ = paid.b.Handle(paid.ctx, bot.Update{UpdateID: 1, ChatID: 100, UserID: 100, Text: "/start"})
	if strings.Contains(paid.tg.Sent[0].Text, "کانال اسپانسر") {
		t.Fatal("paid plan shows ad without owner approval")
	}
}

// پیام غیرقابل‌ویرایش: fallback به پیام جدید طبق استاندارد UX.
func TestEditFallbackToNewMessage(t *testing.T) {
	h := newHarness(domain.PlanPro, false)
	_ = h.b.Handle(h.ctx, bot.Update{UpdateID: 1, ChatID: 100, UserID: 100, Text: "/start"})
	data := h.callbackData("کمپین")
	h.tg.FailEdit = true
	h.tg.Calls = nil
	h.click(t, 100, data)
	found := false
	for _, c := range h.tg.Calls {
		if c == "send" {
			found = true
		}
	}
	if !found {
		t.Fatalf("calls = %v, want edit fallback to send", h.tg.Calls)
	}
}
