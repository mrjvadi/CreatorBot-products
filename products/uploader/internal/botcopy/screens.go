package botcopy

import (
	"context"
	"slices"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/bottext"
)

// Buttons keep their callback data in the bot; here are only their words and
// where a press leads in the demo. The owner may take off a button made here.
func button(key, label, to string) bottext.Button {
	return bottext.Button{Key: key, Default: label, To: to}
}

// locked is a button the owner cannot take off: the way back, a step of paying
// or cancelling, passing the join wall, or what a user needs to reach what they
// paid for.
func locked(key, label, to string, why bottext.LockReason) bottext.Button {
	b := button(key, label, to)
	b.Fixed, b.Why = true, why
	return b
}

// open makes a screen one an owner's button may lead to; its name in the panel
// is the catalogue's "target.<id>".
func open(s bottext.Screen) bottext.Screen {
	s.Target = "target." + s.ID
	return s
}

// row is a sample row of a list the bot fills at run time.
func row(label, to string) bottext.Button {
	return bottext.Button{Default: label, To: to, Data: true}
}

func rows(r ...[]bottext.Button) [][]bottext.Button { return r }

func one(b ...bottext.Button) []bottext.Button { return b }

func screen(id, text string, r ...[]bottext.Button) bottext.Screen {
	return bottext.Screen{ID: id, Text: text, Rows: r}
}

func screens() []bottext.Screen {
	var (
		home   = locked("btn.home", "🏠 منوی اصلی", "welcome", bottext.LockBack)
		back   = locked("btn.back", "↩️ بازگشت", bottext.BackScreen, bottext.LockBack)
		cancel = locked("btn.cancel", "↩️ لغو", "welcome", bottext.LockBack)
		out    = []bottext.Screen{menuScreen()}
	)
	out = append(out,
		open(screen("help", "text.help")),
		open(screen("support", "text.support")),
		screen("join", "text.not_member", one(row("کانال اول", ""), row("کانال دوم", "")), one(locked("btn.joined", "✅ عضو شدم", "file", bottext.LockJoin))),
		screen("password", "text.password", one(cancel)),
		screen("locked", "text.locked"),
		screen("expired", "text.expired", one(button("menu.support.label", "💬 پشتیبانی", "support"))),
		screen("not_found", "text.not_found", one(button("menu.search.label", "🔍 جستجو", "search"))),
		screen("entitlement", "text.entitlement", one(row("یک‌ماهه — 120,000 تومان", "plan")), one(back)),
		screen("send_failed", "text.send_failed", one(locked("btn.retry", "🔄 دوباره امتحان", "file", ""))),
		screen("file", "text.under_file", one(row("👍 12", ""), row("👎 1", "")),
			one(locked("btn.resend", "🔁 دریافت دوباره", "", ""), button("btn.report", "⚠️ گزارش", ""))),
		screen("warn", "delivery.warn"),
		screen("removed", "delivery.resend_gone", one(locked("btn.resend", "🔁 دریافت دوباره", "file", ""))),
		screen("suggest", "lock.optional", one(row("کانال پیشنهادی", ""))),
		screen("left", "member.left", one(row("کانال ما", "")), one(locked("btn.joined", "✅ عضو شدم", "file", bottext.LockJoin))),
		open(screen("search", "text.search_prompt", one(cancel))),
		open(screen("folders", "folder.root", one(row("📁 فیلم‌ها", "")), one(row("📁 کتاب‌ها", "")), one(home))),
		screen("saved", "text.under_file", one(button("btn.folders", "📁 پوشه‌ها", "folders")), one(home)),
		open(screen("upload", "text.upload_prompt")),
		screen("approved", "text.upload_approved"),
		open(screen("plans", "pay.plans", one(row("یک‌ماهه — 120,000 تومان", "plan")), one(back))),
		screen("plan", "pay.plan", one(locked("btn.from_balance", "💰 پرداخت از موجودی", "wallet", bottext.LockPay)), one(row("کارت‌به‌کارت", "card")), one(back)),
		screen("gateway", "pay.gateway", one(locked("btn.gateway", "🔗 پرداخت در درگاه", "", bottext.LockPay)), one(locked("btn.paid", "✅ پرداخت کردم", "", bottext.LockPay)), one(back)),
		screen("proof_ask", "pay.proof_ask", one(locked("btn.proof_yes", "✅ ثبت رسید", "", bottext.LockPay), locked("btn.proof_no", "🚫 رسید نیست", "", bottext.LockPay))),
		screen("proof_declined", "pay.proof_declined", one(locked("btn.proof_have", "🧾 فرستادن رسید", "proof_send", bottext.LockPay)), one(home)),
		screen("proof_send", "pay.proof_send", one(home)),
		screen("closed", "pay.closed", one(locked("btn.plans", "💳 پلن‌ها", "plans", bottext.LockPay))),
		screen("card", "pay.card", one(locked("btn.copy_card", "📋 کپی شماره کارت", "", bottext.LockPay)), one(cancel)),
		screen("ton", "pay.ton", one(locked("btn.copy_address", "📋 کپی آدرس", "", bottext.LockPay), locked("btn.copy_comment", "📋 کپی کامنت", "", bottext.LockPay)), one(cancel)),
		open(screen("wallet", "wallet.home", one(locked("btn.topup", "➕ شارژ حساب", "topup", bottext.LockPay)),
			one(button("btn.referral", "👥 دعوت دوستان", "referral")), one(home))),
		open(screen("referral", "referral.card", one(home))),
		screen("code", "code.ask", one(cancel)),
		screen("topup", "wallet.topup", one(row("50,000 تومان", "")), one(locked("btn.custom_amount", "✏️ مبلغ دلخواه", "", bottext.LockPay)), one(back)),
		open(screen("series_list", "series.list", one(row("🎬 آموزش عکاسی", "series")), one(home))),
		screen("series", "series.page", one(locked("btn.buy_series", "🛒 خرید کل مجموعه", "", bottext.LockPay)),
			one(locked("btn.series_new", "🆕 جدید", "", "")), one(locked("btn.series_owned", "✅ خریداری‌شده", "", "")), one(back), one(home)),
		screen("new_episode", "series.new_episode", one(locked("btn.get_episode", "▶️ دریافت قسمت", "file", ""))),
		screen("buy", "wallet.buy", one(locked("btn.from_balance", "💰 پرداخت از موجودی", "wallet", bottext.LockPay)),
			one(locked("btn.free", "🎁 دریافت رایگان", "unlocked", "")), one(row("کارت‌به‌کارت", "card")),
			one(button("btn.code", "🎟 کد تخفیف دارم", "code")), one(back)),
		screen("verified", "pay.verified", one(locked("btn.get_file", "📥 دریافت فایل", "file", "")), one(home)),
		screen("paid", "pay.active", one(locked("btn.get_file", "📥 دریافت فایل", "file", ""))),
		screen("topped", "wallet.topped", one(button("btn.my_account", "💰 حساب من", "wallet"))),
		screen("unlocked", "pay.unlocked", one(locked("btn.get_file", "📥 دریافت فایل", "file", "")), one(button("btn.series_page", "🎬 صفحهٔ مجموعه", "series"))),
	)
	return out
}

// menuScreen is the welcome with the keyboard under the chat box. Which of
// these buttons show is decided by the switches on the menu page.
func menuScreen() bottext.Screen {
	menu := func(id, label, to string) bottext.Button { return button("menu."+id+".label", label, to) }
	return bottext.Screen{ID: "welcome", Text: "welcome", Target: "target.welcome", Reply: true, Rows: rows(
		one(menu("newest", "🆕 جدیدترین‌ها", ""), menu("popular", "🔥 پربازدیدها", "")),
		one(menu("top", "⭐️ محبوب‌ترین‌ها", ""), menu("search", "🔍 جستجو", "search")),
		one(menu("help", "❓ راهنما", "help"), menu("support", "💬 پشتیبانی", "support")),
		one(menu("wallet", "💰 حساب من", "wallet"), menu("series", "🎬 مجموعه‌ها", "series_list")), one(menu("upload", "📤 ارسال فایل", "upload")),
	)}
}

// screenFor is the screen the message of text key is, "" when it has none that
// carries buttons under it.
func screenFor(key string, kb *tg.InlineKeyboardMarkup) string {
	switch key {
	case "file.count":
		return "file"
	case "text.under_file":
		if opensFolders(kb) {
			return "saved"
		}
		return "file"
	}
	for _, s := range screens() {
		if s.Text == key && !s.Reply {
			return s.ID
		}
	}
	return ""
}

func opensFolders(kb *tg.InlineKeyboardMarkup) bool {
	if kb == nil {
		return false
	}
	return slices.ContainsFunc(kb.InlineKeyboard, func(row []tg.InlineKeyboardButton) bool {
		return slices.ContainsFunc(row, func(b tg.InlineKeyboardButton) bool { return strings.HasPrefix(b.CallbackData, "fo:") })
	})
}

// Arranged is kb, built by the bot for the message of text key, as the owner
// arranged that message's buttons.
func Arranged(ctx context.Context, words *Copy, key string, kb *tg.InlineKeyboardMarkup) *tg.InlineKeyboardMarkup {
	return words.Arranged(ctx, screenFor(key, kb), kb)
}
