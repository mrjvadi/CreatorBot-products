package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Sales, the admin side (spec S34 to S36): «💰 فروش و پلن‌ها» with the plans,
// the payment methods, the payments queue, the subscriptions, and the plan of
// one code. Callbacks are pl:<verb>:<args>; every verb checks its permission
// when it arrives (settings for plans and methods, users for payments and
// subscriptions, codes for a code's plan), so a forged button does nothing.
//
// The old commands (/plan, /payset, /payments, /grant, /revoke, /refund,
// /paywall) stay as shortcuts: without arguments they open the page here.

const plPerPage = 5

// plPerm is the permission a verb needs; "" means any of settings and users
// (the hub).
func plPerm(verb string) admin.Permission {
	switch verb {
	case "ls", "o", "t", "i", "x", "xy", "new", "cu", "dy", "dyi", "mk", "wc", "ms", "mt", "ic", "ia", "ir", "iq", "ik", "sb":
		return admin.ManageSettings
	case "pm", "po", "pc", "pr", "rf", "rfy", "su", "sv", "rv", "rvy", "gr", "gu", "gp", "gy":
		return admin.ManageUsers
	case "cd", "cs":
		return admin.ManageCodes
	}
	return ""
}

var (
	// pendingPlanWiz holds the new-plan wizard's answers between its button
	// steps; it never consumes a message.
	pendingPlanWiz = RegisterPending("plan_wiz", func(context.Context, *Bot, *tg.Message, pendingState) bool { return false })

	inPlanTitle = RegisterInput("plan_title", InputSpec{Perm: admin.ManageSettings,
		Prompt: func(map[string]string) ui.Screen {
			return ui.PromptIcon("➕", "پلن جدید", "عنوانِ پلن را بنویسید.", "ماهانه", ui.InputCancel)
		},
		Handle: planTitleInput})
	inPlanPrice = RegisterInput("plan_price", InputSpec{Perm: admin.ManageSettings,
		Prompt: func(d map[string]string) ui.Screen {
			return ui.PromptIcon("➕", "قیمت پلن", "قیمت را با عدد بنویسید.", exampleFor(pay.Currency(d["cur"])), ui.InputCancel)
		},
		Handle: planPriceInput})
	inPlanDays = RegisterInput("plan_days", InputSpec{Perm: admin.ManageSettings,
		Prompt: func(map[string]string) ui.Screen {
			return ui.PromptIcon("➕", "مدت پلن", "مدت را به روز و با عدد بنویسید (1 تا 3,650)؛ برای همیشگی 0 بنویسید.", "45", ui.InputCancel)
		},
		Handle: planDaysInput})
	inPlanEdit = RegisterInput("plan_edit", InputSpec{Perm: admin.ManageSettings,
		Prompt: func(d map[string]string) ui.Screen {
			switch d["f"] {
			case "pr":
				return ui.Prompt("قیمت پلن", "قیمتِ تازه را با عدد بنویسید.", exampleFor(pay.Currency(d["cur"])), ui.InputCancel)
			case "dy":
				return ui.Prompt("مدت پلن", "مدتِ تازه را به روز و با عدد بنویسید؛ برای همیشگی 0.", "30", ui.InputCancel)
			}
			return ui.Prompt("عنوان پلن", "عنوانِ تازهٔ پلن را بنویسید.", "ماهانه", ui.InputCancel)
		},
		Handle: planEditInput})
	inPayCard = RegisterInput("pay_card", InputSpec{Perm: admin.ManageSettings,
		Prompt: func(map[string]string) ui.Screen {
			return ui.Prompt("شمارهٔ کارت", "شمارهٔ کارت را بنویسید؛ اگر خواستید نام صاحب کارت را بعدش بیاورید.", "6037997312345678 علی رضایی", ui.InputCancel)
		},
		Handle: payCardInput})
	inPayAddr = RegisterInput("pay_addr", InputSpec{Perm: admin.ManageSettings,
		Prompt: func(d map[string]string) ui.Screen {
			name := "TON"
			if d["m"] == "tron" {
				name = "ترون"
			}
			return ui.Prompt("آدرس "+name, "آدرسِ کیف پول را بفرستید.", "", ui.InputCancel)
		},
		Handle: payAddrInput})
	inPayQuota = RegisterInput("pay_quota", InputSpec{Perm: admin.ManageSettings,
		Prompt: func(map[string]string) ui.Screen {
			return ui.Prompt("دریافت رایگان", "چند دریافتِ اول برای هر کاربر رایگان باشد؟ برای خاموش‌کردن 0 بنویسید.", "3", ui.InputCancel)
		},
		Handle: payQuotaInput})
	inPayKey = RegisterInput("pay_key2", InputSpec{Perm: admin.ManageSettings,
		Prompt: func(d map[string]string) ui.Screen {
			return ui.PromptIcon("🔑", "کلید "+payMethodFa(d["m"]), "کلید را بفرستید؛ پیامتان بلافاصله پاک می‌شود.", "", ui.InputCancel)
		},
		Handle: payKeyInput})
)

func init() {
	RegisterCallback("pl:", Callback{Run: plCallback})
}

func payMethodFa(m string) string { return faMethod(pay.Method(m)) }

// faMethod is the method's name for people; TRON is written in Persian (no Latin words on a screen).
func faMethod(m pay.Method) string {
	if m == pay.TRONWal {
		return "ترون"
	}
	if name := m.Fa(); name != string(m) {
		return name
	}
	if svc := paySvc(); svc != nil {
		return svc.MethodName(m)
	}
	return string(m)
}

func exampleFor(c pay.Currency) string {
	switch c {
	case pay.TON:
		return "1.5"
	case pay.TRON:
		return "10"
	case pay.XTR:
		return "100"
	}
	return "150000"
}

// enDigits turns Persian and Arabic digits (and the thousands marks) into the
// plain digits the parsers read.
func enDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '۰' && r <= '۹':
			b.WriteRune('0' + (r - '۰'))
		case r >= '٠' && r <= '٩':
			b.WriteRune('0' + (r - '٠'))
		case r == '٬' || r == '،' || r == ',':
		case r == '٫':
			b.WriteRune('.')
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

// faDays is a plan's length; a lifetime plan (0 days) reads «نامحدود / همیشگی».
func faDays(n int) string { return payment.Duration(n) }

// faUntil is when a subscription ends: a date, or «نامحدود / همیشگی».
func faUntil(t time.Time) string {
	if pay.IsForever(t) {
		return payment.LifetimeText
	}
	return ui.Jalali(t)
}

// faUntilPhrase is «تا <date>» for a dated subscription, «نامحدود / همیشگی» for a lifetime one.
func faUntilPhrase(t time.Time) string {
	if pay.IsForever(t) {
		return payment.LifetimeText
	}
	return "تا " + ui.Jalali(t)
}

// parseDays reads a plan length an admin typed: 1..3650 days, or 0 / «همیشگی» /
// «نامحدود» for a plan that never ends.
func parseDays(s string) (int, bool) {
	s = strings.TrimSpace(s)
	switch s {
	case "همیشگی", "نامحدود", "لایف‌تایم", "lifetime":
		return pay.LifetimeDays, true
	}
	n, err := strconv.Atoi(enDigits(s))
	if err != nil || n < 0 || n > 3650 {
		return 0, false
	}
	return n, true
}

func stateWord(on bool) string {
	if on {
		return ui.Status(ui.DotActive, "فعال")
	}
	return ui.Status(ui.DotStopped, "خاموش")
}

// ── the router ─────────────────────────────────────────────────────────────

func plCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	p, ok := ui.Parse("pl:" + c.Arg)
	if !ok || !c.IsAdmin {
		return CallbackAnswer{}
	}
	need := plPerm(p.Verb)
	if need == "" && p.Verb != "h" {
		return CallbackAnswer{}
	}
	if need != "" && !c.Admin.Can(need) {
		return CallbackAnswer{}
	}
	if p.Verb == "h" && !c.Admin.Can(admin.ManageSettings) && !c.Admin.Can(admin.ManageUsers) {
		return CallbackAnswer{}
	}
	svc := paySvc()
	ps, havePS := b.pays()
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	if svc == nil || !havePS {
		show(plUnavailable())
		return CallbackAnswer{}
	}
	switch p.Verb {
	case "h":
		b.clearWizard(ctx, c.User)
		show(b.plHub(ctx, c.Admin))
	case "ls":
		show(b.plPlans(ctx, atoi(p.Arg(0))))
	case "o":
		show(b.plPlanPage(ctx, atoi64(p.Arg(0))))
	case "t":
		return b.plToggle(ctx, c, atoi64(p.Arg(0)))
	case "i":
		return b.plEditAsk(ctx, c, atoi64(p.Arg(0)), p.Arg(1))
	case "x":
		return b.plDeleteAsk(ctx, c, atoi64(p.Arg(0)))
	case "xy":
		return b.plDelete(ctx, c, atoi64(p.Arg(0)))
	case "new":
		b.AskInput(ctx, inPlanTitle, c.Chat, c.User, c.MessageID, "pl:wc", nil)
	case "wc":
		b.clearWizard(ctx, c.User)
		show(b.plHub(ctx, c.Admin))
		return CallbackAnswer{Text: ui.CancelledText}
	case "cu":
		return b.plPickCurrency(ctx, c, p.Arg(0))
	case "dy":
		return b.plPickDays(ctx, c, atoi(p.Arg(0)))
	case "dyi":
		return b.plDaysCustom(ctx, c)
	case "mk":
		return b.plCreate(ctx, c)
	case "ms":
		show(b.plMethods(ctx, svc))
	case "mt":
		return b.plToggleMethod(ctx, c, svc, pay.Method(p.Arg(0)))
	case "sb":
		return b.plSandbox(ctx, c, svc)
	case "ic":
		b.AskInput(ctx, inPayCard, c.Chat, c.User, c.MessageID, "pl:ms", nil)
	case "ia":
		b.AskInput(ctx, inPayAddr, c.Chat, c.User, c.MessageID, "pl:ms", map[string]string{"m": "ton"})
	case "ir":
		b.AskInput(ctx, inPayAddr, c.Chat, c.User, c.MessageID, "pl:ms", map[string]string{"m": "tron"})
	case "iq":
		b.AskInput(ctx, inPayQuota, c.Chat, c.User, c.MessageID, "pl:ms", nil)
	case "ik":
		m := pay.Method(p.Arg(0))
		if !m.Gateway() {
			return CallbackAnswer{}
		}
		if !svc.KeyAvailable() {
			s := ui.NewPage("🔑", "کلید درگاه").Blank().Line(ui.Warn("ذخیرهٔ کلید روی این سرور فعال نیست. با پشتیبانیِ پلتفرم تماس بگیرید.")).Screen(ui.Nav("pl:ms"))
			show(s)
			return CallbackAnswer{}
		}
		b.AskInput(ctx, inPayKey, c.Chat, c.User, c.MessageID, "pl:ms", map[string]string{"m": string(m)})
	default:
		return b.plPayments(ctx, c, svc, ps, p)
	}
	return CallbackAnswer{}
}

func atoi(s string) int { n, _ := strconv.Atoi(s); return n }

func atoi64(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }

func (b *Bot) clearWizard(ctx context.Context, user int64) {
	if st, ok := b.pendingFor(ctx, user); ok && st.kind == pendingPlanWiz {
		b.clearPending(ctx, user)
	}
}

func plUnavailable() ui.Screen {
	return ui.NewPage("💰", "فروش و پلن‌ها").Blank().Text("فروش اشتراک فعال نیست.").Screen(ui.Nav(""))
}

// ── S34: the hub ───────────────────────────────────────────────────────────

func (b *Bot) plHub(ctx context.Context, a admin.Admin) ui.Screen {
	svc, ps := paySvc(), payStore(nil)
	if p, ok := b.pays(); ok {
		ps = p
	}
	if svc == nil || ps == nil {
		return plUnavailable()
	}
	canSet, canUsers := a.Can(admin.ManageSettings), a.Can(admin.ManageUsers)
	page := ui.NewPage("💰", "فروش و پلن‌ها").Blank().
		Text("فروش دسترسی به کدها؛ کاربر از ربات پلن می‌خرد.")
	pending := 0
	if pc, ok := storeAs[interface {
		PendingCount(context.Context) (int, error)
	}](b); ok {
		pending, _ = pc.PendingCount(ctx)
	}
	activePlans := 0
	if plans, err := ps.Plans(ctx, false); err == nil {
		for _, p := range plans {
			if p.Active {
				activePlans++
			}
		}
	}
	line := "پلن‌های فعال: " + ui.Int(int64(activePlans))
	if canUsers {
		line += " · پرداخت در انتظار: " + ui.Int(int64(pending))
	}
	page.Text(line)
	anyMethod := false
	if on, ready, err := svc.Ready(ctx); err == nil {
		var parts []string
		for _, m := range pay.Offered {
			live := on[m] && ready[m]
			anyMethod = anyMethod || live
			mark := "❌"
			if live {
				mark = "✅"
			}
			parts = append(parts, faMethod(m)+" "+mark)
		}
		page.Text("روش‌ها: " + strings.Join(parts, " · "))
	}
	if !anyMethod {
		page.Blank().Line(ui.Warn("هنوز روشِ پرداختی روشن نیست؛ بدونِ آن کاربر نمی‌تواند بخرد."))
	}
	newBtn, payBtn := ui.Cb("➕ پلن جدید", "pl:new"), ui.Cb("🧾 پرداخت‌ها ("+ui.Int(int64(pending))+")", "pl:pm:p:0")
	methodsBtn, plansBtn := ui.Cb("💳 روش‌های پرداخت", "pl:ms"), ui.Cb("📋 پلن‌ها", "pl:ls:0")
	if anyMethod {
		newBtn = newBtn.Styled(ui.StylePrimary)
	} else {
		methodsBtn = methodsBtn.Styled(ui.StylePrimary)
	}
	s := ui.Screen{Text: page.String()}
	if canSet {
		if canUsers {
			s.Add(newBtn, payBtn)
		} else {
			s.Add(newBtn)
		}
		s.Add(methodsBtn, plansBtn)
	} else if canUsers {
		s.Add(payBtn.Styled(ui.StylePrimary))
	}
	if canUsers {
		s.Add(ui.Cb("👥 اشتراک‌ها", "pl:su:0"))
	}
	s.Add(ui.Nav("")...)
	return s
}

// ── plans ──────────────────────────────────────────────────────────────────

func (b *Bot) plPlans(ctx context.Context, page int) ui.Screen {
	ps, _ := b.pays()
	plans, err := ps.Plans(ctx, false)
	if err != nil {
		return plError()
	}
	if len(plans) == 0 {
		return ui.NewPage("📋", "پلن‌ها").Blank().Text("هنوز پلنی نساخته‌اید. با پلن، کاربر می‌تواند دسترسی بخرد.").
			Screen([]ui.Btn{ui.Cb("➕ پلن جدید", "pl:new").Styled(ui.StylePrimary)}, ui.Nav("pl:h"))
	}
	total := ui.Pages(len(plans), plPerPage)
	page = ui.Clamp(page, total)
	from := page * plPerPage
	chunk := plans[from:min(from+plPerPage, len(plans))]
	p := ui.NewPage("📋", "پلن‌ها").Text(ui.PageOf(page, total) + " · " + ui.Int(int64(len(plans))) + " پلن").Blank()
	for i, pl := range chunk {
		dot := ui.DotActive
		if !pl.Active {
			dot = ui.DotStopped
		}
		p.Line(strconv.Itoa(i+1) + ". " + ui.Esc(pl.Title) + " · " + ui.Esc(payment.Money(pl.PriceMinor, pl.Currency)) + " · " + faDays(pl.DurationDays) + " " + dot)
	}
	var s ui.Screen
	s.Text = p.String()
	s.AddRows(ui.NumberChips(len(chunk), func(i int) string { return ui.D("pl", "o", strconv.FormatInt(chunk[i].ID, 10)) })...)
	s.Add(ui.Pager(page, total, "pl:ls:")...)
	s.Add(ui.Nav("pl:h")...)
	return s
}

func plError() ui.Screen {
	return ui.Screen{Text: ui.Warn("الان نتوانستم بخوانم. چند لحظه بعد دوباره امتحان کنید.")}
}

func (b *Bot) plPlanPage(ctx context.Context, id int64) ui.Screen {
	ps, _ := b.pays()
	pl, err := ps.Plan(ctx, id)
	if err != nil {
		return ui.NewPage("📋", "پلن").Blank().Line(ui.Warn("این پلن دیگر وجود ندارد.")).Screen([]ui.Btn{ui.Cb("📋 پلن‌ها", "pl:ls:0")}, ui.Nav("pl:h"))
	}
	ids := strconv.FormatInt(pl.ID, 10)
	p := ui.NewPage("📋", pl.Title).Text(stateWord(pl.Active)).
		Field("قیمت", ui.Esc(payment.Money(pl.PriceMinor, pl.Currency))).Field("مدت", faDays(pl.DurationDays))
	toggle := ui.Cb("⏸ خاموش‌کردن", ui.D("pl", "t", ids))
	if !pl.Active {
		toggle = ui.Cb("▶️ روشن‌کردن", ui.D("pl", "t", ids))
	}
	var s ui.Screen
	s.Text = p.String()
	s.Add(toggle, ui.Cb("✏️ عنوان", ui.D("pl", "i", ids, "ti")))
	s.Add(ui.Cb("✏️ قیمت", ui.D("pl", "i", ids, "pr")), ui.Cb("✏️ مدت", ui.D("pl", "i", ids, "dy")))
	s.Add(ui.Cb("🗑 حذف پلن", ui.D("pl", "x", ids)))
	s.Add(ui.Nav("pl:ls:0")...)
	return s
}

func (b *Bot) plToggle(ctx context.Context, c CallbackCtx, id int64) CallbackAnswer {
	ps, _ := b.pays()
	pl, err := ps.Plan(ctx, id)
	if err != nil {
		return CallbackAnswer{Text: "این پلن دیگر وجود ندارد.", Alert: true}
	}
	pl.Active = !pl.Active
	if _, err := ps.UpdatePlan(ctx, pl); err != nil {
		return CallbackAnswer{Text: planErr(err), Alert: true}
	}
	b.Render(ctx, c.Chat, c.MessageID, b.plPlanPage(ctx, id))
	if pl.Active {
		return CallbackAnswer{Text: "پلن روشن شد."}
	}
	return CallbackAnswer{Text: "پلن خاموش شد."}
}

func (b *Bot) plEditAsk(ctx context.Context, c CallbackCtx, id int64, field string) CallbackAnswer {
	ps, _ := b.pays()
	pl, err := ps.Plan(ctx, id)
	if err != nil {
		return CallbackAnswer{Text: "این پلن دیگر وجود ندارد.", Alert: true}
	}
	if field != "ti" && field != "pr" && field != "dy" {
		return CallbackAnswer{}
	}
	b.AskInput(ctx, inPlanEdit, c.Chat, c.User, c.MessageID, ui.D("pl", "o", strconv.FormatInt(id, 10)),
		map[string]string{"id": strconv.FormatInt(id, 10), "f": field, "cur": string(pl.Currency)})
	return CallbackAnswer{}
}

func planEditInput(ctx context.Context, b *Bot, in InputCtx) InputResult {
	ps, ok := b.pays()
	id := atoi64(in.Data["id"])
	if !ok || in.Text == "" {
		return InputResult{Err: "یک مقدار بنویسید."}
	}
	pl, err := ps.Plan(ctx, id)
	if err != nil {
		s := plMissing()
		return InputResult{Done: &s}
	}
	switch in.Data["f"] {
	case "pr":
		v, err := pay.ParsePrice(enDigits(in.Text), pl.Currency)
		if err != nil || v <= 0 {
			return InputResult{Err: "قیمت را با عدد بنویسید؛ مثلاً " + exampleFor(pl.Currency) + "."}
		}
		pl.PriceMinor = v
	case "dy":
		n, ok := parseDays(in.Text)
		if !ok {
			return InputResult{Err: "مدت را با عدد و بین 1 تا 3,650 روز بنویسید؛ یا 0 برای همیشگی."}
		}
		pl.DurationDays = n
	default:
		pl.Title = in.Text
	}
	ctx = store.WithActor(ctx, in.User, "input plan_edit")
	if _, err := ps.UpdatePlan(ctx, pl); err != nil {
		return InputResult{Err: ui.Esc(planErr(err))}
	}
	s := b.plPlanPage(ctx, id)
	return InputResult{Done: &s}
}

func plMissing() ui.Screen {
	return ui.NewPage("📋", "پلن").Blank().Line(ui.Warn("این پلن دیگر وجود ندارد.")).Screen([]ui.Btn{ui.Cb("📋 پلن‌ها", "pl:ls:0")}, ui.Nav("pl:h"))
}

func (b *Bot) plDeleteAsk(ctx context.Context, c CallbackCtx, id int64) CallbackAnswer {
	ps, _ := b.pays()
	pl, err := ps.Plan(ctx, id)
	if err != nil {
		b.Render(ctx, c.Chat, c.MessageID, plMissing())
		return CallbackAnswer{}
	}
	ids := strconv.FormatInt(id, 10)
	b.Render(ctx, c.Chat, c.MessageID, ui.ConfirmDanger("🗑", "حذف پلن",
		"پلنِ «"+ui.Esc(pl.Title)+"» پاک می‌شود. پلنی که قبلاً فروخته شده حذف نمی‌شود؛ آن را خاموش کنید.",
		"این کار برگشت‌پذیر نیست.", "🗑 بله، حذف شود", ui.D("pl", "xy", ids), ui.D("pl", "o", ids)))
	return CallbackAnswer{}
}

func (b *Bot) plDelete(ctx context.Context, c CallbackCtx, id int64) CallbackAnswer {
	ps, _ := b.pays()
	switch err := ps.DeletePlan(ctx, id); {
	case err == nil:
		s := ui.NewPage("✅", "پلن حذف شد").Screen([]ui.Btn{ui.Cb("📋 پلن‌ها", "pl:ls:0")}, ui.Nav("pl:h"))
		b.Render(ctx, c.Chat, c.MessageID, s)
		return CallbackAnswer{Text: "حذف شد."}
	case errors.Is(err, store.ErrNotFound):
		b.Render(ctx, c.Chat, c.MessageID, plMissing())
	case errors.Is(err, store.ErrPlanInUse):
		b.Render(ctx, c.Chat, c.MessageID, b.plPlanPage(ctx, id))
		return CallbackAnswer{Text: "این پلن فروخته شده؛ به‌جای حذف خاموشش کنید.", Alert: true}
	default:
		return CallbackAnswer{Text: "الان نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
	}
	return CallbackAnswer{}
}

// ── the new-plan wizard (T11) ──────────────────────────────────────────────

func planTitleInput(ctx context.Context, b *Bot, in InputCtx) InputResult {
	t := in.Text
	if t == "" || len([]rune(t)) > 60 || strings.ContainsAny(t, "<>\n\r") {
		return InputResult{Err: "عنوان 1 تا 60 حرف است."}
	}
	_ = b.tg.DeleteMessage(ctx, in.Chat, in.Msg.MessageID)
	b.setPending(ctx, in.User, pendingState{kind: pendingPlanWiz}.With("title", t))
	b.Render(ctx, in.Chat, in.MenuMsg, planCurrencyScreen())
	return InputResult{Handled: true}
}

func planCurrencyScreen() ui.Screen {
	s := ui.NewPage("➕", "پلن جدید").Blank().Text("واحد قیمت را انتخاب کنید.").Screen()
	s.AddRows(ui.ChipRows(3,
		ui.Cb("تومان", "pl:cu:IRT"), ui.Cb("TON", "pl:cu:TON"), ui.Cb("ستاره", "pl:cu:XTR"), ui.Cb("ترون", "pl:cu:TRON"))...)
	s.Add(ui.Cb(ui.TextCancel, "pl:wc"))
	return s
}

func (b *Bot) wizard(ctx context.Context, user int64) (pendingState, bool) {
	st, ok := b.pendingFor(ctx, user)
	if !ok || st.kind != pendingPlanWiz {
		return pendingState{}, false
	}
	return st, true
}

func (b *Bot) wizardGone(ctx context.Context, c CallbackCtx) CallbackAnswer {
	s := ui.Screen{Text: ui.ExpiredText}
	s.Add(ui.Nav("pl:h")...)
	b.Render(ctx, c.Chat, c.MessageID, s)
	return CallbackAnswer{}
}

func (b *Bot) plPickCurrency(ctx context.Context, c CallbackCtx, cur string) CallbackAnswer {
	st, ok := b.wizard(ctx, c.User)
	if !ok {
		return b.wizardGone(ctx, c)
	}
	if !pay.Currency(cur).Valid() {
		return CallbackAnswer{}
	}
	title, _ := st.Get("title")
	b.AskInput(ctx, inPlanPrice, c.Chat, c.User, c.MessageID, "pl:wc", map[string]string{"title": title, "cur": cur})
	return CallbackAnswer{}
}

func planPriceInput(ctx context.Context, b *Bot, in InputCtx) InputResult {
	cur := pay.Currency(in.Data["cur"])
	v, err := pay.ParsePrice(enDigits(in.Text), cur)
	if err != nil || v <= 0 {
		return InputResult{Err: "قیمت را با عدد بنویسید؛ مثلاً " + exampleFor(cur) + "."}
	}
	_ = b.tg.DeleteMessage(ctx, in.Chat, in.Msg.MessageID)
	b.setPending(ctx, in.User, pendingState{kind: pendingPlanWiz}.With("title", in.Data["title"]).With("cur", in.Data["cur"]).With("price", strconv.FormatInt(v, 10)))
	b.Render(ctx, in.Chat, in.MenuMsg, planDaysScreen())
	return InputResult{Handled: true}
}

func planDaysScreen() ui.Screen {
	s := ui.NewPage("➕", "مدت پلن").Blank().Text("پلن چند روز اعتبار داشته باشد؟").Screen()
	s.AddRows(ui.ChipRows(2, ui.Cb("7 روز", "pl:dy:7"), ui.Cb("30 روز", "pl:dy:30"), ui.Cb("90 روز", "pl:dy:90"), ui.Cb("همیشگی", "pl:dy:0"))...)
	s.Add(ui.Cb("✏️ مدت دلخواه", "pl:dyi"))
	s.Add(ui.Cb(ui.TextCancel, "pl:wc"))
	return s
}

func (b *Bot) plPickDays(ctx context.Context, c CallbackCtx, days int) CallbackAnswer {
	st, ok := b.wizard(ctx, c.User)
	if !ok || days < 0 || days > 3650 {
		return b.wizardGone(ctx, c)
	}
	st = st.With("days", strconv.Itoa(days))
	b.setPending(ctx, c.User, st)
	b.Render(ctx, c.Chat, c.MessageID, planPreview(st))
	return CallbackAnswer{}
}

func (b *Bot) plDaysCustom(ctx context.Context, c CallbackCtx) CallbackAnswer {
	st, ok := b.wizard(ctx, c.User)
	if !ok {
		return b.wizardGone(ctx, c)
	}
	d := st.Map()
	b.AskInput(ctx, inPlanDays, c.Chat, c.User, c.MessageID, "pl:wc", map[string]string{"title": d["title"], "cur": d["cur"], "price": d["price"]})
	return CallbackAnswer{}
}

func planDaysInput(ctx context.Context, b *Bot, in InputCtx) InputResult {
	n, ok := parseDays(in.Text)
	if !ok {
		return InputResult{Err: "مدت را با عدد و بین 1 تا 3,650 روز بنویسید؛ یا 0 برای همیشگی."}
	}
	_ = b.tg.DeleteMessage(ctx, in.Chat, in.Msg.MessageID)
	st := pendingState{kind: pendingPlanWiz}.With("title", in.Data["title"]).With("cur", in.Data["cur"]).With("price", in.Data["price"]).With("days", strconv.Itoa(n))
	b.setPending(ctx, in.User, st)
	b.Render(ctx, in.Chat, in.MenuMsg, planPreview(st))
	return InputResult{Handled: true}
}

func planPreview(st pendingState) ui.Screen {
	d := st.Map()
	price, _ := strconv.ParseInt(d["price"], 10, 64)
	body := ui.Esc("عنوان: "+d["title"]) + "\n" + ui.Esc("قیمت: "+payment.Money(price, pay.Currency(d["cur"]))) + "\n" + ui.Esc("مدت: "+faDays(atoi(d["days"])))
	return ui.ConfirmSuccess("➕", "ساخت پلن", body, "", "✅ ساخت پلن", "pl:mk", "pl:wc")
}

func (b *Bot) plCreate(ctx context.Context, c CallbackCtx) CallbackAnswer {
	st, ok := b.wizard(ctx, c.User)
	d := st.Map()
	if !ok || d["days"] == "" {
		return b.wizardGone(ctx, c)
	}
	ps, _ := b.pays()
	price, _ := strconv.ParseInt(d["price"], 10, 64)
	pl, err := ps.CreatePlan(ctx, pay.Plan{Title: d["title"], PriceMinor: price, Currency: pay.Currency(d["cur"]), DurationDays: atoi(d["days"]), Active: true})
	if err != nil {
		return CallbackAnswer{Text: planErr(err), Alert: true}
	}
	b.clearPending(ctx, c.User)
	s := ui.NewPage("✅", "پلن ساخته شد").Blank().Text(pl.Title).Screen(
		[]ui.Btn{ui.Cb("📋 باز کردن پلن", ui.D("pl", "o", strconv.FormatInt(pl.ID, 10))), ui.Cb("➕ پلن دیگر", "pl:new")}, ui.Nav("pl:h"))
	b.Render(ctx, c.Chat, 0, s) // a result is a new message (guide section 2)
	return CallbackAnswer{Text: "پلن ساخته شد."}
}

// ── S35: payment methods ───────────────────────────────────────────────────

func (b *Bot) plMethods(ctx context.Context, svc *payment.Service) ui.Screen {
	on, ready, err := svc.Ready(ctx)
	if err != nil {
		return plError()
	}
	st, _ := svc.Settings(ctx)
	p := ui.NewPage("💳", "روش‌های پرداخت").Blank()
	for _, m := range pay.Offered {
		word := "خاموش"
		switch {
		case on[m] && ready[m]:
			word = "فعال"
		case on[m]:
			word = "روشن ولی ناقص"
		case ready[m]:
			word = "آماده، خاموش"
		}
		p.Text(faMethod(m) + ": " + word)
	}
	if !svc.KeyAvailable() {
		p.Blank().Line(ui.Warn("ذخیرهٔ کلید روی این سرور فعال نیست."))
	}
	var s ui.Screen
	s.Text = p.String()
	var toggles []ui.Btn
	for _, m := range pay.Offered {
		toggles = append(toggles, ui.Toggle("💳", faMethod(m), on[m], ui.D("pl", "mt", string(m))))
	}
	s.AddRows(ui.ChipRows(2, toggles...)...)
	s.Add(ui.Cb("✏️ شمارهٔ کارت", "pl:ic"), ui.Cb("✏️ آدرس TON", "pl:ia"))
	s.Add(ui.Cb("✏️ آدرس ترون", "pl:ir"), ui.Cb("🔑 کلید زرین‌پال", "pl:ik:zarinpal"))
	s.Add(ui.Cb("🔑 کلید زیبال", "pl:ik:zibal"), ui.Value("🔢", "رایگان", ui.Int(int64(st.FreeQuota)), "pl:iq"))
	s.Add(ui.Toggle("⚙️", "حالت آزمایشی زرین‌پال", st.ZarinpalSandbox, "pl:sb"))
	s.Add(ui.Nav("pl:h")...)
	return s
}

func (b *Bot) plToggleMethod(ctx context.Context, c CallbackCtx, svc *payment.Service, m pay.Method) CallbackAnswer {
	if !m.Valid() {
		return CallbackAnswer{}
	}
	st, err := svc.Settings(ctx)
	if err != nil {
		return CallbackAnswer{Text: "الان نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
	}
	now := !st.On[m]
	if err := svc.SaveSettings(ctx, payment.SettingsPatch{On: map[pay.Method]bool{m: now}}); err != nil {
		return CallbackAnswer{Text: "الان نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
	}
	b.Render(ctx, c.Chat, c.MessageID, b.plMethods(ctx, svc))
	if now {
		return CallbackAnswer{Text: faMethod(m) + " روشن شد."}
	}
	return CallbackAnswer{Text: faMethod(m) + " خاموش شد."}
}

func (b *Bot) plSandbox(ctx context.Context, c CallbackCtx, svc *payment.Service) CallbackAnswer {
	st, err := svc.Settings(ctx)
	if err != nil {
		return CallbackAnswer{Text: "الان نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
	}
	v := !st.ZarinpalSandbox
	if err := svc.SaveSettings(ctx, payment.SettingsPatch{ZarinpalSandbox: &v}); err != nil {
		return CallbackAnswer{Text: "الان نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
	}
	b.Render(ctx, c.Chat, c.MessageID, b.plMethods(ctx, svc))
	return CallbackAnswer{}
}

func payCardInput(ctx context.Context, b *Bot, in InputCtx) InputResult {
	svc := paySvc()
	if svc == nil || in.Text == "" {
		return InputResult{Err: "شمارهٔ کارت را بنویسید."}
	}
	words := strings.Fields(enDigitsKeepSpace(in.Text))
	i := 0
	for i < len(words) && strings.Trim(words[i], "0123456789-") == "" {
		i++
	}
	num, holder := strings.Join(words[:i], " "), strings.Join(strings.Fields(in.Text)[i:], " ")
	ctx = store.WithActor(ctx, in.User, "input pay_card")
	if err := svc.SaveSettings(ctx, payment.SettingsPatch{CardNumber: &num, CardHolder: &holder}); err != nil {
		return InputResult{Err: "شمارهٔ کارت درست نیست؛ فقط رقم بنویسید (12 تا 30 رقم)."}
	}
	s := b.plMethods(ctx, svc)
	return InputResult{Done: &s}
}

// enDigitsKeepSpace is enDigits that keeps the spaces between words.
func enDigitsKeepSpace(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '۰' && r <= '۹':
			b.WriteRune('0' + (r - '۰'))
		case r >= '٠' && r <= '٩':
			b.WriteRune('0' + (r - '٠'))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func payAddrInput(ctx context.Context, b *Bot, in InputCtx) InputResult {
	svc := paySvc()
	if svc == nil || in.Text == "" || strings.ContainsAny(in.Text, " \n") {
		return InputResult{Err: "آدرس را بدون فاصله بفرستید."}
	}
	addr := in.Text
	var patch payment.SettingsPatch
	if in.Data["m"] == "tron" {
		patch.TRONAddress = &addr
	} else {
		patch.TONAddress = &addr
	}
	ctx = store.WithActor(ctx, in.User, "input pay_addr")
	if err := svc.SaveSettings(ctx, patch); err != nil {
		return InputResult{Err: "آدرس درست نیست؛ 20 تا 100 نویسهٔ انگلیسی و عدد."}
	}
	s := b.plMethods(ctx, svc)
	return InputResult{Done: &s}
}

func payQuotaInput(ctx context.Context, b *Bot, in InputCtx) InputResult {
	svc := paySvc()
	n, err := strconv.Atoi(enDigits(in.Text))
	if svc == nil || err != nil || n < 0 {
		return InputResult{Err: "مقدار را با عدد بنویسید؛ مثلاً 3."}
	}
	ctx = store.WithActor(ctx, in.User, "input pay_quota")
	if err := svc.SaveSettings(ctx, payment.SettingsPatch{FreeQuota: &n}); err != nil {
		return InputResult{Err: "این عدد پذیرفته نمی‌شود."}
	}
	s := b.plMethods(ctx, svc)
	return InputResult{Done: &s}
}

// payKeyInput takes the merchant key (T12). The message is deleted whatever
// the outcome, the key is never echoed and never logged.
func payKeyInput(ctx context.Context, b *Bot, in InputCtx) InputResult {
	if in.Msg != nil {
		_ = b.tg.DeleteMessage(ctx, in.Chat, in.Msg.MessageID)
	}
	svc := paySvc()
	if svc == nil || in.Text == "" {
		return InputResult{Err: "کلید را بفرستید.", KeepReply: true}
	}
	m := pay.Method(in.Data["m"])
	ctx = store.WithActor(ctx, in.User, "input pay_key")
	switch err := svc.SetSecret(ctx, m, in.Text); {
	case err == nil:
		s := b.plMethods(ctx, svc)
		return InputResult{Done: &s, KeepReply: true}
	case errors.Is(err, secretbox.ErrNoKey):
		return InputResult{Err: "ذخیرهٔ کلید روی این سرور فعال نیست. با پشتیبانیِ پلتفرم تماس بگیرید.", KeepReply: true}
	case errors.Is(err, pay.ErrInvalid), errors.Is(err, store.ErrInvalid):
		return InputResult{Err: "کلید درست نیست؛ بدون فاصله و نقل‌قول، تا 200 نویسه.", KeepReply: true}
	}
	b.log.Warn("store gateway key", "method", m) // never the value, never the error text
	return InputResult{Err: "الان نشد. کمی بعد دوباره امتحان کنید.", KeepReply: true}
}

// ── shortcuts ──────────────────────────────────────────────────────────────

// salesOpenBtn makes a command answer its result with one button that opens
// the matching page (spec section 5).
func salesOpenBtn(run func(context.Context, *Bot, CmdContext) string, label, data string) func(context.Context, *Bot, CmdContext) string {
	return func(ctx context.Context, b *Bot, c CmdContext) string {
		out := run(ctx, b, c)
		if out == "" {
			return ""
		}
		b.reply(ctx, c.Chat, 0, out, rowsKB([]ui.Btn{ui.Cb(label, data)}))
		return ""
	}
}

// openSales renders a sales page for a command without arguments.
func (b *Bot) openSales(ctx context.Context, chat int64, data string) {
	b.routeShortcut(ctx, chat, data)
}

// routeShortcut presses a callback as if the admin had: the command's page is
// the callback's page, built by one piece of code.
func (b *Bot) routeShortcut(ctx context.Context, chat int64, data string) {
	i := strings.IndexByte(data, ':')
	cb, ok := callbackRoutes[data[:i+1]]
	if !ok {
		return
	}
	cc := CallbackCtx{Chat: chat, User: chat, Arg: data[i+1:]} // a private chat has the person's id
	if a, err := b.store.Admin(ctx, chat); err == nil {
		cc.Admin, cc.IsAdmin = a, true
		ctx = store.WithActor(ctx, chat, "shortcut "+data[:i+1])
	}
	if cb.Perm != "" && (!cc.IsAdmin || !cc.Admin.Can(cb.Perm)) {
		return // the same refusal a button press gets
	}
	cb.Run(ctx, b, cc)
}
