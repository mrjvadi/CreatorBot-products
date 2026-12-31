// Package i18n holds every user-facing string in fa and en. No hard-coded
// single-language text may reach the user; a test enforces key parity.
package i18n

import "fmt"

// Lang is a supported UI language.
type Lang string

const (
	FA Lang = "fa"
	EN Lang = "en"
)

// Normalise maps any input to a supported language (default fa).
func Normalise(s string) Lang {
	if s == "en" {
		return EN
	}
	return FA
}

// Dir returns the text direction for the panel.
func (l Lang) Dir() string {
	if l == FA {
		return "rtl"
	}
	return "ltr"
}

var catalog = map[Lang]map[string]string{
	FA: {
		"home.title":              "📣 مدیریت کانال",
		"home.body":               "اینجا پست می‌سازی و به کانال‌هایت می‌فرستی؛ فوری یا سر ساعت. قدم اول: «پست جدید» را بزن.",
		"btn.new_post":            "✏️ ساخت پست تازه",
		"btn.channels":            "📡 کانال‌ها",
		"btn.queue":               "🕐 پست‌های زمان‌بندی‌شده",
		"btn.templates":           "🗂 قالب‌ها",
		"btn.inbox":               "💌 صندوق پیام ناشناس",
		"btn.ads":                 "📢 تبلیغ‌های منتظر تأیید",
		"btn.stats":               "📊 آمار ارسال و کلیک",
		"btn.settings":            "⚙️ تنظیمات",
		"btn.back":                "↩️ بازگشت",
		"btn.home":                "🏠 منوی اصلی",
		"btn.cancel":              "✖️ لغو",
		"btn.confirm":             "✅ تأیید",
		"btn.retry":               "🔄 تلاش دوباره",
		"btn.prev":                "▶️ قبلی",
		"btn.next":                "بعدی ◀️",
		"btn.send_now":            "🚀 ارسال همین حالا",
		"btn.schedule":            "🕐 ارسال سر ساعت",
		"btn.preview":             "👁 دیدن پیش‌نمایش",
		"btn.save_template":       "🗂 نگه‌داشتن به‌عنوان قالب",
		"btn.delete":              "🗑 حذف",
		"btn.approve":             "✅ تأیید تبلیغ",
		"btn.reject":              "✖️ رد تبلیغ",
		"btn.reply":               "↩️ پاسخ",
		"btn.publish":             "📣 انتشار در کانال",
		"btn.block":               "⛔ مسدود کردن",
		"btn.lang_fa":             "🇮🇷 فارسی",
		"btn.lang_en":             "🇬🇧 English",
		"channels.title":          "📡 کانال‌های شما",
		"channels.empty":          "هنوز کانالی به ربات وصل نیست.\nقدم بعدی: ربات را ادمین کانالت کن و حق «ارسال پیام» و «حذف پیام» بده؛ بعد برگرد همین‌جا، کانال خودکار دیده می‌شود.",
		"channels.ok":             "✅ سالم — ربات ادمین است",
		"channels.lost":           "⚠️ ربات دیگر ادمین نیست",
		"compose.ask":             "✏️ قدم 1 از 2: متن پست را بفرست؛ عکس، ویدیو یا فایل هم می‌شود.\nبعد مقصدها را انتخاب می‌کنی. هنوز چیزی منتشر نمی‌شود.",
		"compose.pick":            "قدم 2 از 2: کانال‌های مقصد را تیک بزن (✅ یعنی انتخاب شده).\nبعد پیش‌نمایش بگیر و «ارسال همین حالا» یا «ارسال سر ساعت» را بزن.",
		"compose.preview":         "👁 پیش‌نمایش پست — اگر درست است، ارسال کنید.",
		"compose.done":            "✅ پست منتشر شد.\n%s",
		"compose.partial":         "⚠️ پست به همه مقصدها نرسید؛ جزئیات هر کانال:\n%s",
		"compose.queued":          "🕐 پست در صف زمان‌بندی نشست: %s (UTC)",
		"compose.pick_none":       "هنوز مقصدی تیک نخورده است. حداقل 1 کانال را تیک بزن، بعد ارسال را انتخاب کن.",
		"compose.pick_empty":      "کانالی وصل نیست، پس مقصدی برای ارسال نیست. اول ربات را ادمین کانالت کن، بعد برگرد.",
		"compose.confirm_send":    "🚀 این پست همین حالا در %d کانال منتشر شود؟\n\nمقصدها:\n%s\n\nاگر مقصدی اشتباه است، برگرد و تیکش را بردار؛ هنوز چیزی منتشر نشده.",
		"btn.send_confirm":        "🚀 بله، در %d کانال منتشر کن",
		"compose.schedule_ask":    "🕐 پست کی منتشر شود؟\n\nمقصدها (%d کانال):\n%s",
		"btn.sched_1h":            "🕐 1 ساعت دیگر",
		"btn.sched_3h":            "🕐 3 ساعت دیگر",
		"btn.sched_24h":           "🕐 فردا همین ساعت",
		"compose.confirm_sched":   "🕐 برای %s (UTC) زمان‌بندی شود؟\n\nمقصدها (%d کانال):\n%s\n\nتا قبل از آن ساعت از صف قابل دیدن است.",
		"btn.sched_confirm":       "🕐 بله، برای %d کانال زمان‌بندی کن",
		"compose.scheduled":       "🕐 زمان‌بندی ثبت شد: %s (UTC)\nمقصدها:\n%s",
		"inbox.confirm_block":     "⛔ این فرستنده مسدود شود؟ دیگر نمی‌تواند برایت پیام ناشناس بفرستد و از مسدودشدن هم خبردار نمی‌شود.",
		"templates.saved":         "✅ قالب نگه داشته شد. حالا مقصدها را تیک بزن یا برگرد؛ قالب را بعداً از «قالب‌ها» با یک کلیک دوباره می‌سازی.",
		"queue.title":             "🕐 صف ارسال",
		"queue.empty":             "صف خالی است؛ پست زمان‌بندی‌شده‌ای نداری. از «ساخت پست تازه» می‌توانی یکی بسازی.",
		"templates.title":         "🗂 قالب‌های شما",
		"templates.empty":         "هنوز قالبی نداری. وقتی پستی می‌سازی، «نگه‌داشتن به‌عنوان قالب» را بزن تا دفعه بعد با یک کلیک همان پست را دوباره بسازی.",
		"inbox.title":             "💌 صندوق پیام ناشناس",
		"inbox.empty":             "پیام تازه‌ای در صندوق نیست. لینک صندوق را در کانالت بگذار تا پیام بیاید.",
		"inbox.link":              "لینک صندوق پیام ناشناس تو:\n%s\nهر کس با این لینک بنویسد، نام و آیدی‌اش را نمی‌بینی.",
		"inbox.ask":               "💌 پیامت را بنویس؛ صاحب کانال نام و آیدی تو را نمی‌بیند.",
		"inbox.sent":              "✅ پیامت ناشناس رسید. اگر صاحب کانال پاسخ بدهد، همین‌جا می‌بینی.",
		"inbox.disabled":          "صندوق پیام ناشناس این کانال فعلاً خاموش است؛ پیامت ارسال نشد.",
		"inbox.reply_ask":         "پاسخت را بنویس؛ ناشناس به فرستنده می‌رسد و او هم تو را نمی‌شناسد.",
		"inbox.replied":           "✅ پاسخ ناشناس ارسال شد.",
		"inbox.blocked":           "⛔ فرستنده مسدود شد؛ دیگر پیام ناشناسش به تو نمی‌رسد.",
		"inbox.confirm_publish":   "این پیام ناشناس در کانال «%s» منتشر شود؟ نام فرستنده هیچ‌جا دیده نمی‌شود.",
		"ads.title":               "📢 تبلیغات",
		"ads.pending":             "این تبلیغ‌ها منتظر تصمیم تو هستند. هر ردیف: متن دکمه تبلیغ، کانال مقصد و نوع آن. فقط با تأیید تو روی پست می‌نشیند:",
		"ads.none":                "تبلیغی منتظر تأیید تو نیست.",
		"ads.how":                 "تبلیغ فقط وقتی روی پست‌هایت می‌نشیند که خودت تأییدش کنی.",
		"ads.approved":            "✅ تبلیغ تأیید شد و روی پست‌های بعدی می‌نشیند.",
		"ads.rejected":            "✖️ تبلیغ رد شد و اجرا نمی‌شود.",
		"stats.title":             "📊 آمار 7 روز اخیر",
		"stats.body":              "منتشرشده: %d\nناموفق: %d\nکلیک روی دکمه‌های پست: %d",
		"settings.title":          "⚙️ تنظیمات",
		"settings.lang":           "زبان",
		"settings.inbox":          "صندوق پیام ناشناس",
		"settings.on":             "روشن",
		"settings.off":            "خاموش",
		"confirm.delete_channel":  "کانال «%s» از ربات جدا شود؟ پست‌های زمان‌بندی‌شده‌اش هم لغو می‌شود.",
		"confirm.delete_post":     "این پست از کانال حذف شود؟ این کار برگشت‌پذیر نیست.",
		"err.generic":             "⛔ انجام نشد؛ چیزی خراب نشد. یک بار دیگر تلاش کن.",
		"err.forbidden":           "⛔ به این بخش دسترسی نداری؛ این بخش برای صاحب کانال و ادمین‌های اوست. اگر صاحب کانالی، با همان حسابی وارد شو که ربات با آن ساخته شده.",
		"err.stale":               "این منو قدیمی است و دیگر کار نمی‌کند. از خانه دوباره شروع کن؛ چیزی ارسال یا حذف نشد.",
		"err.rate":                "⏳ خیلی سریع زدی؛ چند لحظه صبر کن و دوباره تلاش کن.",
		"err.limit":               "به سقف پلن فعلی‌ات رسیده‌ای. برای ادامه، پلن را در کنسول ارتقا بده؛ داده‌ات سر جایش است.",
		"err.not_admin":           "ربات در «%s» ادمین نیست یا حق ارسال ندارد. ربات را دوباره ادمین کن و بعد تلاش کن.",
		"err.invalid":             "این ورودی درست نیست. بررسی‌اش کن و دوباره بفرست.",
		"err.too_long":            "متن از سقف تلگرام بلندتر است (%d نویسه). کمی کوتاه‌ترش کن و دوباره بفرست.",
		"cancelled":               "لغو شد؛ چیزی ارسال نشد.",
		"working":                 "در حال انجام… چند لحظه صبر کن.",
		"page":                    "صفحه %d از %d",
		"btn.send_to_n":           "🚀 ارسال به %d کانال",
		"compose.no_channel":      "هنوز کانالی وصل نیست. اول ربات را ادمین کانالت کن، بعد پست بساز.",
		"compose.preview_sent":    "👁 پیش‌نمایش پست برایت فرستاده شد. اگر درست است، مقصدها را تیک بزن و ارسال کن.",
		"btn.block_yes":           "⛔ بله، مسدود کن",
		"settings.inbox_turn_off": "⛔ خاموش کردن صندوق پیام ناشناس",
		"settings.inbox_turn_on":  "✅ روشن کردن صندوق پیام ناشناس",
		"templates.hint":          "روی هر قالب بزن تا همان پست دوباره ساخته شود و فقط مقصدها را انتخاب کنی.",
		"templates.use":           "🗂 قالب «%s» آماده است. مقصدها را تیک بزن و ارسال کن.",
		"btn.use_template":        "🗂 ساخت دوباره: %s",
		"queue.tz":                "ساعت‌ها به وقت UTC است.",
		"ads.line":                "• دکمه «%s» — کانال «%s» — نوع: %s",
		"plan.free":               "رایگان",
		"plan.pro":                "Pro",
		"plan.business":           "Business",
	},
	EN: {
		"home.title":              "📣 Channel manager",
		"home.body":               "Build a post here and send it to your channels, now or on schedule. First step: tap “New post”.",
		"btn.new_post":            "✏️ Create a new post",
		"btn.channels":            "📡 Channels",
		"btn.queue":               "🕐 Scheduled posts",
		"btn.templates":           "🗂 Templates",
		"btn.inbox":               "💌 Anonymous inbox",
		"btn.ads":                 "📢 Ads awaiting approval",
		"btn.stats":               "📊 Send & click stats",
		"btn.settings":            "⚙️ Settings",
		"btn.back":                "↩️ Back",
		"btn.home":                "🏠 Main menu",
		"btn.cancel":              "✖️ Cancel",
		"btn.confirm":             "✅ Confirm",
		"btn.retry":               "🔄 Retry",
		"btn.prev":                "◀️ Prev",
		"btn.next":                "Next ▶️",
		"btn.send_now":            "🚀 Send right now",
		"btn.schedule":            "🕐 Send at a set time",
		"btn.preview":             "👁 See preview",
		"btn.save_template":       "🗂 Keep as template",
		"btn.delete":              "🗑 Delete",
		"btn.approve":             "✅ Approve ad",
		"btn.reject":              "✖️ Reject ad",
		"btn.reply":               "↩️ Reply",
		"btn.publish":             "📣 Publish to channel",
		"btn.block":               "⛔ Block sender",
		"btn.lang_fa":             "🇮🇷 فارسی",
		"btn.lang_en":             "🇬🇧 English",
		"channels.title":          "📡 Your channels",
		"channels.empty":          "No channel is connected yet.\nNext step: make the bot an admin of your channel with “Post messages” and “Delete messages” rights, then come back here; the channel appears automatically.",
		"channels.ok":             "✅ Healthy — bot is admin",
		"channels.lost":           "⚠️ Bot is no longer admin",
		"compose.ask":             "✏️ Step 1 of 2: send the post text; a photo, video or file works too.\nThen you pick destinations. Nothing is published yet.",
		"compose.pick":            "Step 2 of 2: tick the destination channels (✅ means selected).\nThen preview and tap “Send right now” or “Send at a set time”.",
		"compose.preview":         "👁 Post preview — send it if it looks right.",
		"compose.done":            "✅ Post published.\n%s",
		"compose.partial":         "⚠️ The post did not reach every destination; per-channel detail:\n%s",
		"compose.queued":          "🕐 Post queued for %s (UTC)",
		"compose.pick_none":       "No destination is ticked yet. Tick at least 1 channel, then choose how to send.",
		"compose.pick_empty":      "No channel is connected, so there is nowhere to send. Make the bot a channel admin first, then come back.",
		"compose.confirm_send":    "🚀 Publish this post right now to %d channel(s)?\n\nDestinations:\n%s\n\nIf a destination is wrong, go back and untick it; nothing is published yet.",
		"btn.send_confirm":        "🚀 Yes, publish to %d channel(s)",
		"compose.schedule_ask":    "🕐 When should the post go out?\n\nDestinations (%d channel(s)):\n%s",
		"btn.sched_1h":            "🕐 In 1 hour",
		"btn.sched_3h":            "🕐 In 3 hours",
		"btn.sched_24h":           "🕐 Tomorrow, same time",
		"compose.confirm_sched":   "🕐 Schedule for %s (UTC)?\n\nDestinations (%d channel(s)):\n%s\n\nYou can see it in the queue until then.",
		"btn.sched_confirm":       "🕐 Yes, schedule for %d channel(s)",
		"compose.scheduled":       "🕐 Scheduled for %s (UTC)\nDestinations:\n%s",
		"inbox.confirm_block":     "⛔ Block this sender? They will no longer be able to send you anonymous messages, and they will not be told.",
		"templates.saved":         "✅ Template kept. Now tick destinations or go back; later you can rebuild it from Templates with one tap.",
		"queue.title":             "🕐 Send queue",
		"queue.empty":             "The queue is empty; you have no scheduled posts. Create one from “Create a new post”.",
		"templates.title":         "🗂 Your templates",
		"templates.empty":         "No templates yet. While composing, tap “Keep as template” so next time you can rebuild the same post with one tap.",
		"inbox.title":             "💌 Anonymous inbox",
		"inbox.empty":             "No new inbox messages. Put your inbox link in your channel to start receiving.",
		"inbox.link":              "Your anonymous inbox link:\n%s\nWhoever writes through it stays unnamed to you.",
		"inbox.ask":               "💌 Write your message; the channel owner will not see your name or ID.",
		"inbox.sent":              "✅ Your message arrived anonymously. If the owner replies, you will see it here.",
		"inbox.disabled":          "This channel's anonymous inbox is off right now; your message was not sent.",
		"inbox.reply_ask":         "Write your reply; it reaches the sender anonymously.",
		"inbox.replied":           "✅ Anonymous reply sent.",
		"inbox.blocked":           "⛔ Sender blocked; their anonymous messages will no longer reach you.",
		"inbox.confirm_publish":   "Publish this anonymous message to “%s”? The sender's name appears nowhere.",
		"ads.title":               "📢 Ads",
		"ads.pending":             "These ads await your decision. Each line: ad button text, destination channel and kind. An ad runs only if you approve it:",
		"ads.none":                "No ad is waiting for your approval.",
		"ads.how":                 "An ad appears on your posts only after you approve it.",
		"ads.approved":            "✅ Ad approved; it will run on upcoming posts.",
		"ads.rejected":            "✖️ Ad rejected; it will not run.",
		"stats.title":             "📊 Stats (last 7 days)",
		"stats.body":              "Published: %d\nFailed: %d\nPost button clicks: %d",
		"settings.title":          "⚙️ Settings",
		"settings.lang":           "Language",
		"settings.inbox":          "Anonymous inbox",
		"settings.on":             "On",
		"settings.off":            "Off",
		"confirm.delete_channel":  "Disconnect “%s” from the bot? Its scheduled posts will be cancelled too.",
		"confirm.delete_post":     "Delete this post from the channel? This cannot be undone.",
		"err.generic":             "⛔ That did not work; nothing was broken. Please try once more.",
		"err.forbidden":           "⛔ You do not have access here; this section is for the channel owner and their admins. If you own the channel, use the account the bot was created with.",
		"err.stale":               "This menu is old and no longer works. Start again from Home; nothing was sent or deleted.",
		"err.rate":                "⏳ Too fast; wait a moment and try again.",
		"err.limit":               "You have reached your current plan limit. Upgrade in the console to continue; your data stays intact.",
		"err.not_admin":           "The bot is not an admin in “%s” or cannot post there. Make it admin again, then retry.",
		"err.invalid":             "That input is not valid. Check it and send again.",
		"err.too_long":            "The text is longer than Telegram allows (%d characters). Shorten it a little and resend.",
		"cancelled":               "Cancelled; nothing was sent.",
		"working":                 "Working… please wait a moment.",
		"page":                    "Page %d of %d",
		"btn.send_to_n":           "🚀 Send to %d channel(s)",
		"compose.no_channel":      "No channel is connected yet. Make the bot a channel admin first, then compose.",
		"compose.preview_sent":    "👁 The post preview was sent to you. If it looks right, tick destinations and send.",
		"btn.block_yes":           "⛔ Yes, block sender",
		"settings.inbox_turn_off": "⛔ Turn off anonymous inbox",
		"settings.inbox_turn_on":  "✅ Turn on anonymous inbox",
		"templates.hint":          "Tap a template to rebuild that post; you only pick destinations.",
		"templates.use":           "🗂 Template “%s” is ready. Tick destinations and send.",
		"btn.use_template":        "🗂 Rebuild: %s",
		"queue.tz":                "Times are in UTC.",
		"ads.line":                "• Button “%s” — channel “%s” — kind: %s",
		"plan.free":               "Free",
		"plan.pro":                "Pro",
		"plan.business":           "Business",
	},
}

// T returns the string for key in lang, formatted with args. A missing key
// falls back to fa, then to the key itself (never an empty message).
func T(lang Lang, key string, args ...any) string {
	s, ok := catalog[lang][key]
	if !ok {
		s, ok = catalog[FA][key]
	}
	if !ok {
		return key
	}
	if len(args) == 0 {
		return s
	}
	return fmt.Sprintf(s, args...)
}

// Keys returns all keys of a language (for the parity test).
func Keys(lang Lang) []string {
	out := make([]string, 0, len(catalog[lang]))
	for k := range catalog[lang] {
		out = append(out, k)
	}
	return out
}
