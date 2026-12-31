// Package i18n is the fa/en message catalogue of the bot.
//
// In production this maps onto kit/lang (same keys, same two complete
// languages); it is kept dependency-free here so the product builds and
// tests offline. A completeness test holds both languages to every key:
// neither language is a second-class translation of the other.
package i18n

import "fmt"

// Lang is a supported language code.
type Lang string

const (
	FA Lang = "fa"
	EN Lang = "en"
)

// Normalize maps any input to a supported language, defaulting to fa
// (the platform default) for unknown values.
func Normalize(s string) Lang {
	if s == "en" {
		return EN
	}
	return FA
}

// Dir returns the text direction for panel rendering.
func (l Lang) Dir() string {
	if l == EN {
		return "ltr"
	}
	return "rtl"
}

var catalogue = map[Lang]map[string]string{
	FA: {
		"welcome_title":    "🤖 دستیار هوشمند",
		"welcome_body":     "سؤالت رو بپرس یا یکی از حالت‌ها رو انتخاب کن.\nاعتبار هر حالت جدا حساب می‌شه و قبل از پاسخ کم می‌شه؛ اگه پاسخ نرسه، اعتبار برمی‌گرده.",
		"menu_ask":         "💬 پرسش از هوش مصنوعی",
		"menu_balance":     "🎟 اعتبار من",
		"menu_history":     "🧾 مصرف اخیر",
		"menu_help":        "❓ راهنما",
		"menu_lang":        "🌐 زبان",
		"back":             "↩️ بازگشت",
		"home":             "🏠 خانه",
		"cancel":           "✖️ لغو",
		"retry":            "🔄 تلاش مجدد",
		"new_chat":         "🆕 مکالمه جدید",
		"report":           "🚩 گزارش پاسخ",
		"prev":             "▶️ قبلی",
		"next":             "بعدی ◀️",
		"tier_chat_light":  "💬 چت سبک",
		"tier_chat_pro":    "✨ چت حرفه‌ای",
		"tier_image":       "🎨 ساخت عکس",
		"choose_tier":      "حالت رو انتخاب کن، بعد سؤالت رو بفرست. هر پاسخ 1 اعتبار از همان حالت کم می‌کند:",
		"balance_title":    "🎟 اعتبار تو",
		"balance_line":     "%s: %d اعتبار",
		"daily_free_left":  "سهمیه رایگان امروز: %d درخواست",
		"thinking":         "⏳ در حال آماده‌کردن پاسخ…",
		"answer_footer":    "\n\n— اعتبار باقی‌مانده‌ی %s: %d",
		"cached_note":      "（پاسخ آماده‌ی پرسش قبلی خودت؛ اعتباری کم نشد）",
		"no_credit_title":  "⚠️ اعتبار این حالت تمام شده",
		"no_credit_body":   "برای ادامه، فردا سهمیه رایگان تازه می‌گیری یا با دکمه‌ی «خرید / گرفتن اعتبار» از صاحب ربات اعتبار بگیر.",
		"daily_cap_title":  "⚠️ سقف امروز کامل شد",
		"daily_cap_body":   "امروز به سقف درخواست رسیدی؛ فردا دوباره در خدمتم.",
		"cost_cap_title":   "⚠️ ظرفیت امروز ربات کامل شد",
		"cost_cap_body":    "سقف مصرف روزانه‌ی ربات پر شده؛ کمی بعد یا فردا دوباره تلاش کن.",
		"rate_limited":     "کمی آهسته‌تر 🙂 چند ثانیه صبر کن و دوباره بفرست.",
		"busy_title":       "⏳ الان شلوغه",
		"busy_body":        "درخواستت انجام نشد و اعتباری کم نشد. دوباره تلاش کن.",
		"provider_error":   "⛔ پاسخ آماده نشد و اعتباری از تو کم نشد. دوباره تلاش کن.",
		"content_blocked":  "⛔ این درخواست رو نمی‌تونم انجام بدم و اعتباری هم کم نشد.",
		"input_too_long":   "⚠️ متن خیلی بلنده؛ کوتاه‌ترش کن و دوباره بفرست.",
		"tier_unavailable": "⚠️ این حالت فعلاً در دسترس نیست؛ حالت دیگه‌ای رو انتخاب کن.",
		"stale_menu":       "این منو قدیمی شده؛ از خانه ادامه بده.",
		"help_title":       "❓ راهنما",
		"help_body":        "• هر پاسخ، یک اعتبار از همان حالت کم می‌کنه.\n• اگه پاسخ نرسه یا خطا بشه، اعتبار خودکار برمی‌گرده.\n• «مکالمه جدید» حافظه‌ی گفت‌وگو رو پاک می‌کنه.\n• خروجی هوش مصنوعی ممکنه اشتباه باشه؛ برای تصمیم‌های مهم خودت بررسی کن.",
		"history_title":    "🧾 مصرف اخیر",
		"history_empty":    "هنوز مصرفی ثبت نشده. اولین سؤالت رو بپرس 🙂",
		"history_line":     "%s — %s",
		"status_settled":   "انجام شد",
		"status_refunded":  "برگشت خورد",
		"lang_title":       "🌐 زبان رو انتخاب کن:",
		"lang_fa":          "🇮🇷 فارسی",
		"lang_en":          "🇬🇧 English",
		"lang_changed":     "زبان فارسی شد ✅",
		"new_chat_done":    "مکالمه‌ی تازه شروع شد ✅ سؤالت رو بفرست.",
		"new_chat_confirm": "🆕 مکالمه‌ی جدید شروع کنم؟\nحافظه‌ی گفت‌وگوی این حالت پاک می‌شه و ربات دیگه سؤال‌های قبلی این گفت‌وگو رو یادش نمی‌مونه. پاسخ‌های قبلی توی چت می‌مونن و پاک نمی‌شن.",
		"new_chat_yes":     "✅ بله، حافظه پاک شود",
		"retry_confirm":    "🔄 تلاش مجدد برای همان سؤال قبلی، 1 اعتبار از حالت «%s» کم می‌کند.\nاگر پاسخ نرسد، اعتبار برمی‌گردد. ادامه بدهم؟",
		"retry_yes":        "✅ بله، 1 اعتبار کم شود",
		"menu_buy":         "🛒 خرید / گرفتن اعتبار",
		"buy_title":        "🛒 خرید / گرفتن اعتبار",
		"buy_body":         "هر پاسخ 1 اعتبار از همان حالت کم می‌کند و اعتبار هر حالت جداست.\nسهمیه‌ی رایگان هر روز تازه می‌شود.\nبرای اعتبار بیشتر، از صاحب همین ربات اعتبار بخر یا بگیر؛ دکمه‌ی زیر درخواستت را برای صاحب ربات می‌فرستد. با زدن آن هیچ پولی از تو کم نمی‌شود و اعتباری هم خودکار اضافه نمی‌شود؛ صاحب ربات بعد از هماهنگی با تو اعتبار را اضافه می‌کند.",
		"buy_request":      "📩 درخواست اعتبار از صاحب ربات",
		"buy_sent":         "درخواستت برای صاحب ربات فرستاده شد ✅\nهنوز اعتباری اضافه نشده و پولی هم کم نشده است. وقتی صاحب ربات اعتبار را اضافه کند، همین‌جا می‌توانی ادامه بدهی.",
		"buy_already":      "درخواستت قبلاً برای صاحب ربات فرستاده شده و هنوز در انتظار است؛ لازم نیست دوباره بفرستی.",
		"buy_owner_note":   "📩 درخواست اعتبار تازه\nکاربر: %d\nحالت: %s\nبرای افزودن اعتبار، از پنل ربات به این کاربر اعتبار بده.",
		"report_done":      "گزارشت ثبت شد، ممنون 🙏 بررسی می‌کنیم.",
		"cancelled":        "لغو شد.",
		"processing":       "در حال انجام…",
		"owner_only":       "این بخش فقط برای صاحب رباته.",
		"free_plan_note":   "پلن رایگان فعاله.",
		"page_of":          "صفحه %d از %d",
		"credit_word":      "اعتبار",
		"tier_chosen":      "%s انتخاب شد ✅\nحالا سؤالت رو بفرست؛ هر پاسخ 1 اعتبار از همین حالت کم می‌کند.",
		"send_text_hint":   "سؤالت رو به صورت متن بفرست 🙂 ویس و عکس در این ربات خوانده نمی‌شود.",
		"private_only":     "این ربات را در چت خصوصی خودش استفاده کن تا اعتبارت در گروه دیده نشود.",
	},
	EN: {
		"welcome_title":    "🤖 AI Assistant",
		"welcome_body":     "Ask a question or pick a mode.\nEach mode has its own credit, charged before the answer; if no answer arrives, the credit comes back.",
		"menu_ask":         "💬 Ask the AI",
		"menu_balance":     "🎟 My credit",
		"menu_history":     "🧾 Recent usage",
		"menu_help":        "❓ Help",
		"menu_lang":        "🌐 Language",
		"back":             "⬅️ Back",
		"home":             "🏠 Home",
		"cancel":           "✖️ Cancel",
		"retry":            "🔄 Try again",
		"new_chat":         "🆕 New chat",
		"report":           "🚩 Report answer",
		"prev":             "◀️ Prev",
		"next":             "Next ▶️",
		"tier_chat_light":  "💬 Light chat",
		"tier_chat_pro":    "✨ Pro chat",
		"tier_image":       "🎨 Image",
		"choose_tier":      "Pick a mode, then send your question. Each answer uses 1 credit of that mode:",
		"balance_title":    "🎟 Your credit",
		"balance_line":     "%s: %d credits",
		"daily_free_left":  "Free quota left today: %d requests",
		"thinking":         "⏳ Preparing your answer…",
		"answer_footer":    "\n\n— %s credit left: %d",
		"cached_note":      "(your earlier answer, reused — no credit charged)",
		"no_credit_title":  "⚠️ Out of credit for this mode",
		"no_credit_body":   "Your free quota refreshes tomorrow, or use the “Buy / get credit” button to get credit from the bot owner.",
		"daily_cap_title":  "⚠️ Daily limit reached",
		"daily_cap_body":   "You have reached today's request limit; come back tomorrow.",
		"cost_cap_title":   "⚠️ This bot is at today's capacity",
		"cost_cap_body":    "The bot's daily usage cap is full; try again later or tomorrow.",
		"rate_limited":     "A little slower 🙂 wait a few seconds and send again.",
		"busy_title":       "⏳ Busy right now",
		"busy_body":        "Your request did not run and no credit was charged. Try again.",
		"provider_error":   "⛔ The answer could not be prepared and no credit was charged. Try again.",
		"content_blocked":  "⛔ I can't do that request, and no credit was charged.",
		"input_too_long":   "⚠️ That text is too long; shorten it and send again.",
		"tier_unavailable": "⚠️ This mode is unavailable right now; pick another one.",
		"stale_menu":       "This menu is old; continue from Home.",
		"help_title":       "❓ Help",
		"help_body":        "• Each answer uses one credit of that mode.\n• If an answer fails, the credit returns automatically.\n• “New chat” clears the conversation memory.\n• AI output can be wrong; check important decisions yourself.",
		"history_title":    "🧾 Recent usage",
		"history_empty":    "No usage yet. Ask your first question 🙂",
		"history_line":     "%s — %s",
		"status_settled":   "done",
		"status_refunded":  "refunded",
		"lang_title":       "🌐 Choose your language:",
		"lang_fa":          "🇮🇷 فارسی",
		"lang_en":          "🇬🇧 English",
		"lang_changed":     "Language set to English ✅",
		"new_chat_done":    "Fresh chat started ✅ Send your question.",
		"new_chat_confirm": "🆕 Start a new chat?\nThe conversation memory for this mode will be cleared and the bot will no longer remember earlier questions in this chat. Earlier answers stay in the chat and are not deleted.",
		"new_chat_yes":     "✅ Yes, clear the memory",
		"retry_confirm":    "🔄 Retrying the same earlier question uses 1 credit of “%s”.\nIf no answer arrives, the credit comes back. Continue?",
		"retry_yes":        "✅ Yes, use 1 credit",
		"menu_buy":         "🛒 Buy / get credit",
		"buy_title":        "🛒 Buy / get credit",
		"buy_body":         "Each answer uses 1 credit of that mode, and each mode has its own credit.\nThe free quota refreshes every day.\nFor more credit, buy or get it from this bot's owner; the button below sends your request to the owner. Tapping it charges you nothing and adds no credit automatically; the owner adds credit after arranging it with you.",
		"buy_request":      "📩 Request credit from the owner",
		"buy_sent":         "Your request was sent to the bot owner ✅\nNo credit has been added yet and nothing was charged. Once the owner adds credit, you can continue here.",
		"buy_already":      "Your request was already sent to the bot owner and is still pending; no need to send it again.",
		"buy_owner_note":   "📩 New credit request\nUser: %d\nMode: %s\nTo add credit, grant it to this user from the bot panel.",
		"report_done":      "Report saved, thank you 🙏 We will review it.",
		"cancelled":        "Cancelled.",
		"processing":       "Working…",
		"owner_only":       "This section is for the bot owner only.",
		"free_plan_note":   "Free plan is active.",
		"page_of":          "Page %d of %d",
		"credit_word":      "credit",
		"tier_chosen":      "%s selected ✅\nNow send your question; each answer uses 1 credit of this mode.",
		"send_text_hint":   "Send your question as text 🙂 voice and photos are not read in this bot.",
		"private_only":     "Use this bot in its private chat so your credit is not shown in a group.",
	},
}

// T returns the message for key in lang, formatted with args.
// Unknown keys return the key itself so a missing string is visible in
// tests instead of silently blank.
func T(lang Lang, key string, args ...any) string {
	msg, ok := catalogue[lang][key]
	if !ok {
		msg, ok = catalogue[EN][key]
		if !ok {
			return key
		}
	}
	if len(args) == 0 {
		return msg
	}
	return fmt.Sprintf(msg, args...)
}

// Keys returns every catalogue key of a language (for completeness tests).
func Keys(lang Lang) map[string]bool {
	out := make(map[string]bool, len(catalogue[lang]))
	for k := range catalogue[lang] {
		out[k] = true
	}
	return out
}

// TierName is the localized display name of a tier.
func TierName(lang Lang, tier string) string {
	switch tier {
	case "chat_light", "chat_pro", "image":
		return T(lang, "tier_"+tier)
	}
	return "—"
}
