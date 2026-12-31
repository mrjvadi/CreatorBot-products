// Package i18n holds every user-facing string in fa and en, at parity.
// No hard-coded single-language text in user paths (UX standard §4/§9).
package i18n

import "fmt"

type Lang string

const (
	FA Lang = "fa"
	EN Lang = "en"
)

func Parse(s string) Lang {
	if s == "en" {
		return EN
	}
	return FA
}

// Dir for panel rendering.
func (l Lang) Dir() string {
	if l == FA {
		return "rtl"
	}
	return "ltr"
}

var dict = map[string][2]string{ // key -> {fa, en}
	"home_title":       {"🔐 اشتراک کانال خصوصی", "🔐 Private channel subscription"},
	"home_body":        {"اینجا اشتراک کانال خصوصی را می‌خری. این‌طوری پیش می‌رود:\n1) پلن را انتخاب می‌کنی.\n2) مبلغ را می‌بینی و تأیید می‌کنی؛ پرداخت مستقیم به صاحب کانال است.\n3) لینک ورود شخصی همان لحظه همین‌جا می‌آید.\nقدم اول: «دیدن پلن‌ها و قیمت‌ها» را بزن.", "Buy your private-channel subscription here. How it goes:\n1) Pick a plan.\n2) See the amount and confirm; payment goes directly to the channel owner.\n3) Your personal join link arrives here right away.\nFirst step: tap “See plans and prices”."},
	"my_sub":           {"🎟 اشتراک من", "🎟 My subscription"},
	"plans":            {"📋 دیدن پلن‌ها و قیمت‌ها", "📋 See plans and prices"},
	"back":             {"↩️ بازگشت", "↩️ Back"},
	"home":             {"🏠 منوی اصلی", "🏠 Main menu"},
	"cancel":           {"✖️ لغو", "✖️ Cancel"},
	"retry":            {"🔄 تلاش دوباره", "🔄 Try again"},
	"confirm_pay":      {"تأیید و پرداخت", "Confirm and pay"},
	"trial_start":      {"شروع آزمایشی رایگان", "Start free trial"},
	"renew":            {"🔁 تمدید اشتراک", "🔁 Renew subscription"},
	"join_channel":     {"🚪 ورود به کانال", "🚪 Join the channel"},
	"new_link":         {"🔗 ساخت لینک ورود تازه", "🔗 Create a fresh join link"},
	"settings":         {"⚙️ تنظیمات", "⚙️ Settings"},
	"confirm":          {"✅ تأیید", "✅ Confirm"},
	"plan_line":        {"%s — %d روز — %s", "%s — %d days — %s"},
	"confirm_body":     {"پلن «%s» — %d روز\nمبلغ قابل پرداخت: %s\n\nپرداخت مستقیم به صاحب کانال انجام می‌شود. بعد از پرداخت، لینک ورود شخصی فقط برای خودت همین‌جا ارسال می‌شود.\nاگر مبلغ درست است، دکمه پرداخت را بزن؛ هنوز چیزی از حسابت کم نشده.", "Plan “%s” — %d days\nAmount due: %s\n\nPayment goes directly to the channel owner. After payment, a personal join link for you only is sent here.\nIf the amount looks right, tap pay; nothing has been charged yet."},
	"receipt":          {"✅ پرداختت تأیید شد؛ اشتراکت فعال است.\nپایان اشتراک: %s\n\nدکمه زیر لینک ورود شخصی توست و 30 دقیقه اعتبار دارد. برای کسی نفرستش؛ فقط با حساب خودت کار می‌کند:", "✅ Payment confirmed; your subscription is active.\nExpires: %s\n\nThe button below is your personal join link, valid for 30 minutes. Do not forward it; it works only for your account:"},
	"trial_ok":         {"✅ دوره آزمایشی رایگان شروع شد.\nدسترسی تا: %s\n\nدکمه زیر لینک ورود شخصی توست؛ برای کسی نفرستش:", "✅ Your free trial has started.\nAccess until: %s\n\nThe button below is your personal join link; do not forward it:"},
	"my_sub_body":      {"وضعیت: %s\nپایان اشتراک: %s", "Status: %s\nExpires: %s"},
	"no_sub":           {"هنوز اشتراکی نداری. برای ورود به کانال، از پلن‌ها یکی را انتخاب کن؛ قبل از پرداخت مبلغ را می‌بینی.", "You have no subscription yet. Pick a plan to join the channel; you see the amount before paying."},
	"remind_3d":        {"⏳ 3 روز تا پایان اشتراکت مانده. اگر تمدید کنی، مدت تازه به همین اشتراک اضافه می‌شود و دسترسی‌ات قطع نمی‌شود.", "⏳ Your subscription ends in 3 days. Renewing adds the new period to this subscription, so access never breaks."},
	"remind_1d":        {"⏳ فردا اشتراکت تمام می‌شود. همین حالا تمدید کن تا از کانال بیرون نیفتی.", "⏳ Your subscription ends tomorrow. Renew now so you are not removed from the channel."},
	"remind_grace":     {"⚠️ اشتراکت تمام شده و در مهلت ارفاقی هستی؛ هنوز در کانالی. تمدید کن تا حذف نشوی.", "⚠️ Your subscription ended and you are in the grace period; you are still in the channel. Renew to avoid removal."},
	"removed":          {"اشتراکت به پایان رسید و از کانال حذف شدی. هر وقت خواستی، از پلن‌ها دوباره بخر و برگرد.", "Your subscription ended and you were removed from the channel. Buy again from the plans anytime to come back."},
	"err_generic":      {"⛔ الان انجام نشد؛ پولی کم نشده. چند لحظه دیگر دوباره تلاش کن.", "⛔ That did not work right now; no money was taken. Please try again shortly."},
	"err_stale":        {"این منو قدیمی است و دیگر کار نمی‌کند. از خانه ادامه بده؛ سفارش یا اشتراکت سر جایش است.", "This menu is old and no longer works. Continue from Home; your order and subscription are intact."},
	"err_rate":         {"کمی صبر کن و دوباره تلاش کن.", "Please wait a moment and try again."},
	"err_full":         {"ظرفیت این پلن پر شده است و دیگر فروخته نمی‌شود. پلن دیگری را انتخاب کن.", "This plan is full and no longer on sale. Please pick another plan."},
	"err_trial_used":   {"دوره آزمایشی رایگان این کانال را قبلاً استفاده کرده‌ای؛ برای ادامه یکی از پلن‌ها را بخر.", "You already used this channel's free trial; buy a plan to continue."},
	"err_unhealthy":    {"فروش اشتراک این کانال موقتاً متوقف است؛ پولی گرفته نمی‌شود. کمی بعد دوباره سر بزن.", "Subscription sales for this channel are paused; no payment is taken. Please check back later."},
	"settings_title":   {"⚙️ تنظیمات اشتراک کانال", "⚙️ Channel subscription settings"},
	"set_grace":        {"مهلت ارفاقی پس از انقضا: %d روز", "Grace period after expiry: %d days"},
	"set_trial":        {"دوره آزمایشی: %d روز", "Free trial: %d days"},
	"set_showcount":    {"نمایش تعداد مشترک: %s", "Show subscriber count: %s"},
	"on":               {"روشن", "on"},
	"off":              {"خاموش", "off"},
	"ad_label":         {"تبلیغ", "Ad"},
	"plans_empty":      {"فعلاً پلنی برای فروش فعال نیست؛ صاحب کانال هنوز پلنی نگذاشته است.\nکمی بعد دوباره سر بزن، یا اشتراک فعلی‌ات را از «اشتراک من» ببین.", "No plan is on sale right now; the channel owner has not published one yet.\nCheck back later, or view your current subscription under “My subscription”."},
	"pay_now":          {"💳 پرداخت %s", "💳 Pay %s"},
	"pay_title":        {"💳 پرداخت اشتراک\nمبلغ: %s\nشماره سفارش: %s\n\nدکمه پرداخت را بزن و پرداخت را کامل کن؛ لینک ورود شخصی همان لحظه همین‌جا می‌آید.\nپرداخت کردی ولی لینک نیامد؟ «پرداخت کردم، بررسی کن» را بزن.", "💳 Pay for your subscription\nAmount: %s\nOrder: %s\n\nTap the pay button and finish payment; your personal join link arrives here right away.\nPaid but no link? Tap “I paid, please check”."},
	"pay_no_link":      {"💳 پرداخت اشتراک\nمبلغ: %s\nشماره سفارش: %s\n\nلینک پرداخت این سفارش الان در دسترس نیست، اما سفارشت ثبت شده و گم نمی‌شود.\nاگر پرداخت کرده‌ای «پرداخت کردم، بررسی کن» را بزن؛ وگرنه کمی بعد از همین صفحه دوباره تلاش کن.", "💳 Pay for your subscription\nAmount: %s\nOrder: %s\n\nThe payment link is unavailable right now, but your order is saved and will not be lost.\nIf you already paid, tap “I paid, please check”; otherwise try again from this page shortly."},
	"pay_resume":       {"💳 ادامه پرداخت %s", "💳 Continue paying %s"},
	"paid_check":       {"✅ پرداخت کردم، بررسی کن", "✅ I paid, please check"},
	"pay_waiting":      {"پرداختت هنوز تأیید نشده است. اگر تازه پرداخت کرده‌ای، چند لحظه صبر کن و دوباره «پرداخت کردم، بررسی کن» را بزن؛ دوباره پرداخت نکن.", "Your payment is not confirmed yet. If you just paid, wait a moment and tap “I paid, please check” again; do not pay twice."},
	"price_changed":    {"⚠️ قیمت این پلن از وقتی دیدیش عوض شده است. مبلغ تازه را ببین؛ فقط اگر موافقی دوباره تأیید کن. سفارشی ساخته نشده.", "⚠️ This plan's price changed since you saw it. Check the new amount and confirm again only if you agree. No order was created."},
	"confirm_pay_amt":  {"تأیید و پرداخت %s", "Confirm and pay %s"},
	"trial_start_days": {"شروع آزمایشی رایگان (%d روز)", "Start free trial (%d days)"},
	"my_sub_body2":     {"کانال: %s\nوضعیت: %s\nپایان اشتراک: %s", "Channel: %s\nStatus: %s\nExpires: %s"},
	"status_trial":     {"آزمایشی", "Trial"},
	"status_active":    {"فعال", "Active"},
	"status_grace":     {"مهلت ارفاقی", "Grace period"},
	"status_expired":   {"تمام‌شده", "Expired"},
	"status_removed":   {"حذف‌شده", "Removed"},
	"link_ok":          {"🔗 لینک ورود تازه ساخته شد و لینک قبلی باطل شد.\nاین لینک فقط برای خودت است؛ برای کسی نفرستش:", "🔗 A fresh join link was created and the old one revoked.\nThis link is only for you; do not forward it:"},
	"page":             {"صفحه %d از %d", "Page %d of %d"},
	"prev":             {"▶️ قبلی", "◀️ Prev"},
	"next":             {"بعدی ◀️", "Next ▶️"},
	"help":             {"❓ سؤال قبل از خرید", "❓ Ask before buying"},
	"help_body":        {"❓ قبل از خرید بدان:\n\n• بعد از پرداخت چه می‌شود؟ لینک ورود شخصی همان لحظه همین‌جا می‌آید و فقط با حساب خودت کار می‌کند.\n• پول به کی می‌رسد؟ مستقیم به صاحب کانال؛ این ربات فقط فروشنده اشتراک اوست.\n• لینک را برای کسی فرستادم، چه می‌شود؟ برای غریبه کار نمی‌کند؛ از «اشتراک من» لینک تازه بساز.\n• اشتراک تمام شود چه می‌شود؟ قبلش یادآوری می‌گیری؛ تمدید مدت تازه را اضافه می‌کند.\n\nسؤال دیگری داری؟ از صاحب کانال بپرس؛ برای خرید، پلن‌ها را ببین.", "❓ Before you buy:\n\n• What happens after payment? Your personal join link arrives here right away and works only for your account.\n• Who gets the money? Directly the channel owner; this bot only sells their subscription.\n• I forwarded my link — now what? It does not work for anyone else; create a fresh one under “My subscription”.\n• What if my subscription ends? You get reminders first; renewing adds the new period.\n\nAnother question? Ask the channel owner; to buy, see the plans."},
	"grace_minus":      {"− 1 روز مهلت", "− 1 grace day"},
	"grace_plus":       {"+ 1 روز مهلت", "+ 1 grace day"},
}

// T translates key; missing keys fall back to the key itself (visible in tests).
func T(l Lang, key string, args ...any) string {
	pair, ok := dict[key]
	if !ok {
		return key
	}
	s := pair[0]
	if l == EN {
		s = pair[1]
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// Keys lists all keys (parity test).
func Keys() []string {
	out := make([]string, 0, len(dict))
	for k := range dict {
		out = append(out, k)
	}
	return out
}

// Pair exposes both languages for the parity test.
func Pair(key string) (fa, en string, ok bool) {
	p, ok := dict[key]
	return p[0], p[1], ok
}

// Money formats a minor-unit amount for display. fa shows تومان-style
// grouping for IRT; other currencies show code + amount. Display only —
// the charged amount is always the stored minor unit.
func Money(l Lang, minor int64, currency string) string {
	major := minor / 100
	frac := minor % 100
	if frac < 0 {
		frac = -frac
	}
	if currency == "IRT" {
		return group(major) + " تومان"
	}
	if frac == 0 {
		return fmt.Sprintf("%s %s", group(major), currency)
	}
	return fmt.Sprintf("%s.%02d %s", group(major), frac, currency)
}

func group(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	var out []byte
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, c)
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}
