// Package i18n holds every user-facing string of the bot in fa and en.
// No hard-coded single-language text may reach the user (UX standard §4/§9):
// both languages are first-class, short and professionally worded.
package i18n

import "fmt"

// Lang is a supported UI language.
type Lang string

const (
	FA Lang = "fa"
	EN Lang = "en"
)

// Parse normalises a Telegram language_code to a supported language.
func Parse(code string) Lang {
	if len(code) >= 2 && code[:2] == "fa" {
		return FA
	}
	return EN
}

// Key identifies a message. Buttons use the Btn* keys.
type Key string

const (
	Welcome       Key = "welcome"
	WelcomeSub    Key = "welcome_sub"
	SendLinkHint  Key = "send_link_hint"
	Queued        Key = "queued"
	Processing    Key = "processing"
	Delivered     Key = "delivered"
	SourceLine    Key = "source_line"
	QuotaTitle    Key = "quota_title"
	QuotaLine     Key = "quota_line"
	PlansTitle    Key = "plans_title"
	PlanLine      Key = "plan_line"
	ConfirmBuy    Key = "confirm_buy"
	Receipt       Key = "receipt"
	Terms         Key = "terms"
	HistoryTitle  Key = "history_title"
	HistoryEmpty  Key = "history_empty"
	SettingsTitle Key = "settings_title"
	LanguageSet   Key = "language_set"
	ReportThanks  Key = "report_thanks"
	StaleMenu     Key = "stale_menu"
	Working       Key = "working"

	ErrNotInstagram Key = "err_not_instagram"
	ErrPrivate      Key = "err_private"
	ErrNotFound     Key = "err_not_found"
	ErrQuota        Key = "err_quota"
	ErrQueueFull    Key = "err_queue_full"
	ErrBusy         Key = "err_busy"
	ErrRateLimit    Key = "err_rate_limit"
	ErrBlocked      Key = "err_blocked"
	ErrJoinFirst    Key = "err_join_first"
	ErrPayFailed    Key = "err_pay_failed"
	ErrGeneric      Key = "err_generic"
	ErrTooLarge     Key = "err_too_large"

	BtnDownload Key = "btn_download"
	BtnQuota    Key = "btn_quota"
	BtnPlans    Key = "btn_plans"
	BtnHistory  Key = "btn_history"
	BtnTerms    Key = "btn_terms"
	BtnLanguage Key = "btn_language"
	BtnBack     Key = "btn_back"
	BtnHome     Key = "btn_home"
	BtnCancel   Key = "btn_cancel"
	BtnRetry    Key = "btn_retry"
	BtnConfirm  Key = "btn_confirm"
	BtnReport   Key = "btn_report"
	BtnPrev     Key = "btn_prev"
	BtnNext     Key = "btn_next"
	BtnBuyPro   Key = "btn_buy_pro"
	BtnBuyVIP   Key = "btn_buy_vip"
	BtnJoin     Key = "btn_join"
	BtnCheck    Key = "btn_check"
	WalletTitle Key = "wallet_title"
	WalletBody  Key = "wallet_body"
	BtnWallet   Key = "btn_wallet"
	QuotaNote   Key = "quota_note"
	MonthWord   Key = "month_word"
)

var texts = map[Lang]map[Key]string{
	FA: {
		Welcome:      "⬇️ دانلودر",
		WelcomeSub:   "لینک ریلز یا پست اینستاگرام را بفرستید؛ فایل را همین‌جا تحویل می‌گیرید.",
		SendLinkHint: "لینک را همین حالا بفرستید 👇",
		Queued:       "⏳ در صف است…\nجای شما در صف: %d",
		Processing:   "⏳ در حال آماده‌سازی فایل…",
		Delivered:    "✅ آماده شد",
		SourceLine:   "منبع: @%s\n%s",
		QuotaTitle:   "📊 سهمیه امروز",
		QuotaLine:    "سطح: %s\nباقی‌مانده: %s دانلود از %s",
		PlansTitle:   "⭐ اشتراک",
		PlanLine:     "%s — ماهانه %s\nسهمیه روزانه: %s دانلود، بدون تبلیغ",
		ConfirmBuy:   "خرید اشتراک %s برای %d ماه\nمبلغ: %s\nاز کیف پول شما کسر می‌شود. تأیید می‌کنید؟",
		Receipt:      "✅ اشتراک %s فعال شد.\nاعتبار تا: %s\nرسید: %s",
		Terms: "📜 قوانین استفاده\n\n" +
			"• فقط محتوای عمومی دانلود می‌شود؛ محتوای خصوصی و استوری پشتیبانی نمی‌شود.\n" +
			"• فایل متعلق به صاحب آن است؛ بازنشر و استفاده تجاری مسئولیت شماست.\n" +
			"• این ربات وابسته به اینستاگرام نیست و اینستاگرام این استفاده را تأیید نکرده است.\n" +
			"• صاحب محتوا می‌تواند با دکمه «گزارش» زیر فایل، حذف آن را درخواست کند.",
		HistoryTitle:  "🕘 دانلودهای اخیر",
		HistoryEmpty:  "هنوز دانلودی ندارید.\nاولین لینک را بفرستید 👇",
		SettingsTitle: "⚙️ تنظیمات",
		LanguageSet:   "زبان روی فارسی تنظیم شد ✅",
		ReportThanks:  "گزارش شما ثبت شد و بررسی می‌شود. ممنون 🙏",
		StaleMenu:     "این منو قدیمی است و دکمه‌اش دیگر کار نمی‌کند. از دکمه خانه در پیام تازه ادامه بده.",
		Working:       "در حال انجام…",

		ErrNotInstagram: "⛔ این لینک اینستاگرام نیست.\nلینک ریلز یا پست اینستاگرام را بفرستید.",
		ErrPrivate:      "⛔ این محتوا خصوصی است و قابل دانلود نیست.",
		ErrNotFound:     "⛔ این پست پیدا نشد؛ شاید حذف شده باشد.",
		ErrQuota:        "⛔ سهمیه امروزتان تمام شده است.\nبا اشتراک، سهمیه روزانه‌تان بیشتر می‌شود.",
		ErrQueueFull:    "⚠️ صف شلوغ است. کمی بعد دوباره بفرستید.",
		ErrBusy:         "⚠️ دانلود قبلی هنوز در حال انجام است؛ صبر کنید تا تمام شود.",
		ErrRateLimit:    "⚠️ کمی آهسته‌تر؛ چند لحظه بعد دوباره تلاش کنید.",
		ErrBlocked:      "⛔ این محتوا به درخواست صاحب آن حذف شده و قابل دانلود نیست.",
		ErrJoinFirst:    "برای ادامه، اول در کانال‌های زیر عضو شوید؛ بعد «بررسی عضویت» را بزنید.",
		ErrPayFailed:    "⛔ پرداخت انجام نشد و مبلغی کسر نشد.\nموجودی کیف پول را بررسی و دوباره تلاش کنید.",
		ErrGeneric:      "⚠️ خطای موقت پیش آمد و سهمیه‌ای کسر نشد.\nدوباره تلاش کنید.",
		ErrTooLarge:     "⛔ حجم این فایل از سقف مجاز بیشتر است.",

		BtnDownload: "⬇️ دانلود",
		BtnQuota:    "📊 سهمیه من",
		BtnPlans:    "⭐ اشتراک",
		BtnHistory:  "🕘 تاریخچه",
		BtnTerms:    "📜 قوانین",
		BtnLanguage: "🌐 زبان / Language",
		BtnBack:     "↩️ بازگشت",
		BtnHome:     "🏠 خانه",
		BtnCancel:   "✖️ لغو",
		BtnRetry:    "🔄 تلاش مجدد",
		BtnConfirm:  "✅ تأیید پرداخت",
		BtnReport:   "⚠️ گزارش",
		BtnPrev:     "▶️ قبلی",
		BtnNext:     "بعدی ◀️",
		BtnBuyPro:   "خرید Pro",
		BtnBuyVIP:   "خرید VIP",
		BtnJoin:     "عضویت در کانال",
		BtnCheck:    "✅ بررسی عضویت",
		WalletTitle: "💳 شارژ کیف پول",
		WalletBody:  "اشتراک از کیف پول پلتفرم کم می‌شود، نه با پرداخت مستقیم در این ربات.\nبرای شارژ، در پلتفرم وارد بخش کیف پول شو؛ آنجا کارت‌به‌کارت برای خرید TON انجام می‌شود و موجودی کیف پولت بالا می‌رود. بعد به همین ربات برگرد و اشتراک را بخر.\nاگر موجودی کافی نباشد، پرداخت انجام نمی‌شود و مبلغی کم نمی‌شود.",
		BtnWallet:   "💳 شارژ کیف پول",
		QuotaNote:   "هر دانلود تازه 1 سهمیه کم می‌کند؛ فایل آماده (از قبل دانلودشده) نیم سهمیه، برای همین ممکن است عدد اعشاری مثل 2.5 ببینی.",
		MonthWord:   "ماه",
	},
	EN: {
		Welcome:      "⬇️ Downloader",
		WelcomeSub:   "Send an Instagram reel or post link and get the file right here.",
		SendLinkHint: "Send your link now 👇",
		Queued:       "⏳ You're in the queue…\nPosition: %d",
		Processing:   "⏳ Preparing your file…",
		Delivered:    "✅ Done",
		SourceLine:   "Source: @%s\n%s",
		QuotaTitle:   "📊 Today's quota",
		QuotaLine:    "Plan: %s\nLeft: %s of %s downloads",
		PlansTitle:   "⭐ Subscription",
		PlanLine:     "%s — %s/month\nDaily quota: %s downloads, no ads",
		ConfirmBuy:   "Buy %s for %d month(s)\nAmount: %s\nIt will be charged to your wallet. Confirm?",
		Receipt:      "✅ %s is active.\nValid until: %s\nReceipt: %s",
		Terms: "📜 Terms of use\n\n" +
			"• Only public content is downloaded; private content and stories are not supported.\n" +
			"• Files belong to their owners; republishing and commercial use are your responsibility.\n" +
			"• This bot is not affiliated with Instagram, and Instagram has not approved this use.\n" +
			"• Content owners can request removal with the Report button under a file.",
		HistoryTitle:  "🕘 Recent downloads",
		HistoryEmpty:  "No downloads yet.\nSend your first link 👇",
		SettingsTitle: "⚙️ Settings",
		LanguageSet:   "Language set to English ✅",
		ReportThanks:  "Your report was recorded and will be reviewed. Thank you 🙏",
		StaleMenu:     "This menu is outdated and its buttons no longer work. Continue with Home in the new message.",
		Working:       "Working…",

		ErrNotInstagram: "⛔ That is not an Instagram link.\nSend a reel or post link.",
		ErrPrivate:      "⛔ This content is private and cannot be downloaded.",
		ErrNotFound:     "⛔ Post not found; it may have been deleted.",
		ErrQuota:        "⛔ Today's quota is used up.\nA subscription raises your daily quota.",
		ErrQueueFull:    "⚠️ The queue is busy. Please try again shortly.",
		ErrBusy:         "⚠️ Your previous download is still running; please wait.",
		ErrRateLimit:    "⚠️ Slow down a little; try again in a few moments.",
		ErrBlocked:      "⛔ This content was removed at the owner's request.",
		ErrJoinFirst:    "To continue, join the channels below, then tap “Check membership”.",
		ErrPayFailed:    "⛔ Payment failed and nothing was charged.\nCheck your wallet balance and try again.",
		ErrGeneric:      "⚠️ Temporary error; no quota was used.\nPlease try again.",
		ErrTooLarge:     "⛔ This file is larger than the allowed limit.",

		BtnDownload: "⬇️ Download",
		BtnQuota:    "📊 My quota",
		BtnPlans:    "⭐ Subscription",
		BtnHistory:  "🕘 History",
		BtnTerms:    "📜 Terms",
		BtnLanguage: "🌐 Language / زبان",
		BtnBack:     "⬅️ Back",
		BtnHome:     "🏠 Home",
		BtnCancel:   "✖️ Cancel",
		BtnRetry:    "🔄 Retry",
		BtnConfirm:  "✅ Confirm payment",
		BtnReport:   "⚠️ Report",
		BtnPrev:     "◀️ Prev",
		BtnNext:     "Next ▶️",
		BtnBuyPro:   "Buy Pro",
		BtnBuyVIP:   "Buy VIP",
		BtnJoin:     "Join channel",
		BtnCheck:    "✅ Check membership",
		WalletTitle: "💳 Top up wallet",
		WalletBody:  "Subscriptions are charged to your platform wallet, not paid directly in this bot.\nTo top up, open the wallet section in the platform; there you buy TON (card-to-card where supported) and your wallet balance rises. Then come back here and buy the subscription.\nIf the balance is not enough, payment does not go through and nothing is charged.",
		BtnWallet:   "💳 Top up wallet",
		QuotaNote:   "Each fresh download uses 1 quota; an already-prepared file uses half, which is why you may see a number like 2.5.",
		MonthWord:   "month(s)",
	},
}

// T returns the string for lang/key, formatted with args. Missing keys fall
// back to English, then to the key name (tests assert this never happens).
func T(lang Lang, key Key, args ...any) string {
	s, ok := texts[lang][key]
	if !ok || s == "" {
		s = texts[EN][key]
	}
	if s == "" {
		return string(key)
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// Keys lists every declared key, for the completeness test.
func Keys() []Key {
	return []Key{
		Welcome, WelcomeSub, SendLinkHint, Queued, Processing, Delivered,
		SourceLine, QuotaTitle, QuotaLine, PlansTitle, PlanLine, ConfirmBuy,
		Receipt, Terms, HistoryTitle, HistoryEmpty, SettingsTitle,
		LanguageSet, ReportThanks, StaleMenu, Working,
		ErrNotInstagram, ErrPrivate, ErrNotFound, ErrQuota, ErrQueueFull,
		ErrBusy, ErrRateLimit, ErrBlocked, ErrJoinFirst, ErrPayFailed,
		ErrGeneric, ErrTooLarge,
		BtnDownload, BtnQuota, BtnPlans, BtnHistory, BtnTerms, BtnLanguage,
		BtnBack, BtnHome, BtnCancel, BtnRetry, BtnConfirm, BtnReport,
		BtnPrev, BtnNext, BtnBuyPro, BtnBuyVIP, BtnJoin, BtnCheck, WalletTitle, WalletBody, BtnWallet, QuotaNote, MonthWord,
	}
}

// Has reports whether lang has a non-empty string for key.
func Has(lang Lang, key Key) bool { return texts[lang][key] != "" }

// Dir is the panel text direction for the language.
func Dir(lang Lang) string {
	if lang == FA {
		return "rtl"
	}
	return "ltr"
}
