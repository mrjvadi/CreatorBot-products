package bot_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/bot/ui/uitest"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store/storetest"
)

// Package C, sales: the plans, the payment methods, the payments queue, the
// subscriptions, giving and taking one back, refunds, a code's plan, and the
// user's own buying flow.

const secSales = "C فروش"

// sales gives the rig a payment service on its store, with or without the
// server key that gateway keys need.
func (r *rig) sales(t *testing.T, withKey bool) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("UPLOADER_TEST_OWNER_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Exec(ctx, `select set_config('uploader.instance','inst_bot',false)`)
	if _, err := conn.Exec(ctx, `delete from pay_deposits; delete from pay_events; delete from pay_details; delete from pay_access; delete from pay_cards; delete from pay_methods; delete from series_entitlements; delete from wallet_ledger; delete from wallet_balances; delete from payments; delete from subscriptions; delete from gateway_secrets; delete from sub_plans`); err != nil {
		t.Fatal(err)
	}
	_ = conn.Close(ctx)
	box := &secretbox.Box{}
	if withKey {
		box, _ = secretbox.New(payKey)
	}
	svc := payment.New(payment.Config{Store: r.st, Box: box, Notifier: tgNotifier{r.tg}, BotUser: "mybot",
		Now: func() time.Time { return *r.nowRef }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	bot.SetPayments(svc)
	t.Cleanup(func() { bot.SetPayments(nil) })
}

// newPlan makes a plan through the wizard's own store call.
func (r *rig) newPlan(t *testing.T, title string, price int64, cur pay.Currency, days int) pay.Plan {
	t.Helper()
	p, err := r.st.CreatePlan(context.Background(), pay.Plan{Title: title, PriceMinor: price, Currency: cur, DurationDays: days, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// cardOn turns the card method on with a card number.
func (r *rig) cardOn(t *testing.T) {
	t.Helper()
	num, holder := "6037 9912 3456 7893", "علی رضایی"
	r.press(owner, "pl:ic")
	r.say(owner, num+" "+holder)
	r.press(owner, "pl:mt:card")
}

func firstPlanID(t *testing.T, r *rig) string {
	t.Helper()
	plans, err := r.st.Plans(context.Background(), false)
	if err != nil || len(plans) == 0 {
		t.Fatalf("plans: %v %v", plans, err)
	}
	return strconv.FormatInt(plans[0].ID, 10)
}

func init() {
	nav := uitest.Opts{NavExempt: true}

	RegisterFlow(Flow{Section: secSales, Name: "مرکز و ساخت پلن", Run: func(t *testing.T, h *Harness) {
		h.sales(t, true)
		h.Press(owner, "pl:h") // no method yet: the warning
		h.Press(owner, "pl:ls:0")
		h.Press(owner, "pl:new")
		h.Say(owner, "ماهانه")
		h.Press(owner, "pl:cu:IRT")
		h.Say(owner, "abc") // not a number
		h.Say(owner, "۵۰٬۰۰۰")
		h.Press(owner, "pl:dyi")
		h.Say(owner, "45")
		h.Press(owner, "pl:mk")
		h.Press(owner, "pl:ls:0")
	}})

	RegisterFlow(Flow{Section: secSales, Name: "یک پلن", Run: func(t *testing.T, h *Harness) {
		h.sales(t, true)
		h.newPlan(t, "ماهانه", 50000, pay.IRT, 30)
		id := firstPlanID(t, h.rig)
		h.Press(owner, "pl:o:"+id)
		h.Press(owner, "pl:t:"+id)
		h.Press(owner, "pl:i:"+id+":pr")
		h.Say(owner, "60000")
		h.Press(owner, "pl:i:"+id+":dy")
		h.Say(owner, "5000")   // out of range
		h.Say(owner, "همیشگی") // a lifetime plan
		h.Press(owner, "pl:i:"+id+":dy")
		h.Say(owner, "90")
		h.Press(owner, "pl:i:"+id+":ti")
		h.Say(owner, "سه‌ماهه")
		h.Press(owner, "pl:x:"+id) // the confirmation
		h.Press(owner, "pl:o:"+id) // انصراف
	}})

	RegisterFlow(Flow{Section: secSales, Name: "روش‌های پرداخت", Run: func(t *testing.T, h *Harness) {
		h.sales(t, true)
		h.Press(owner, "pl:ms")
		h.Press(owner, "pl:ic")
		h.Say(owner, "عدد نیست")
		h.Say(owner, "6037 9912 3456 7893 علی رضایی")
		h.Press(owner, "pl:mt:card")
		h.Press(owner, "pl:ia")
		h.Say(owner, "UQDtonAddressForTheShopOfTheRenter1234567890")
		h.Press(owner, "pl:iq")
		h.Say(owner, "۳")
		h.Press(owner, "pl:sb")
		h.Press(owner, "pl:ik:zarinpal") // T12
		h.Say(owner, "00000000-0000-0000-0000-000000000000")
		h.Press(owner, "pl:h")
	}})

	RegisterFlow(Flow{Section: secSales, Name: "کلید درگاه؛ بدون کلید سرور", Run: func(t *testing.T, h *Harness) {
		h.sales(t, false)
		h.Press(owner, "pl:ik:zibal") // E09
	}})

	RegisterFlow(Flow{Section: secSales, Name: "پرداخت‌ها و اشتراک‌ها", Opts: nav, Run: func(t *testing.T, h *Harness) {
		h.sales(t, true)
		h.cleanLocks(t)
		h.cardOn(t)
		h.newPlan(t, "ماهانه", 50000, pay.IRT, 30)
		pid := firstPlanID(t, h.rig)
		h.tg.reset()
		h.Press(user, "pay:p:"+pid)
		h.Press(user, "pay:m:"+pid+":card")
		h.rig.sendPhoto(user, "RCPT-1", "uniq-1")
		payID := idOf(h.lastDataIn(owner, "pa:c:"))
		h.Press(owner, "pl:h")
		h.Press(owner, "pl:pm:p:0")
		h.Press(owner, "pl:po:"+payID+":p")
		h.Press(owner, "pl:pc:"+payID)
		h.Press(owner, "pl:pm:a:0")
		h.Press(owner, "pl:su:0")
		h.Press(owner, "pl:sv:42:"+pid)
		h.Press(owner, "pl:rv:42:"+pid)
		h.Press(owner, "pl:rvy:42:"+pid)
		h.Press(owner, "pl:gr")
		h.Say(owner, "abc")
		h.Say(owner, "42")
		h.Press(owner, "pl:gp:42:"+pid)
		h.Press(owner, "pl:gy:42:"+pid)
		h.Press(owner, "pl:su:0")
	}})

	RegisterFlow(Flow{Section: secSales, Name: "بازگشت وجه", Opts: nav, Run: func(t *testing.T, h *Harness) {
		h.sales(t, true)
		h.newPlan(t, "ستاره‌ای", 100, pay.XTR, 30)
		pid := firstPlanID(t, h.rig)
		p, err := storetest.CreatePayment(context.Background(), h.st, 42, atoi64t(t, pid), pay.Stars, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := storetest.ConfirmPayment(context.Background(), h.st, p.ID, 0, "charge-1", h.now); err != nil {
			t.Fatal(err)
		}
		id := strconv.FormatInt(p.ID, 10)
		h.Press(owner, "pl:po:"+id+":a")
		h.Press(owner, "pl:rf:"+id)
		h.Press(owner, "pl:rfy:"+id)
	}})

	RegisterFlow(Flow{Section: secSales, Name: "پلنِ یک کد", Run: func(t *testing.T, h *Harness) {
		h.sales(t, true)
		h.newPlan(t, "ماهانه", 50000, pay.IRT, 30)
		h.seedCode(t, "abc", "", nil)
		h.Press(owner, "pl:cd:c_t_abc")
		h.Press(owner, "pl:cs:c_t_abc:any")
		h.Press(owner, "pl:cs:c_t_abc:"+firstPlanID(t, h.rig))
		h.Press(owner, "pl:cs:c_t_abc:off")
		h.Press(owner, "pl:cd:c_t_gone")
	}})

	RegisterFlow(Flow{Section: secSales, Name: "کاربر؛ پلن‌ها و خرید", Opts: nav, Run: func(t *testing.T, h *Harness) {
		h.sales(t, true)
		h.cleanLocks(t)
		h.cardOn(t)
		h.newPlan(t, "ماهانه", 50000, pay.IRT, 30)
		h.seedCode(t, "vip", "", func(c *code.Code) { c.Gates.Entitlement = "any" })
		pid := firstPlanID(t, h.rig)
		h.tg.reset()
		h.Say(user, "/plans")
		h.Say(user, "vip") // S42
		h.Press(user, "pay:p:"+pid)
		h.Press(user, "pay:m:"+pid+":card")
		h.Say(user, "TRACK-123") // text is not a receipt: the bot asks for the photo
		h.rig.sendPhoto(user, "RCPT-1", "uniq-1")
		h.Say(77, "/plans") // nobody else's plans
	}})
}

func atoi64t(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// lastDataIn is the data of the newest button, starting with prefix, in a
// message sent to chat.
func (r *rig) lastDataIn(chat int64, prefix string) string {
	r.tg.mu.Lock()
	defer r.tg.mu.Unlock()
	for i := len(r.tg.out) - 1; i >= 0; i-- {
		if r.tg.out[i].chat == chat {
			if d := button(r.tg.out[i], prefix); d != "" {
				return d
			}
		}
	}
	return ""
}

// ── tests that are not screens ─────────────────────────────────────────────

func TestSalesNeedTheirPermissions(t *testing.T) {
	r := setup(t)
	r.sales(t, true)
	p := r.newPlan(t, "ماهانه", 50000, pay.IRT, 30)
	id := strconv.FormatInt(p.ID, 10)
	r.say(owner, "/admin add 5006 codes")
	r.say(owner, "/admin add 5007 users")
	r.say(owner, "/admin add 5008 settings")
	r.tg.reset()

	// codes only: nothing of sales, except a code's plan
	for _, d := range []string{"pl:h", "pl:ls:0", "pl:o:" + id, "pl:ms", "pl:pm:p:0", "pl:su:0", "pl:t:" + id, "pl:gp:42:" + id, "pl:gy:42:" + id} {
		r.press(5006, d)
	}
	// users only: payments yes, plans and methods no
	for _, d := range []string{"pl:ls:0", "pl:o:" + id, "pl:ms", "pl:t:" + id, "pl:x:" + id, "pl:xy:" + id, "pl:new", "pl:ic"} {
		r.press(5007, d)
	}
	// settings only: plans and methods yes, people no
	for _, d := range []string{"pl:pm:p:0", "pl:su:0", "pl:gy:42:" + id, "pl:rvy:42:" + id, "pl:pc:1", "pl:rfy:1"} {
		r.press(5008, d)
	}
	for _, o := range r.tg.out {
		if o.chat == 5006 || o.chat == 5007 || o.chat == 5008 {
			t.Errorf("a forged button was answered: %+v", o)
		}
	}
	// and the data really did not change
	if got, _ := r.st.Plan(context.Background(), p.ID); !got.Active {
		t.Fatal("a plan was switched off without the permission")
	}
	if subs, _ := r.st.Subscribers(context.Background(), true, r.now, 10); len(subs) != 0 {
		t.Fatalf("a subscription was given without the permission: %+v", subs)
	}

	// each one sees its own part
	r.press(5007, "pl:h")
	if got := r.shown(); !strings.Contains(got, "💰 فروش و پلن‌ها") || !strings.Contains(got, "پرداخت در انتظار") {
		t.Fatalf("users hub = %q", got)
	}
	if hub := r.tg.last(); button(hub, "pl:new") != "" || button(hub, "pl:pm:") == "" {
		t.Fatalf("the users-only hub shows plan buttons: %+v", hub.kb)
	}
	r.press(5008, "pl:h")
	if hub := r.tg.last(); button(hub, "pl:new") == "" || button(hub, "pl:pm:") != "" {
		t.Fatalf("the settings-only hub: %+v", hub.kb)
	}
	r.press(5006, "pl:cd:c_t_zz") // codes may reach a code's plan: a missing code is explained
	if got := r.shown(); !strings.Contains(got, "دیگر وجود ندارد") {
		t.Fatalf("code plan of a missing code = %q", got)
	}
}

func TestThePlanWizardCreatesAPlanAndCancelLeavesNone(t *testing.T) {
	r := setup(t)
	r.sales(t, true)
	ctx := context.Background()
	r.press(owner, "pl:new")
	r.say(owner, "ماهانه")
	r.press(owner, "pl:cu:IRT")
	r.say(owner, "۵۰٬۰۰۰")
	r.press(owner, "pl:dy:30")
	if got := r.shown(); !strings.Contains(got, "ساخت پلن") || !strings.Contains(got, "50,000 تومان") || !strings.Contains(got, "30 روز") {
		t.Fatalf("preview = %q", got)
	}
	if plans, _ := r.st.Plans(ctx, false); len(plans) != 0 {
		t.Fatal("a plan exists before the confirmation")
	}
	r.press(owner, "pl:mk")
	plans, _ := r.st.Plans(ctx, false)
	if len(plans) != 1 || plans[0].PriceMinor != 50000 || plans[0].Currency != pay.IRT || plans[0].DurationDays != 30 || !plans[0].Active {
		t.Fatalf("plans: %+v", plans)
	}

	// a cancel during the typed title drops the wizard
	r.press(owner, "pl:new")
	r.press(owner, "in:c")
	r.tg.reset()
	r.say(owner, "ماهانه")
	if plans, _ := r.st.Plans(ctx, false); len(plans) != 1 {
		t.Fatalf("plans after cancel: %+v", plans)
	}
	// a button of a wizard that is gone says so
	r.press(owner, "pl:mk")
	if got := r.shown(); !strings.Contains(got, "منقضی") {
		t.Fatalf("stale wizard = %q", got)
	}
}

func TestGivingAndTakingASubscriptionNeedsAConfirmation(t *testing.T) {
	r := setup(t)
	r.sales(t, true)
	ctx := context.Background()
	p := r.newPlan(t, "ماهانه", 50000, pay.IRT, 30)
	id := strconv.FormatInt(p.ID, 10)
	r.press(owner, "pl:gr")
	r.say(owner, "42")
	r.press(owner, "pl:gp:42:"+id)
	if subs, _ := r.st.Subscribers(ctx, true, r.now, 10); len(subs) != 0 {
		t.Fatal("given before the confirmation")
	}
	r.press(owner, "pl:gy:42:"+id)
	subs, _ := r.st.Subscribers(ctx, true, r.now, 10)
	if len(subs) != 1 || subs[0].TelegramID != 42 {
		t.Fatalf("subscribers: %+v", subs)
	}
	r.tg.reset()
	r.press(owner, "pl:rv:42:"+id)
	r.press(owner, "pl:rvy:42:"+id)
	if subs, _ := r.st.Subscribers(ctx, true, r.now, 10); len(subs) != 0 {
		t.Fatalf("still subscribed: %+v", subs)
	}
}

func TestTheOldSalesCommandsOpenTheirPagesWithoutArguments(t *testing.T) {
	r := setup(t)
	r.sales(t, true)
	for cmd, want := range map[string]string{
		"/plan": "<b>💰 فروش و پلن‌ها</b>", "/payset": "<b>💳 روش‌های پرداخت</b>", "/payments": "<b>🧾 پرداخت‌های در انتظار</b>",
		"/grant": "<b>👥 اشتراک‌ها</b>", "/revoke": "<b>👥 اشتراک‌ها</b>", "/refund": "<b>🧾 همهٔ پرداخت‌ها</b>", "/paywall": "<b>💰 فروش و پلن‌ها</b>",
	} {
		r.tg.reset()
		r.say(owner, cmd)
		if got := r.shown(); !strings.HasPrefix(got, want) {
			t.Errorf("%s = %q, want %s", cmd, got, want)
		}
	}
	// with arguments they still act, and offer the page
	r.tg.reset()
	r.say(owner, "/plan add 50000 IRT 30 ماهانه")
	last := r.tg.last()
	if !strings.Contains(last.text, "ساخته شد") || button(last, "pl:ls") == "" {
		t.Fatalf("/plan add = %+v", last)
	}
}

func TestAPaymentThatWasAlreadyDecidedIsExplained(t *testing.T) {
	r := setup(t)
	r.sales(t, true)
	r.cleanLocks(t)
	r.cardOn(t)
	r.newPlan(t, "ماهانه", 50000, pay.IRT, 30)
	pid := firstPlanID(t, r)
	r.press(user, "pay:p:"+pid)
	r.press(user, "pay:m:"+pid+":card")
	r.sendPhoto(user, "RCPT-1", "uniq-1")
	payID := idOf(r.lastDataIn(owner, "pa:c:"))

	r.press(owner, "pl:pc:"+payID)
	if got := r.shown(); !strings.Contains(got, "تأیید شد") {
		t.Fatalf("confirmed page = %q", got)
	}
	r.press(owner, "pl:pc:"+payID) // a second press
	if a := r.tg.answers[len(r.tg.answers)-1]; !a.alert || !strings.Contains(a.text, "تعیین تکلیف") {
		t.Fatalf("second confirm answer = %+v", a)
	}
	r.press(owner, "pl:pr:"+payID) // reject after confirm
	if a := r.tg.answers[len(r.tg.answers)-1]; !a.alert {
		t.Fatalf("reject after confirm answer = %+v", a)
	}
	subs, _ := r.st.Subscribers(context.Background(), true, r.now, 10)
	if len(subs) != 1 {
		t.Fatalf("the user should hold the plan once: %+v", subs)
	}
	// the user was told, with the file button when a code was waiting
	var told bool
	for _, o := range r.tg.out {
		if o.chat == user && strings.Contains(o.text, "پرداخت تأیید شد") {
			told = true
		}
	}
	if !told {
		t.Fatal("the buyer was not told")
	}
}
