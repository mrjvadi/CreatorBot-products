// Package i18n holds every user-facing string in fa and en, at the same
// quality level (UX standard §4/§9). No hard-coded single-language text in
// user paths. Display currency follows language: fa -> تومان, en -> $;
// settlement is always TON.
package i18n

import "fmt"

// Lang is a supported language.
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

var texts = map[string]map[Lang]string{
	"shop_title":      {FA: "🛍 فروشگاه دیجیتال", EN: "🛍 Digital Shop"},
	"choose_category": {FA: "یک دسته را انتخاب کنید:", EN: "Choose a category:"},
	"cat_stars":       {FA: "⭐ استارز", EN: "⭐ Stars"},
	"cat_premium":     {FA: "💎 پریمیوم", EN: "💎 Premium"},
	"cat_number":      {FA: "📱 شماره مجازی", EN: "📱 Virtual number"},
	"cat_gift":        {FA: "🎁 گیفت‌کارت", EN: "🎁 Gift card"},
	"my_orders":       {FA: "🧾 سفارش‌های من", EN: "🧾 My orders"},
	"back":            {FA: "↩️ بازگشت", EN: "⬅️ Back"},
	"home":            {FA: "🏠 خانه", EN: "🏠 Home"},
	"cancel":          {FA: "✖️ لغو", EN: "✖️ Cancel"},
	"retry":           {FA: "🔄 تلاش مجدد", EN: "🔄 Try again"},
	"confirm":         {FA: "✅ تأیید و پرداخت", EN: "✅ Confirm & pay"},
	"paid_check":      {FA: "پرداخت کردم", EN: "I paid"},
	"prev":            {FA: "▶️ قبلی", EN: "Prev"},
	"next":            {FA: "بعدی ◀️", EN: "Next"},
	"ask_recipient": {
		FA: "برای چه کسی می‌خرید؟\nاگر برای خودتان است، دکمه «برای خودم» را بزنید.\nاگر برای شخص دیگری است، نام کاربری تلگرام او را بفرستید (مثل @username). نام کاربری در پروفایل تلگرام، زیر نام شخص نوشته شده است.\nبعد از پرداخت، گیرنده قابل تغییر نیست.",
		EN: "Who is this for?\nIf it is for yourself, tap “For myself”.\nIf it is for someone else, send their Telegram username (like @username). A username is shown on a Telegram profile, under the person's name.\nIt cannot be changed after payment.",
	},
	"for_myself":       {FA: "🙋 برای خودم", EN: "🙋 For myself"},
	"for_myself_named": {FA: "🙋 برای خودم (%s)", EN: "🙋 For myself (%s)"},
	"no_username": {
		FA: "حساب تلگرام شما نام کاربری ندارد، پس نمی‌توانم آن را خودکار پیدا کنم.\nاز تنظیمات تلگرام برای خودتان نام کاربری بسازید و بعد اینجا بفرستید، یا نام کاربری گیرنده را همین‌جا تایپ کنید.",
		EN: "Your Telegram account has no username, so I cannot find it automatically.\nCreate one in Telegram Settings and send it here, or type the recipient username here.",
	},
	"change_recipient": {FA: "✏️ تغییر گیرنده", EN: "✏️ Change recipient"},
	"confirm_amount":   {FA: "✅ تأیید و پرداخت — %s", EN: "✅ Confirm & pay — %s"},
	"pay_warning": {
		FA: "⚠️ اگر پرداخت را انجام داده‌اید، این سفارش با لغو برنمی‌گردد و پول پرداخت‌شده خودکار برگشت نمی‌خورد. سفارش را از «سفارش‌های من» پیگیری کنید و پرداخت دوباره انجام ندهید.",
		EN: "⚠️ If you already paid, this order cannot be cancelled away and paid money is not refunded automatically. Track it in “My orders” and do not pay again.",
	},
	"check_current_order": {FA: "🔎 بررسی پرداخت سفارش جاری", EN: "🔎 Check current order payment"},
	"confirm_title":       {FA: "تأیید خرید", EN: "Confirm purchase"},
	"confirm_body": {
		FA: "کالا: %s\nگیرنده: %s\nمبلغ: %s\n\nبا تأیید، پرداخت مستقیم به صاحب فروشگاه انجام می‌شود و تحویل بلافاصله بعد از تأیید پرداخت است.",
		EN: "Item: %s\nRecipient: %s\nAmount: %s\n\nPayment goes directly to the shop owner; delivery follows right after payment is confirmed.",
	},
	"confirm_body_code": {
		FA: "کالا: %s\nمبلغ: %s\n\nبا تأیید، پرداخت مستقیم به صاحب فروشگاه انجام می‌شود و کد بلافاصله بعد از تأیید پرداخت نمایش داده می‌شود.",
		EN: "Item: %s\nAmount: %s\n\nPayment goes directly to the shop owner; your code appears right after payment is confirmed.",
	},
	"pay_instructions": {
		FA: "برای پرداخت از روش زیر استفاده کنید:\n%s\n\nبعد از پرداخت، دکمه «پرداخت کردم» را بزنید.",
		EN: "Pay using the method below:\n%s\n\nAfter paying, tap “I paid”.",
	},
	"pay_pending": {
		FA: "پرداخت هنوز تأیید نشده است. اگر پرداخت کرده‌اید، چند لحظه صبر کنید و دوباره بررسی کنید.",
		EN: "Payment is not confirmed yet. If you already paid, wait a moment and check again.",
	},
	"delivering":    {FA: "در حال تحویل…", EN: "Delivering…"},
	"receipt_title": {FA: "✅ رسید خرید", EN: "✅ Purchase receipt"},
	"receipt_body": {
		FA: "سفارش: %s\nکالا: %s\nمبلغ: %s\nتحویل انجام شد. از خریدتان ممنونیم.",
		EN: "Order: %s\nItem: %s\nAmount: %s\nDelivered. Thank you for your purchase.",
	},
	"delivery_code": {
		FA: "🎁 کد شما:\n%s\n\nاین کد را نزد خود نگه دارید؛ دوباره نمایش داده نمی‌شود.",
		EN: "🎁 Your code:\n%s\n\nKeep it safe; it will not be shown again.",
	},
	"delivery_number": {
		FA: "📱 شماره شما: %s\nکد پیامک: %s",
		EN: "📱 Your number: %s\nSMS code: %s",
	},
	"failed_refunded": {
		FA: "متأسفیم؛ تحویل این سفارش انجام نشد و مبلغ به‌طور کامل برگشت داده شد.\nسفارش: %s",
		EN: "Sorry — this order could not be delivered and the full amount was refunded.\nOrder: %s",
	},
	"uncertain": {
		FA: "سفارش شما در حال بررسی است؛ نتیجه را همین‌جا اعلام می‌کنیم. نیازی به پرداخت دوباره نیست.\nسفارش: %s",
		EN: "Your order is being checked; we will post the result here. No need to pay again.\nOrder: %s",
	},
	"quote_expired": {
		FA: "مهلت این قیمت تمام شده است. لطفاً دوباره کالا را انتخاب کنید تا قیمت تازه صادر شود.",
		EN: "This price has expired. Please pick the item again for a fresh price.",
	},
	"cap_exceeded": {
		FA: "به سقف خرید رسیده‌اید. کمی بعد دوباره تلاش کنید.",
		EN: "You have reached the purchase limit. Please try again later.",
	},
	"rate_limited": {
		FA: "درخواست‌ها زیاد شده است؛ چند لحظه صبر کنید.",
		EN: "Too many requests; please wait a moment.",
	},
	"bad_recipient": {
		FA: "نام کاربری درست نیست. آن را به شکل @username بفرستید.",
		EN: "That username does not look right. Send it like @username.",
	},
	"stale_menu": {
		FA: "این منو قدیمی است. از دکمه خانه ادامه دهید.",
		EN: "This menu is outdated. Continue from Home.",
	},
	"empty_orders": {
		FA: "هنوز سفارشی ندارید. از فروشگاه خرید کنید.",
		EN: "No orders yet. Start from the shop.",
	},
	"empty_category": {
		FA: "در این دسته فعلاً کالایی نیست.",
		EN: "Nothing in this category right now.",
	},
	"cancelled": {FA: "لغو شد.", EN: "Cancelled."},
	"generic_error": {
		FA: "خطایی پیش آمد. لطفاً دوباره تلاش کنید.",
		EN: "Something went wrong. Please try again.",
	},
	"order_line":             {FA: "%s — %s — %s", EN: "%s — %s — %s"},
	"state_delivered":        {FA: "تحویل‌شده", EN: "delivered"},
	"state_failed_refunded":  {FA: "برگشت‌خورده", EN: "refunded"},
	"state_uncertain":        {FA: "در حال بررسی", EN: "being checked"},
	"state_paid":             {FA: "پرداخت‌شده", EN: "paid"},
	"state_awaiting_payment": {FA: "در انتظار پرداخت", EN: "awaiting payment"},
	"state_other":            {FA: "در جریان", EN: "in progress"},
}

// T returns the string for key/lang; unknown keys return the key itself so
// a missing translation is visible in tests, never silently empty.
func T(lang Lang, key string, args ...any) string {
	m, ok := texts[key]
	if !ok {
		return key
	}
	s, ok := m[lang]
	if !ok {
		s = m[FA]
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// Keys lists all keys (parity test).
func Keys() []string {
	var out []string
	for k := range texts {
		out = append(out, k)
	}
	return out
}

func Has(lang Lang, key string) bool {
	m, ok := texts[key]
	if !ok {
		return false
	}
	_, ok = m[lang]
	return ok
}

// DisplayAmount renders a TON nano amount for display: fa in تومان,
// en in dollars, using owner/platform rates (presentation only).
// Rates are placeholders until real FX wiring (نیازمند تست واقعی).
func DisplayAmount(lang Lang, nanoTON int64, tonToUSD, usdToToman float64) string {
	ton := float64(nanoTON) / 1e9
	if lang == EN {
		return fmt.Sprintf("$%.2f (%.3f TON)", ton*tonToUSD, ton)
	}
	return fmt.Sprintf("%s تومان (%.3f TON)", faNum(int64(ton*tonToUSD*usdToToman)), ton)
}

func faNum(n int64) string {
	s := fmt.Sprintf("%d", n)
	// thousands separators, then Persian digits
	var grouped []rune
	for i, r := range []rune(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			grouped = append(grouped, ',')
		}
		grouped = append(grouped, r)
	}
	// Owner rule: digits are always English, including in fa text.
	return string(grouped)
}
