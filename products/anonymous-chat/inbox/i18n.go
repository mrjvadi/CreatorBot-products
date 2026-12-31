package inbox

import "fmt"

// Built-in fa/en catalogue for every user-facing string of the feature.
// The host product may overlay owner-edited texts (kit/bottext) for the
// welcome and auto-reply; button and system texts stay from here so both
// languages stay complete and equal (UX standard §4, §9).
var catalogue = map[string]map[string]string{
	"fa": {
		"inbox.title":               "✉️ صندوق پیام ناشناس",
		"inbox.welcome":             "پیامت را همین‌جا بنویس؛ بدون اسم، آیدی و عکس پروفایل به صاحب صندوق می‌رسد و او نمی‌داند تو کی هستی.\nقدم اول: «نوشتن پیام ناشناس» را بزن.",
		"inbox.rules":               "قواعد ساده است: فقط متن بفرست. لینک، آیدی، شماره، ایمیل و فایل ممنوع است تا ناشناسی‌ات حفظ شود؛ پیام دارای آن‌ها ارسال نمی‌شود.",
		"inbox.write":               "پیامت را بنویس و بفرست؛ قبل از ارسال پیش‌نمایشش را می‌بینی و خودت تأیید می‌کنی:",
		"inbox.preview":             "پیش‌نمایش پیام تو:\n\n%s\n\nهمین متن ناشناس ارسال شود؟ اگر نه، لغو کن و دوباره بنویس.",
		"inbox.sent":                "✅ پیامت ناشناس به صاحب صندوق رسید.\nاگر پاسخ بدهد، پاسخش همین‌جا در چت می‌آید؛ زمان پاسخ دست اوست و ممکن است طول بکشد. لازم نیست دوباره بفرستی.",
		"inbox.autoreply":           "پیامت رسید؛ ممنون که نوشتی. 🌿\nاگر پاسخ بدهم، همین‌جا می‌بینی.",
		"inbox.unavailable":         "این صندوق در دسترس نیست و پیامی ارسال نشد.",
		"inbox.quota":               "صندوق این ماه پر شده است؛ پیامت ارسال نشد. بعداً دوباره سر بزن.",
		"inbox.rate":                "⏳ کمی آهسته‌تر؛ چند لحظه دیگر دوباره بفرست.",
		"inbox.duplicate":           "این پیام را تازه فرستادی؛ دوباره ارسال نشد.",
		"inbox.filtered":            "پیام ارسال نشد؛ لینک، آیدی، شماره، ایمیل یا واژه ممنوع دارد. آن بخش را حذف کن و دوباره بفرست تا ناشناس بمانی.",
		"inbox.toolong":             "پیام خیلی بلند است و ارسال نشد؛ کوتاه‌ترش کن و دوباره بفرست.",
		"inbox.media":               "فقط متن می‌شود فرستاد؛ عکس و فایل ناشناسی‌ات را لو می‌دهد. حرفت را بنویس.",
		"inbox.forward":             "پیام فورواردی پذیرفته نمی‌شود، چون مبدأش را لو می‌دهد؛ خودت بنویسش.",
		"inbox.new_msg":             "✉️ پیام ناشناس تازه · #%s\n\n%s",
		"inbox.owner_reply":         "💬 پاسخ صاحب صندوق · #%s\n\n%s",
		"inbox.reply_preview":       "پیش‌نمایش پاسخ تو به گفت‌وگوی #%s:\n\n%s\n\nهمین متن ناشناس ارسال شود؟",
		"btn.send_reply":            "✅ ارسال پاسخ",
		"inbox.reply_prompt":        "پاسخت را بنویس؛ ناشناس به فرستنده می‌رسد و او تو را نمی‌شناسد. قبل از ارسال پیش‌نمایش می‌بینی:",
		"inbox.continue_prompt":     "ادامه پیامت را بنویس؛ ناشناس در همان گفت‌وگو می‌رسد:",
		"inbox.reply_sent":          "✅ پاسخ ناشناس ارسال شد.",
		"inbox.closed":              "این گفت‌وگو بسته شد؛ دیگر در آن پیام تازه‌ای نمی‌آید.",
		"inbox.close_confirm":       "این گفت‌وگو بسته شود؟ دیگر نه تو و نه طرف مقابل نمی‌توانید در آن پیام بدهید.",
		"inbox.cancelled":           "لغو شد؛ پیام ناشناس سر جایش ماند و چیزی ارسال نشد.",
		"inbox.thread_open":         "✉️ گفت‌وگو #%s · %s\nپیام فرستنده: %d · پاسخ شما: %d\n\nمتن پیام در پیام اصلی همین گفت‌وگو در تاریخچه چت است؛ از دکمه‌های زیر اقدام کن.",
		"state.open":                "باز",
		"state.closed":              "بسته",
		"state.blocked":             "بلاک‌شده",
		"btn.close_confirm":         "بله، این گفت‌وگو را ببند",
		"btn.open_thread":           "✉️ باز کردن #%s",
		"inbox.block_confirm":       "فرستنده این گفت‌وگو بلاک شود؟ دیگر پیام ناشناسش به صندوقت نمی‌رسد و از بلاک‌شدن هم خبردار نمی‌شود.",
		"inbox.block_owner_confirm": "صاحب صندوق بلاک شود؟ دیگر پاسخ‌هایش به تو نمی‌رسد و از بلاک‌شدن خبردار نمی‌شود.",
		"inbox.blocked_done":        "⛔ بلاک شد؛ دیگر پیامی از این گفت‌وگو نمی‌گیری.",
		"inbox.delete_confirm":      "این گفت‌وگو حذف شود؟ این کار برگشت‌پذیر نیست.",
		"inbox.deleted_done":        "🗑 گفت‌وگو حذف شد.",
		"inbox.report_title":        "دلیل گزارش چیست؟ یک دسته را انتخاب کن؛ هویت فرستنده برای تو آشکار نمی‌شود:",
		"inbox.report_done":         "✅ گزارش ثبت شد؛ ممنون که خبر دادی. برای بررسی نگه داشته می‌شود.",
		"inbox.ads_line":            "\n\n— صندوق ناشناس، قابلیت ربات‌های پلتفرم",
		"inbox.list_title":          "✉️ صندوق پیام ناشناس تو\nگفت‌وگوهای باز: %d\nروی هر گفت‌وگو بزن تا بازش کنی:",
		"inbox.list_empty":          "هنوز پیام ناشناسی نرسیده است. لینک صندوق را در بیو یا پست پین‌شده کانالت بگذار تا شروع شود.",
		"inbox.link_ready":          "🔗 لینک صندوق پیام ناشناس تو:\n%s\n\nدر بیو یا پست پین‌شده کانالت بگذارش. تا %s معتبر است؛ هر وقت خواستی از پنل عوضش کن تا لینک قبلی باطل شود.",
		"inbox.stale_menu":          "این منو قدیمی است و دیگر کار نمی‌کند؛ از اول شروع کن. چیزی ارسال یا حذف نشد.",
		"btn.compose":               "✍️ نوشتن پیام ناشناس",
		"btn.send":                  "✅ ارسال ناشناس",
		"btn.cancel":                "✖️ لغو",
		"btn.back":                  "↩️ بازگشت",
		"btn.home":                  "🏠 منوی اصلی",
		"btn.reply":                 "💬 پاسخ ناشناس بده",
		"btn.continue":              "✍️ ادامه همین گفت‌وگو",
		"btn.block":                 "⛔ بلاک این فرستنده",
		"btn.block_confirm":         "⛔ بله، بلاک کن",
		"btn.delete":                "🗑 حذف",
		"btn.delete_confirm":        "🗑 بله، حذف کن",
		"btn.report":                "🚩 گزارش این پیام",
		"btn.close":                 "بستن این گفت‌وگو",
		"btn.prev":                  "▶️ قبلی",
		"btn.next":                  "بعدی ◀️",
		"btn.retry":                 "🔄 تلاش دوباره",
		"report.abuse":              "آزار یا تهدید",
		"report.sexual":             "محتوای جنسی",
		"report.spam":               "اسپم یا تبلیغ",
		"report.scam":               "کلاهبرداری",
		"report.minor":              "احتمال کم‌سن‌بودن",
		"report.doxxing":            "افشای اطلاعات شخصی",
		"report.other":              "دلیل دیگر",
	},
	"en": {
		"inbox.title":               "✉️ Anonymous inbox",
		"inbox.welcome":             "Write your message here; it reaches the inbox owner with no name, ID or profile photo, and they will not know who you are.\nFirst step: tap “Write an anonymous message”.",
		"inbox.rules":               "Simple rules: text only. Links, usernames, phone numbers, emails and files are not allowed so you stay anonymous; messages containing them are not sent.",
		"inbox.write":               "Write and send your message; you will see a preview and confirm before it goes:",
		"inbox.preview":             "Your message preview:\n\n%s\n\nSend exactly this, anonymously? If not, cancel and rewrite.",
		"inbox.sent":                "✅ Your message reached the inbox owner anonymously.\nIf they reply, it arrives here in chat; timing is up to them and may take a while. No need to send again.",
		"inbox.autoreply":           "Your message arrived; thanks for writing. 🌿\nIf I reply, you will see it here.",
		"inbox.unavailable":         "This inbox is unavailable and no message was sent.",
		"inbox.quota":               "This inbox is full for this month; your message was not sent. Please try again later.",
		"inbox.rate":                "⏳ A little slower, please; try again in a moment.",
		"inbox.duplicate":           "You just sent that message; it was not sent again.",
		"inbox.filtered":            "Not sent: it contains a link, username, number, email or a blocked word. Remove that part and resend to stay anonymous.",
		"inbox.toolong":             "That message is too long and was not sent; shorten it and resend.",
		"inbox.media":               "Text only, please; photos and files would give you away. Write it in words.",
		"inbox.forward":             "Forwarded messages are not accepted because they reveal the source; please write it yourself.",
		"inbox.new_msg":             "✉️ New anonymous message · #%s\n\n%s",
		"inbox.owner_reply":         "💬 Reply from the inbox owner · #%s\n\n%s",
		"inbox.reply_preview":       "Preview of your reply to conversation #%s:\n\n%s\n\nSend exactly this, anonymously?",
		"btn.send_reply":            "✅ Send reply",
		"inbox.reply_prompt":        "Write your reply; it reaches the sender anonymously. You will see a preview before sending:",
		"inbox.continue_prompt":     "Write the rest of your message; it arrives anonymously in the same conversation:",
		"inbox.reply_sent":          "✅ Anonymous reply sent.",
		"inbox.closed":              "This conversation is closed; no new messages will arrive in it.",
		"inbox.close_confirm":       "Close this conversation? Neither side will be able to message in it anymore.",
		"inbox.cancelled":           "Cancelled; the anonymous message stayed where it was and nothing was sent.",
		"inbox.thread_open":         "✉️ Conversation #%s · %s\nSender messages: %d · Your replies: %d\n\nThe message text stays in the original message in your chat history; act with the buttons below.",
		"state.open":                "open",
		"state.closed":              "closed",
		"state.blocked":             "blocked",
		"btn.close_confirm":         "Yes, close this conversation",
		"btn.open_thread":           "✉️ Open #%s",
		"inbox.block_confirm":       "Block this sender? Their anonymous messages will no longer reach your inbox, and they will not be told.",
		"inbox.block_owner_confirm": "Block the inbox owner? Their replies will no longer reach you, and they will not be told.",
		"inbox.blocked_done":        "⛔ Blocked; you will receive nothing more from this conversation.",
		"inbox.delete_confirm":      "Delete this conversation? This cannot be undone.",
		"inbox.deleted_done":        "🗑 Conversation deleted.",
		"inbox.report_title":        "What is the reason for this report? Pick a category; the sender's identity is not revealed to you:",
		"inbox.report_done":         "✅ Report recorded; thanks for letting us know. It is kept for review.",
		"inbox.ads_line":            "\n\n— Anonymous inbox, a platform bot feature",
		"inbox.list_title":          "✉️ Your anonymous inbox\nOpen conversations: %d\nTap a conversation to open it:",
		"inbox.list_empty":          "No anonymous messages yet. Put your inbox link in your channel bio or a pinned post to get started.",
		"inbox.link_ready":          "🔗 Your anonymous inbox link:\n%s\n\nPut it in your channel bio or a pinned post. Valid until %s; rotate it from the panel anytime to revoke the old link.",
		"inbox.stale_menu":          "This menu is old and no longer works; please start again. Nothing was sent or deleted.",
		"btn.compose":               "✍️ Write an anonymous message",
		"btn.send":                  "✅ Send anonymously",
		"btn.cancel":                "✖️ Cancel",
		"btn.back":                  "↩️ Back",
		"btn.home":                  "🏠 Main menu",
		"btn.reply":                 "💬 Reply anonymously",
		"btn.continue":              "✍️ Continue this conversation",
		"btn.block":                 "⛔ Block this sender",
		"btn.block_confirm":         "⛔ Yes, block",
		"btn.delete":                "🗑 Delete",
		"btn.delete_confirm":        "🗑 Yes, delete",
		"btn.report":                "🚩 Report this message",
		"btn.close":                 "Close this conversation",
		"btn.prev":                  "◀️ Previous",
		"btn.next":                  "Next ▶️",
		"btn.retry":                 "🔄 Retry",
		"report.abuse":              "Harassment or threat",
		"report.sexual":             "Sexual content",
		"report.spam":               "Spam or ads",
		"report.scam":               "Scam",
		"report.minor":              "Possibly under-age",
		"report.doxxing":            "Personal data disclosed",
		"report.other":              "Other reason",
	},
}

// NormalizeLang maps any input to a supported language; fa is the default.
func NormalizeLang(lang string) string {
	if lang == "en" {
		return "en"
	}
	return "fa"
}

// Dir returns the text direction for panel rendering.
func Dir(lang string) string {
	if NormalizeLang(lang) == "en" {
		return "ltr"
	}
	return "rtl"
}

// T renders a catalogue string. Unknown keys render as the key itself so a
// missing translation is visible in tests, never a blank message to a user.
func T(lang, key string, args ...any) string {
	lang = NormalizeLang(lang)
	s, ok := catalogue[lang][key]
	if !ok {
		s, ok = catalogue["fa"][key]
		if !ok {
			return key
		}
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// CatalogueKeys exposes the key set for completeness tests.
func CatalogueKeys(lang string) []string {
	keys := make([]string, 0, len(catalogue[NormalizeLang(lang)]))
	for k := range catalogue[NormalizeLang(lang)] {
		keys = append(keys, k)
	}
	return keys
}
