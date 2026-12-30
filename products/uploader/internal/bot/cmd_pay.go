package bot

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Admin commands for payments. Everything here is also in the panel
// (pages/payments).
//
//	/plan ls|add|rm|on|off|title|price|days     plans            (manage_settings)
//	/payset ...                                 methods and keys (manage_settings)
//	/paywall <code|all> <plan_id|any|off>       gate a code      (manage_codes)
//	/grant <user> <plan>   /revoke <user> <plan>                 (manage_users)
//	/payments [status]     /refund <payment>                     (manage_users)

var pendingPayKey = RegisterPending("pay_key", payKeyPending)

func init() {
	// The old commands are shortcuts now: no arguments opens the page (spec
	// section 5); with arguments they act and answer with a button to the page.
	RegisterCommand("plan", Command{Perm: admin.ManageSettings, Run: salesOpenBtn(cmdPlan, "💰 فروش و پلن‌ها", "pl:ls:0")})
	RegisterCommand("payset", Command{Perm: admin.ManageSettings, Run: salesOpenBtn(cmdPaySet, "💳 روش‌های پرداخت", "pl:ms")})
	RegisterCommand("paywall", Command{Perm: admin.ManageCodes, Run: cmdPaywall})
	RegisterCommand("grant", Command{Perm: admin.ManageUsers, Run: salesOpenBtn(cmdGrant, "👥 اشتراک‌ها", "pl:su:0")})
	RegisterCommand("revoke", Command{Perm: admin.ManageUsers, Run: salesOpenBtn(cmdRevoke, "👥 اشتراک‌ها", "pl:su:0")})
	RegisterCommand("payments", Command{Perm: admin.ManageUsers, Run: salesOpenBtn(cmdPayments, "🧾 پرداخت‌ها", "pl:pm:p:0")})
	RegisterCommand("refund", Command{Perm: admin.ManageUsers, Run: salesOpenBtn(cmdRefund, "🧾 پرداخت‌ها", "pl:pm:a:0")})
}

const usagePlan = `<b>پلن‌ها</b>
/plan ls — فهرست
/plan add &lt;قیمت&gt; &lt;IRT|TON|TRON|XTR&gt; &lt;روز&gt; &lt;عنوان&gt; — افزودن (روز 0 یا «همیشگی»: بدون پایان)
/plan on|off &lt;شناسه&gt; — روشن/خاموش
/plan title &lt;شناسه&gt; &lt;عنوان&gt;  ·  /plan price &lt;شناسه&gt; &lt;قیمت&gt;  ·  /plan days &lt;شناسه&gt; &lt;روز&gt;
/plan rm &lt;شناسه&gt; — حذف (فقط اگر هیچ‌جا استفاده نشده)`

func cmdPlan(ctx context.Context, b *Bot, c CmdContext) string {
	ps, ok := b.pays()
	if !ok {
		return msgNoPayments
	}
	if len(c.Args) == 0 {
		b.openSales(ctx, c.Chat, "pl:h")
		return ""
	}
	sub, args := strings.ToLower(c.Args[0]), c.Args[1:]
	switch sub {
	case "ls", "list":
		plans, err := ps.Plans(ctx, false)
		if err != nil {
			return msgTryLater
		}
		if len(plans) == 0 {
			return "هنوز پلنی نیست. مثال: /plan add 50000 IRT 30 ماهانه"
		}
		var sb strings.Builder
		for _, p := range plans {
			state := "روشن"
			if !p.Active {
				state = "خاموش"
			}
			fmt.Fprintf(&sb, "<b>#%d</b> %s — %s — %d روز — %s\n", p.ID, esc(p.Title), esc(payment.Money(p.PriceMinor, p.Currency)), p.DurationDays, state)
		}
		return sb.String()
	case "add":
		if len(args) < 4 {
			return usagePlan
		}
		cur := pay.Currency(strings.ToUpper(args[1]))
		price, err := pay.ParsePrice(args[0], cur)
		days, dok := parseDays(args[2])
		if err != nil || !dok {
			return "قیمت یا تعداد روز درست نیست.\n\n" + usagePlan
		}
		p, err := ps.CreatePlan(ctx, pay.Plan{Title: strings.Join(args[3:], " "), PriceMinor: price, Currency: cur, DurationDays: days, Active: true})
		if err != nil {
			return planErr(err)
		}
		return fmt.Sprintf("پلن #%d ساخته شد.", p.ID)
	case "on", "off", "title", "price", "days", "rm", "del":
		if len(args) == 0 {
			return usagePlan
		}
		id, err := strconv.ParseInt(args[0], 10, 64)
		if err != nil {
			return usagePlan
		}
		if sub == "rm" || sub == "del" {
			switch err := ps.DeletePlan(ctx, id); {
			case err == nil:
				return "حذف شد."
			case errors.Is(err, store.ErrNotFound):
				return "پلنی با این شناسه نیست."
			case errors.Is(err, store.ErrPlanInUse):
				return "این پلن استفاده شده؛ به‌جای حذف خاموشش کنید: /plan off " + args[0]
			default:
				return msgTryLater
			}
		}
		p, err := ps.Plan(ctx, id)
		if err != nil {
			return "پلنی با این شناسه نیست."
		}
		switch sub {
		case "on", "off":
			p.Active = sub == "on"
		case "title":
			p.Title = strings.Join(args[1:], " ")
		case "price":
			if len(args) < 2 {
				return usagePlan
			}
			v, err := pay.ParsePrice(args[1], p.Currency)
			if err != nil {
				return "قیمت درست نیست."
			}
			p.PriceMinor = v
		case "days":
			if len(args) < 2 {
				return usagePlan
			}
			n, ok := parseDays(args[1])
			if !ok {
				return "تعداد روز درست نیست."
			}
			p.DurationDays = n
		}
		if _, err := ps.UpdatePlan(ctx, p); err != nil {
			return planErr(err)
		}
		return "ذخیره شد."
	}
	return usagePlan
}

func planErr(err error) string {
	if errors.Is(err, store.ErrInvalid) || errors.Is(err, pay.ErrInvalid) {
		return "ورودی درست نیست: عنوان 1 تا 60 حرف، قیمت بیشتر از صفر، مدت 1 تا 3650 روز."
	}
	return msgTryLater
}

// ── /payset ────────────────────────────────────────────────────────────────

const usagePaySet = `<b>تنظیمات پرداخت</b>
/payset — وضعیت
/payset on|off &lt;zarinpal|zibal|card|ton|tron|stars&gt;
/payset card &lt;شماره کارت&gt; [نام صاحب کارت]
/payset ton &lt;آدرس&gt;  ·  /payset tron &lt;آدرس&gt;
/payset key &lt;zarinpal|zibal&gt; — ارسال کلید مرچنت (پیام شما بلافاصله پاک می‌شود)
/payset key &lt;zarinpal|zibal&gt; clear — حذف کلید
/payset quota &lt;تعداد&gt; — تعداد دریافت رایگان قبل از پرداخت
/payset sandbox on|off — محیط آزمایشی زرین‌پال`

func cmdPaySet(ctx context.Context, b *Bot, c CmdContext) string {
	svc := paySvc()
	if svc == nil {
		return msgNoPayments
	}
	if len(c.Args) == 0 {
		b.openSales(ctx, c.Chat, "pl:ms")
		return ""
	}
	sub, args := strings.ToLower(c.Args[0]), c.Args[1:]
	var patch payment.SettingsPatch
	switch sub {
	case "on", "off":
		if len(args) != 1 || !pay.Method(strings.ToLower(args[0])).Valid() {
			return usagePaySet
		}
		patch.On = map[pay.Method]bool{pay.Method(strings.ToLower(args[0])): sub == "on"}
	case "card":
		if len(args) == 0 {
			return usagePaySet
		}
		// The card number may be typed with spaces: take leading digit groups.
		i := 0
		for i < len(args) && strings.Trim(args[i], "0123456789-") == "" {
			i++
		}
		num, holder := strings.Join(args[:i], " "), strings.Join(args[i:], " ")
		patch.CardNumber, patch.CardHolder = &num, &holder
	case "ton":
		if len(args) != 1 {
			return usagePaySet
		}
		patch.TONAddress = &args[0]
	case "tron":
		if len(args) != 1 {
			return usagePaySet
		}
		patch.TRONAddress = &args[0]
	case "quota":
		n, err := strconv.Atoi(strings.Join(args, ""))
		if err != nil {
			return usagePaySet
		}
		patch.FreeQuota = &n
	case "sandbox":
		on := len(args) == 1 && args[0] == "on"
		patch.ZarinpalSandbox = &on
	case "key":
		return b.payKey(ctx, svc, c, args)
	default:
		return usagePaySet
	}
	if err := svc.SaveSettings(ctx, patch); err != nil {
		if errors.Is(err, pay.ErrInvalid) {
			return "ورودی درست نیست.\n\n" + usagePaySet
		}
		return msgTryLater
	}
	return "ذخیره شد."
}

func (b *Bot) payStatus(ctx context.Context, svc *payment.Service) string {
	on, ready, err := svc.Ready(ctx)
	if err != nil {
		return msgTryLater
	}
	var sb strings.Builder
	sb.WriteString("<b>روش‌های پرداخت</b>\n")
	for _, m := range pay.Offered {
		state := "خاموش"
		switch {
		case on[m] && ready[m]:
			state = "فعال"
		case on[m]:
			state = "روشن ولی ناقص (تنظیم نشده)"
		case ready[m]:
			state = "تنظیم شده، خاموش"
		}
		fmt.Fprintf(&sb, "• %s: %s\n", m.Fa(), state)
	}
	if !svc.KeyAvailable() {
		sb.WriteString("\nکلید رمزنگاری روی سرور تنظیم نیست؛ کلید درگاه‌ها ذخیره نمی‌شود.")
	}
	sb.WriteString("\n" + usagePaySet)
	return sb.String()
}

func (b *Bot) payKey(ctx context.Context, svc *payment.Service, c CmdContext, args []string) string {
	if len(args) == 0 || !pay.Method(strings.ToLower(args[0])).Gateway() {
		return usagePaySet
	}
	m := pay.Method(strings.ToLower(args[0]))
	if len(args) > 1 && strings.ToLower(args[1]) == "clear" {
		if err := svc.ClearSecret(ctx, m); err != nil {
			return msgTryLater
		}
		return "کلید حذف شد."
	}
	if !svc.KeyAvailable() {
		return "کلید رمزنگاری روی سرور تنظیم نیست؛ ذخیره‌ی کلید درگاه ممکن نیست. به مدیر سرور بگویید."
	}
	b.setPending(ctx, c.User, pendingState{kind: pendingPayKey}.With("method", string(m)))
	return "کلید (merchant) " + m.Fa() + " را در پیام بعدی بفرستید. پیام شما بعد از ذخیره پاک می‌شود. انصراف: /cancel"
}

// payKeyPending takes the merchant key. The message is deleted whatever the
// outcome, the key is never echoed, never logged.
func payKeyPending(ctx context.Context, b *Bot, m *tg.Message, st pendingState) bool {
	secret := strings.TrimSpace(m.Text)
	if secret == "" {
		return false
	}
	user := m.From.ID
	_ = b.tg.DeleteMessage(ctx, m.Chat.ID, m.MessageID)
	b.clearPending(ctx, user)
	svc := paySvc()
	a, err := b.store.Admin(ctx, user)
	if svc == nil || err != nil || !a.Can(admin.ManageSettings) {
		b.reply(ctx, m.Chat.ID, 0, msgUnknownCommand, nil)
		return true
	}
	method, _ := st.Get("method")
	switch err := svc.SetSecret(ctx, pay.Method(method), secret); {
	case err == nil:
		b.reply(ctx, m.Chat.ID, 0, "✅ کلید ذخیره شد (رمزنگاری‌شده). پیام شما پاک شد.", nil)
	case errors.Is(err, secretbox.ErrNoKey):
		b.reply(ctx, m.Chat.ID, 0, "کلید رمزنگاری روی سرور تنظیم نیست؛ چیزی ذخیره نشد.", nil)
	case errors.Is(err, pay.ErrInvalid), errors.Is(err, store.ErrInvalid):
		b.reply(ctx, m.Chat.ID, 0, "کلید معتبر نیست (بدون فاصله و نقل‌قول، حداکثر 200 حرف).", nil)
	default:
		b.log.Warn("store gateway key", "method", method) // never the value, never the error text
		b.reply(ctx, m.Chat.ID, 0, msgTryLater, nil)
	}
	return true
}

// ── /paywall ───────────────────────────────────────────────────────────────

func cmdPaywall(ctx context.Context, b *Bot, c CmdContext) string {
	if len(c.Args) == 0 {
		if c.Admin.Can(admin.ManageSettings) || c.Admin.Can(admin.ManageUsers) {
			b.openSales(ctx, c.Chat, "pl:h")
			return ""
		}
		return "پلنِ هر کد را از صفحهٔ خودش بگذارید: «🗂 کدها» ← کد ← «💳 پلن»."
	}
	ps, ok := b.pays()
	if !ok || len(c.Args) != 2 {
		return "/paywall &lt;کد|all&gt; &lt;شناسه‌ی پلن|any|off&gt;\nany: هر اشتراک فعال · off: رایگان · all: همه‌ی کدها"
	}
	ent := ""
	switch v := strings.ToLower(c.Args[1]); v {
	case "off":
	case "any":
		ent = "any"
	default:
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return "شناسه‌ی پلن درست نیست."
		}
		if _, err := ps.Plan(ctx, id); err != nil {
			return "پلنی با این شناسه نیست."
		}
		ent = "plan:" + v
	}
	if strings.EqualFold(c.Args[0], "all") {
		n, err := ps.SetAllEntitlements(ctx, ent)
		if err != nil {
			return msgTryLater
		}
		return fmt.Sprintf("برای %d کد اعمال شد.", n)
	}
	slug, err := code.ParseSlug(c.Args[0])
	if err != nil {
		return msgBadCode
	}
	cd, err := b.store.CodeBySlug(ctx, slug)
	if err != nil {
		return msgNoSuchCode
	}
	if err := ps.SetEntitlement(ctx, string(cd.ID), ent); err != nil {
		return msgTryLater
	}
	if ent == "" {
		return "کد رایگان شد."
	}
	return "کد فقط برای دارندگان اشتراک است."
}

// ── /grant /revoke /payments /refund ───────────────────────────────────────

func cmdGrant(ctx context.Context, b *Bot, c CmdContext) string {
	svc := paySvc()
	if len(c.Args) == 0 {
		b.openSales(ctx, c.Chat, "pl:su:0")
		return ""
	}
	if svc == nil || len(c.Args) != 2 {
		return "/grant &lt;آیدی کاربر&gt; &lt;شناسه‌ی پلن&gt;"
	}
	u, err1 := strconv.ParseInt(c.Args[0], 10, 64)
	p, err2 := strconv.ParseInt(c.Args[1], 10, 64)
	if err1 != nil || err2 != nil {
		return "/grant &lt;آیدی کاربر&gt; &lt;شناسه‌ی پلن&gt;"
	}
	if _, err := svc.Grant(ctx, u, p, c.User); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "پلنی با این شناسه نیست."
		}
		return msgTryLater
	}
	return "اشتراک داده شد."
}

func cmdRevoke(ctx context.Context, b *Bot, c CmdContext) string {
	if len(c.Args) == 0 {
		b.openSales(ctx, c.Chat, "pl:su:0")
		return ""
	}
	ps, ok := b.pays()
	if !ok || len(c.Args) != 2 {
		return "/revoke &lt;آیدی کاربر&gt; &lt;شناسه‌ی پلن&gt;"
	}
	u, err1 := strconv.ParseInt(c.Args[0], 10, 64)
	p, err2 := strconv.ParseInt(c.Args[1], 10, 64)
	if err1 != nil || err2 != nil {
		return "/revoke &lt;آیدی کاربر&gt; &lt;شناسه‌ی پلن&gt;"
	}
	switch err := ps.RevokeSubscription(ctx, u, p); {
	case err == nil:
		return "اشتراک لغو شد."
	case errors.Is(err, store.ErrNotFound):
		return "این کاربر اشتراکی با این پلن ندارد."
	}
	return msgTryLater
}

func cmdPayments(ctx context.Context, b *Bot, c CmdContext) string {
	ps, ok := b.pays()
	if !ok {
		return msgNoPayments
	}
	if len(c.Args) == 0 || c.Args[0] == "pending" {
		b.openSales(ctx, c.Chat, "pl:pm:p:0")
		return ""
	}
	if c.Args[0] == "all" {
		b.openSales(ctx, c.Chat, "pl:pm:a:0")
		return ""
	}
	f := store.PaymentFilter{Status: pay.Pending, Limit: 15}
	if len(c.Args) > 0 {
		f.Status = pay.Status(strings.ToLower(c.Args[0]))
		if c.Args[0] == "all" {
			f.Status = ""
		}
	}
	list, err := ps.Payments(ctx, f)
	if err != nil {
		return msgTryLater
	}
	if len(list) == 0 {
		return "پرداختی نیست."
	}
	var sb strings.Builder
	for _, p := range list {
		fmt.Fprintf(&sb, "<code>%s</code> %s · %s · %s · <code>%d</code> · %s\n", paymentCode(p.ID), p.Status, faMethod(p.Method), esc(payment.Money(p.AmountMinor, p.Currency)), p.TelegramID, esc(p.PlanTitle))
	}
	sb.WriteString("\nوضعیت‌ها: pending confirmed rejected failed refunded all")
	return sb.String()
}

func cmdRefund(ctx context.Context, b *Bot, c CmdContext) string {
	svc := paySvc()
	if len(c.Args) == 0 {
		b.openSales(ctx, c.Chat, "pl:pm:a:0")
		return ""
	}
	if svc == nil || len(c.Args) != 1 {
		return "/refund &lt;کد پیگیری پرداخت&gt; — فقط پرداخت‌های ستاره"
	}
	// the tracking code only: a code can be all digits, so a number is never
	// read as a row
	id, ok := int64(0), false
	if eng := svc.Engine(); eng != nil {
		id, ok = eng.PaymentByCode(c.Args[0])
	}
	if !ok {
		return "کد پیگیری درست نیست."
	}
	switch _, changed, err := svc.Refund(ctx, id, c.User); {
	case errors.Is(err, store.ErrNotFound):
		return "پرداختی با این شناسه نیست."
	case errors.Is(err, pay.ErrInvalid):
		return "فقط پرداخت تأییدشده‌ی ستاره قابل بازگشت است."
	case err != nil:
		return "تلگرام بازگشت را نپذیرفت."
	case !changed:
		return "قبلاً بازگردانده شده."
	}
	return "بازگردانده شد و دسترسی لغو شد."
}

// paymentCode is the tracking code of a payment, as people see it.
func paymentCode(id int64) string {
	if svc := paySvc(); svc != nil {
		return svc.Code(id)
	}
	return ""
}
