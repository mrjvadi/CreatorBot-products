package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Sales, the people side: the payments queue, the subscriptions, giving and
// taking a subscription, refunds, and the plan of one code (spec S36).

var inGrantUser = RegisterInput("grant_user", InputSpec{Perm: admin.ManageUsers,
	Prompt: func(map[string]string) ui.Screen {
		return ui.PromptIcon("👤", "دادن اشتراک", "شناسهٔ عددیِ کاربر را بفرستید.", "123456789", ui.InputCancel)
	},
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		id, err := strconv.ParseInt(enDigits(in.Text), 10, 64)
		if err != nil || id <= 0 {
			return InputResult{Err: "شناسه را با عدد بنویسید؛ مثلاً 123456789."}
		}
		s := b.plGrantPlans(ctx, id)
		return InputResult{Done: &s}
	}})

// statusLine is a payment status in the glossary's words, with its dot.
func statusLine(s pay.Status) string {
	switch s {
	case pay.Confirmed:
		return ui.Status(ui.DotActive, "تأیید شد")
	case pay.Rejected:
		return ui.Status(ui.DotStopped, "رد شد")
	case pay.Failed:
		return ui.Status(ui.DotStopped, "ناموفق")
	case pay.Refunded:
		return ui.Status(ui.DotCancelled, "بازگردانده شد")
	}
	return ui.Status(ui.DotPending, "در انتظار")
}

func (b *Bot) plPayments(ctx context.Context, c CallbackCtx, svc *payment.Service, ps payStore, p ui.Parsed) CallbackAnswer {
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	switch p.Verb {
	case "pm":
		show(b.plPaymentList(ctx, ps, p.Arg(0), atoi(p.Arg(1))))
	case "po":
		show(b.plPaymentPage(ctx, ps, atoi64(p.Arg(0)), p.Arg(1)))
	case "pc", "pr":
		return b.plDecide(ctx, c, svc, ps, atoi64(p.Arg(0)), p.Verb == "pc")
	case "rf":
		return b.plRefundAsk(ctx, c, ps, atoi64(p.Arg(0)))
	case "rfy":
		return b.plRefund(ctx, c, svc, ps, atoi64(p.Arg(0)))
	case "su":
		show(b.plSubscribers(ctx, ps, atoi(p.Arg(0))))
	case "sv":
		show(b.plSubscriberPage(ctx, ps, atoi64(p.Arg(0)), atoi64(p.Arg(1))))
	case "rv":
		return b.plRevokeAsk(ctx, c, atoi64(p.Arg(0)), atoi64(p.Arg(1)))
	case "rvy":
		return b.plRevoke(ctx, c, ps, atoi64(p.Arg(0)), atoi64(p.Arg(1)))
	case "gr":
		b.AskInput(ctx, inGrantUser, c.Chat, c.User, c.MessageID, "pl:su:0", nil)
	case "gu":
		show(b.plGrantPlans(ctx, atoi64(p.Arg(0))))
	case "gp":
		return b.plGrantAsk(ctx, c, ps, atoi64(p.Arg(0)), atoi64(p.Arg(1)))
	case "gy":
		return b.plGrant(ctx, c, svc, atoi64(p.Arg(0)), atoi64(p.Arg(1)))
	case "cd":
		show(b.plCodePlan(ctx, ps, p.Arg(0)))
	case "cs":
		return b.plCodePlanSet(ctx, c, ps, p.Arg(0), p.Arg(1))
	}
	return CallbackAnswer{}
}

// ── payments ───────────────────────────────────────────────────────────────

func (b *Bot) plPaymentList(ctx context.Context, ps payStore, which string, page int) ui.Screen {
	f := store.PaymentFilter{Limit: 100}
	title, other := "پرداخت‌های در انتظار", ui.Cb("🧾 همهٔ پرداخت‌ها", "pl:pm:a:0")
	if which == "a" {
		title, other = "همهٔ پرداخت‌ها", ui.Cb("🧾 فقط در انتظار", "pl:pm:p:0")
	} else {
		which = "p"
		f.Status = pay.Pending
	}
	list, err := ps.Payments(ctx, f)
	if err != nil {
		return plError()
	}
	if which == "p" { // a waiting payment is one with a reference to check
		kept := list[:0]
		for _, x := range list {
			if x.Method.Manual() && x.ExternalRef != "" {
				kept = append(kept, x)
			}
		}
		list = kept
	}
	if len(list) == 0 {
		s := ui.NewPage("🧾", title).Blank().Text("پرداختی نیست.").Screen()
		s.Add(other)
		s.Add(ui.Nav("pl:h")...)
		return s
	}
	total := ui.Pages(len(list), plPerPage)
	page = ui.Clamp(page, total)
	from := page * plPerPage
	chunk := list[from:min(from+plPerPage, len(list))]
	pg := ui.NewPage("🧾", title).Text(ui.PageOf(page, total) + " · " + ui.Int(int64(len(list))) + " پرداخت").Blank()
	for i, x := range chunk {
		pg.Line(strconv.Itoa(i+1) + ". " + ui.Esc(faMethod(x.Method)) + " · " + ui.Esc(payment.Money(x.AmountMinor, x.Currency)) + " · " + ui.Code(strconv.FormatInt(x.TelegramID, 10)) + " · " + statusLine(x.Status))
	}
	var s ui.Screen
	s.Text = pg.String()
	s.AddRows(ui.NumberChips(len(chunk), func(i int) string {
		return ui.D("pl", "po", strconv.FormatInt(chunk[i].ID, 10), which)
	})...)
	s.Add(ui.Pager(page, total, "pl:pm:"+which+":")...)
	s.Add(other)
	s.Add(ui.Nav("pl:h")...)
	return s
}

func (b *Bot) plPaymentPage(ctx context.Context, ps payStore, id int64, back string) ui.Screen {
	var x *store.Payment
	if pg, ok := storeAs[interface {
		Payment(context.Context, int64) (store.Payment, error)
	}](b); ok {
		if got, err := pg.Payment(ctx, id); err == nil {
			x = &got
		}
	}
	backData := "pl:pm:p:0"
	if back == "a" {
		backData = "pl:pm:a:0"
	}
	if x == nil {
		return ui.NewPage("🧾", "پرداخت").Blank().Line(ui.Warn("این پرداخت پیدا نشد.")).Screen(ui.Nav(backData))
	}
	ids := strconv.FormatInt(x.ID, 10)
	pg := ui.NewPage("🧾", "پرداخت").Text(statusLine(x.Status)).
		Field("کاربر", ui.Code(strconv.FormatInt(x.TelegramID, 10))).
		FieldText("پلن", x.PlanTitle).FieldText("روش", faMethod(x.Method)).
		FieldText("مبلغ", payment.Money(x.AmountMinor, x.Currency))
	if x.CodeLapsed {
		pg.Line(ui.Warn("مهلت کد تخفیف گذشته — مبلغ بالا همان است که به کاربر نشان داده شد."))
	}
	if x.ExternalRef != "" && x.Method.Manual() {
		pg.Field("مرجع", ui.Code(x.ExternalRef))
	}
	var s ui.Screen
	s.Text = pg.String()
	switch {
	case x.Status == pay.Pending && x.Method.Manual() && x.ExternalRef != "":
		s.Add(ui.Success("✅ تأیید", ui.D("pl", "pc", ids)), ui.Cb("🗑 رد", ui.D("pl", "pr", ids)))
	case x.Status == pay.Confirmed && x.Method == pay.Stars:
		s.Add(ui.Cb("↩️ بازگشت وجه", ui.D("pl", "rf", ids)))
	}
	s.Add(ui.Nav(backData)...)
	return s
}

func (b *Bot) plDecide(ctx context.Context, c CallbackCtx, svc *payment.Service, ps payStore, id int64, confirm bool) CallbackAnswer {
	var (
		x       store.Payment
		changed bool
		err     error
	)
	verb := "تأیید شد"
	if confirm {
		x, changed, err = svc.Confirm(ctx, id, c.User)
	} else {
		verb = "رد شد"
		x, changed, err = svc.Reject(ctx, id, c.User)
	}
	switch {
	case errors.Is(err, store.ErrNotPending):
		return CallbackAnswer{Text: "این پرداخت قبلاً به شکل دیگری تعیین تکلیف شده.", Alert: true}
	case errors.Is(err, pay.ErrInvalid):
		return CallbackAnswer{Text: "این پرداخت قابل تأیید دستی نیست.", Alert: true}
	case errors.Is(err, store.ErrConflict):
		return CallbackAnswer{Text: "این مرجع قبلاً برای پرداخت دیگری استفاده شده.", Alert: true}
	case errors.Is(err, store.ErrNotFound):
		return CallbackAnswer{Text: "این پرداخت پیدا نشد.", Alert: true}
	case err != nil:
		b.log.Warn("payment decision", "payment", id, "err", err)
		return CallbackAnswer{Text: "الان نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
	}
	b.Render(ctx, c.Chat, c.MessageID, b.plPaymentPage(ctx, ps, x.ID, "p"))
	if !changed {
		return CallbackAnswer{Text: "قبلاً تعیین تکلیف شده بود.", Alert: true}
	}
	return CallbackAnswer{Text: "پرداخت " + verb + "."}
}

func (b *Bot) plRefundAsk(ctx context.Context, c CallbackCtx, ps payStore, id int64) CallbackAnswer {
	ids := strconv.FormatInt(id, 10)
	b.Render(ctx, c.Chat, c.MessageID, ui.ConfirmDanger("↩️", "بازگشت وجه",
		"پولِ این پرداختِ ستاره‌ای به کاربر برمی‌گردد و دسترسی او لغو می‌شود.", "این کار برگشت‌پذیر نیست.",
		"↩️ بله، برگردان", ui.D("pl", "rfy", ids), ui.D("pl", "po", ids, "a")))
	return CallbackAnswer{}
}

func (b *Bot) plRefund(ctx context.Context, c CallbackCtx, svc *payment.Service, ps payStore, id int64) CallbackAnswer {
	switch _, changed, err := svc.Refund(ctx, id, c.User); {
	case errors.Is(err, store.ErrNotFound):
		return CallbackAnswer{Text: "پرداختی با این شناسه نیست.", Alert: true}
	case errors.Is(err, pay.ErrInvalid):
		return CallbackAnswer{Text: "فقط پرداخت تأییدشدهٔ ستاره قابل بازگشت است.", Alert: true}
	case err != nil:
		return CallbackAnswer{Text: "تلگرام بازگشت را نپذیرفت.", Alert: true}
	case !changed:
		b.Render(ctx, c.Chat, c.MessageID, b.plPaymentPage(ctx, ps, id, "a"))
		return CallbackAnswer{Text: "قبلاً بازگردانده شده بود."}
	}
	b.Render(ctx, c.Chat, c.MessageID, b.plPaymentPage(ctx, ps, id, "a"))
	return CallbackAnswer{Text: "بازگردانده شد و دسترسی لغو شد."}
}

// ── subscriptions ──────────────────────────────────────────────────────────

func (b *Bot) plSubscribers(ctx context.Context, ps payStore, page int) ui.Screen {
	subs, err := ps.Subscribers(ctx, true, b.now(), 100)
	if err != nil {
		return plError()
	}
	grant := ui.Cb("➕ دادن اشتراک", "pl:gr")
	if len(subs) == 0 {
		s := ui.NewPage("👥", "اشتراک‌ها").Blank().Text("هنوز کسی اشتراک فعال ندارد.").Screen([]ui.Btn{grant.Styled(ui.StylePrimary)})
		s.Add(ui.Nav("pl:h")...)
		return s
	}
	total := ui.Pages(len(subs), plPerPage)
	page = ui.Clamp(page, total)
	from := page * plPerPage
	chunk := subs[from:min(from+plPerPage, len(subs))]
	pg := ui.NewPage("👥", "اشتراک‌ها").Text(ui.PageOf(page, total) + " · " + ui.Int(int64(len(subs))) + " اشتراک فعال").Blank()
	for i, x := range chunk {
		pg.Line(strconv.Itoa(i+1) + ". " + ui.Code(strconv.FormatInt(x.TelegramID, 10)) + " · " + ui.Esc(x.PlanTitle) + " · " + faUntilPhrase(x.ExpiresAt))
	}
	var s ui.Screen
	s.Text = pg.String()
	s.AddRows(ui.NumberChips(len(chunk), func(i int) string {
		return ui.D("pl", "sv", strconv.FormatInt(chunk[i].TelegramID, 10), strconv.FormatInt(chunk[i].PlanID, 10))
	})...)
	s.Add(ui.Pager(page, total, "pl:su:")...)
	s.Add(grant)
	s.Add(ui.Nav("pl:h")...)
	return s
}

func (b *Bot) plSubscriberPage(ctx context.Context, ps payStore, user, plan int64) ui.Screen {
	subs, err := ps.UserSubscriptions(ctx, user, b.now())
	var x *store.Subscription
	if err == nil {
		for i := range subs {
			if subs[i].PlanID == plan {
				x = &subs[i]
			}
		}
	}
	if x == nil {
		return ui.NewPage("👥", "اشتراک").Blank().Line(ui.Warn("این اشتراک دیگر فعال نیست.")).Screen(ui.Nav("pl:su:0"))
	}
	pg := ui.NewPage("👥", "اشتراک").Text(ui.Status(ui.DotActive, "فعال")).
		Field("کاربر", ui.Code(strconv.FormatInt(user, 10))).FieldText("پلن", x.PlanTitle).
		FieldText("شروع", ui.Jalali(x.StartsAt)).FieldText("پایان", faUntil(x.ExpiresAt))
	var s ui.Screen
	s.Text = pg.String()
	s.Add(ui.Cb("🚫 لغو اشتراک", ui.D("pl", "rv", strconv.FormatInt(user, 10), strconv.FormatInt(plan, 10))))
	s.Add(ui.Nav("pl:su:0")...)
	return s
}

func (b *Bot) plRevokeAsk(ctx context.Context, c CallbackCtx, user, plan int64) CallbackAnswer {
	us, ps := strconv.FormatInt(user, 10), strconv.FormatInt(plan, 10)
	b.Render(ctx, c.Chat, c.MessageID, ui.ConfirmDanger("🚫", "لغو اشتراک",
		"اشتراکِ کاربر "+ui.Code(us)+" لغو می‌شود و دیگر به کدهای پلن‌دار دسترسی ندارد.", "پولی برنمی‌گردد.",
		"🚫 بله، لغو شود", ui.D("pl", "rvy", us, ps), ui.D("pl", "sv", us, ps)))
	return CallbackAnswer{}
}

func (b *Bot) plRevoke(ctx context.Context, c CallbackCtx, ps payStore, user, plan int64) CallbackAnswer {
	switch err := ps.RevokeSubscription(ctx, user, plan); {
	case err == nil:
	case errors.Is(err, store.ErrNotFound):
		return CallbackAnswer{Text: "این کاربر اشتراکی با این پلن ندارد.", Alert: true}
	default:
		return CallbackAnswer{Text: "الان نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
	}
	b.Render(ctx, c.Chat, c.MessageID, b.plSubscribers(ctx, ps, 0))
	return CallbackAnswer{Text: "اشتراک لغو شد."}
}

// plGrantPlans asks which plan to give a user.
func (b *Bot) plGrantPlans(ctx context.Context, user int64) ui.Screen {
	ps, _ := b.pays()
	us := strconv.FormatInt(user, 10)
	plans, err := ps.Plans(ctx, true)
	pg := ui.NewPage("👤", "دادن اشتراک").Blank().Line("کاربر: " + ui.Code(us))
	if err != nil || len(plans) == 0 {
		return pg.Blank().Text("هنوز پلن فعالی ندارید.").Screen([]ui.Btn{ui.Cb("➕ پلن جدید", "pl:new")}, ui.Nav("pl:su:0"))
	}
	pg.Blank().Text("کدام پلن را بدهم؟")
	var s ui.Screen
	s.Text = pg.String()
	var chips []ui.Btn
	for _, p := range plans {
		chips = append(chips, ui.Cb(p.Title, ui.D("pl", "gp", us, strconv.FormatInt(p.ID, 10))))
	}
	s.AddRows(ui.ChipRows(2, chips...)...)
	s.Add(ui.Nav("pl:su:0")...)
	return s
}

func (b *Bot) plGrantAsk(ctx context.Context, c CallbackCtx, ps payStore, user, plan int64) CallbackAnswer {
	pl, err := ps.Plan(ctx, plan)
	if err != nil {
		return CallbackAnswer{Text: "این پلن دیگر وجود ندارد.", Alert: true}
	}
	us := strconv.FormatInt(user, 10)
	b.Render(ctx, c.Chat, c.MessageID, ui.ConfirmSuccess("👤", "دادن اشتراک",
		"پلنِ «"+ui.Esc(pl.Title)+"» ("+faDays(pl.DurationDays)+") به کاربر "+ui.Code(us)+" داده می‌شود و به او خبر می‌دهم.", "",
		"✅ بله، بده", ui.D("pl", "gy", us, strconv.FormatInt(plan, 10)), ui.D("pl", "gu", us)))
	return CallbackAnswer{}
}

func (b *Bot) plGrant(ctx context.Context, c CallbackCtx, svc *payment.Service, user, plan int64) CallbackAnswer {
	if _, err := svc.Grant(ctx, user, plan, c.User); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return CallbackAnswer{Text: "پلنی با این شناسه نیست.", Alert: true}
		}
		return CallbackAnswer{Text: "الان نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
	}
	s := ui.NewPage("✅", "اشتراک داده شد").Blank().Line("کاربر: "+ui.Code(strconv.FormatInt(user, 10))).
		Screen([]ui.Btn{ui.Cb("👥 اشتراک‌ها", "pl:su:0")}, ui.Nav("pl:h"))
	b.Render(ctx, c.Chat, c.MessageID, s)
	return CallbackAnswer{Text: "اشتراک داده شد."}
}

// ── S36: the plan of one code ──────────────────────────────────────────────

func (b *Bot) plCodePlan(ctx context.Context, ps payStore, codeID string) ui.Screen {
	back := ui.D("c", "o", codeID)
	cd, err := b.store.Code(ctx, code.ID(codeID))
	if err != nil {
		return ui.NewPage("💳", "پلن کد").Blank().Line(ui.Warn("این کد دیگر وجود ندارد؛ شاید حذف شده.")).Screen([]ui.Btn{ui.Cb("🗂 کدها", "c:l:all:0")}, ui.Nav(""))
	}
	cur := cd.Gates.Entitlement
	plans, _ := ps.Plans(ctx, true)
	pg := ui.NewPage("💳", "پلن کد").Blank().Field("کد", ui.Code(string(cd.Slug)))
	switch {
	case cur == "":
		pg.Text("هر کسی می‌تواند بگیرد (پلن لازم نیست).")
	case cur == "any":
		pg.Text("فقط دارندگان هر اشتراک فعال.")
	default:
		pg.Text("فقط دارندگان یک پلنِ مشخص.")
	}
	pg.Hint("یکی را انتخاب کنید.")
	var s ui.Screen
	s.Text = pg.String()
	chips := []ui.Btn{
		ui.Chip("هیچ‌کدام", cur == "", ui.D("pl", "cs", codeID, "off")),
		ui.Chip("همهٔ پلن‌ها", cur == "any", ui.D("pl", "cs", codeID, "any")),
	}
	for _, p := range plans {
		id := strconv.FormatInt(p.ID, 10)
		chips = append(chips, ui.Chip(p.Title, cur == "plan:"+id, ui.D("pl", "cs", codeID, id)))
	}
	s.AddRows(ui.ChipRows(2, chips...)...)
	s.Add(ui.Nav(back)...)
	return s
}

func (b *Bot) plCodePlanSet(ctx context.Context, c CallbackCtx, ps payStore, codeID, val string) CallbackAnswer {
	if _, err := b.store.Code(ctx, code.ID(codeID)); err != nil {
		b.Render(ctx, c.Chat, c.MessageID, b.plCodePlan(ctx, ps, codeID))
		return CallbackAnswer{}
	}
	ent := ""
	switch val {
	case "off":
	case "any":
		ent = "any"
	default:
		if _, err := ps.Plan(ctx, atoi64(val)); err != nil {
			return CallbackAnswer{Text: "این پلن دیگر وجود ندارد.", Alert: true}
		}
		ent = "plan:" + strings.TrimSpace(val)
	}
	if err := ps.SetEntitlement(ctx, codeID, ent); err != nil {
		return CallbackAnswer{Text: "الان نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
	}
	b.Render(ctx, c.Chat, c.MessageID, b.plCodePlan(ctx, ps, codeID))
	if ent == "" {
		return CallbackAnswer{Text: "کد رایگان شد."}
	}
	return CallbackAnswer{Text: "کد پلن‌دار شد."}
}
