// Package i18n holds every user-facing string in Persian and English.
// No hard-coded single-language text may reach the buyer or the owner.
package i18n

import (
	"fmt"
	"strings"
)

// Lang is a supported UI language.
type Lang string

const (
	FA Lang = "fa"
	EN Lang = "en"
)

// Normalize maps any Telegram language code to a supported language.
func Normalize(code string) Lang {
	if strings.HasPrefix(strings.ToLower(code), "fa") {
		return FA
	}
	if code == "" {
		return FA
	}
	return EN
}

// Dir returns the text direction for panel pages.
func (l Lang) Dir() string {
	if l == FA {
		return "rtl"
	}
	return "ltr"
}

var catalog = map[string][2]string{ // key -> {fa, en}
	"home.title":             {"🛍 فروشگاه", "🛍 Shop"},
	"home.body":              {"به فروشگاه خوش آمدی. این‌طوری خرید می‌کنی:\n1) محصول را انتخاب کن و به سبد اضافه کن.\n2) سبد را بررسی کن؛ جمع را قبل از پرداخت می‌بینی.\n3) پرداخت مستقیم به فروشنده است و رسید و تحویل همین‌جا می‌آید.\nقدم اول: «دیدن محصول‌ها» را بزن.", "Welcome to the shop. How buying works:\n1) Pick a product and add it to your cart.\n2) Review the cart; you see the total before paying.\n3) Payment goes directly to the seller; receipt and delivery arrive here.\nFirst step: tap “See products”."},
	"btn.products":           {"🛍 دیدن محصول‌ها", "🛍 See products"},
	"btn.cart":               {"🧺 سبد خرید من", "🧺 My cart"},
	"btn.orders":             {"🧾 سفارش‌های من", "🧾 My orders"},
	"btn.support":            {"💬 پشتیبانی فروشگاه", "💬 Shop support"},
	"btn.back":               {"↩️ بازگشت", "↩️ Back"},
	"btn.home":               {"🏠 منوی اصلی", "🏠 Main menu"},
	"btn.cancel":             {"✖️ لغو", "✖️ Cancel"},
	"btn.retry":              {"🔄 تلاش دوباره", "🔄 Retry"},
	"btn.prev":               {"▶️ قبلی", "◀️ Prev"},
	"btn.next":               {"بعدی ◀️", "Next ▶️"},
	"btn.add_cart":           {"➕ افزودن به سبد خرید", "➕ Add to cart"},
	"btn.checkout":           {"🧾 بررسی سبد و ثبت سفارش", "🧾 Review cart & place order"},
	"btn.confirm":            {"✅ تأیید و پرداخت", "✅ Confirm & pay"},
	"btn.paid_check":         {"✅ پرداخت کردم، بررسی کن", "✅ I paid, please check"},
	"btn.new_ticket":         {"✉️ نوشتن تیکت تازه", "✉️ Write a new ticket"},
	"btn.lang":               {"🌐 English", "🌐 فارسی"},
	"btn.continue_shopping":  {"🛍 ادامه خرید", "🛍 Continue shopping"},
	"btn.clear_cart":         {"🗑 خالی کردن همه سبد", "🗑 Clear whole cart"},
	"btn.remove":             {"🗑 حذف این محصول از سبد", "🗑 Remove this from cart"},
	"btn.resume_pay":         {"💳 ادامه پرداخت %s", "💳 Resume payment %s"},
	"btn.confirm_amt":        {"✅ تأیید و پرداخت %s", "✅ Confirm & pay %s"},
	"cart.cleared":           {"سبد خرید خالی شد؛ سفارشی ثبت نشده.", "Your cart was cleared; no order was placed."},
	"pay.resume":             {"💳 ادامه پرداخت سفارش %s\nجمع سفارش: %s\n\nاگر قبلاً پرداخت کرده‌ای، «پرداخت کردم، بررسی کن» را بزن؛ دوباره پرداخت نکن. اگر نه، با دستور پرداخت زیر پرداخت کن.", "💳 Resume payment for order %s\nOrder total: %s\n\nIf you already paid, tap “I paid, please check”; do not pay twice. Otherwise pay with the instructions below."},
	"checkout.price_changed": {"⚠️ قیمت سبد از وقتی دیدیش عوض شده است. جمع تازه را ببین؛ فقط اگر موافقی دوباره تأیید کن. سفارشی ثبت نشده.", "⚠️ Cart prices changed since you saw them. Check the new total and confirm again only if you agree. No order was placed."},
	"status.pending_payment": {"در انتظار پرداخت", "Awaiting payment"},
	"status.paid":            {"پرداخت‌شده", "Paid"},
	"status.delivering":      {"در صف تحویل", "Preparing delivery"},
	"status.delivered":       {"تحویل‌شده", "Delivered"},
	"status.cancelled":       {"لغوشده", "Cancelled"},
	"cats.title":             {"🛍 دسته‌بندی‌ها\nیک دسته را انتخاب کن تا محصول‌هایش را ببینی:", "🛍 Categories\nPick a category to see its products:"},
	"cats.empty":             {"هنوز محصولی در این فروشگاه منتشر نشده است؛ چیزی برای خرید نیست. کمی بعد دوباره سر بزن.", "No product has been published in this shop yet; there is nothing to buy. Check back later."},
	"product.stock":          {"موجودی: %s", "Stock: %s"},
	"stock.unlimited":        {"نامحدود", "unlimited"},
	"stock.out":              {"ناموجود", "out of stock"},
	"cart.title":             {"🧺 سبد خرید تو\nتعداد هر محصول را با دکمه‌های زیر کم و زیاد کن:", "🧺 Your cart\nChange each quantity with the buttons below:"},
	"cart.empty":             {"سبد خریدت خالی است. از «ادامه خرید» محصول انتخاب کن و به سبد اضافه کن.", "Your cart is empty. Tap “Continue shopping”, pick a product and add it."},
	"cart.added":             {"✅ به سبد اضافه شد. از «سبد خرید من» می‌توانی خرید را کامل کنی.", "✅ Added to cart. Finish from “My cart”."},
	"cart.total":             {"جمع قابل پرداخت: %s", "Total due: %s"},
	"checkout.title":         {"🧾 خلاصه سفارش — قبل از پرداخت بررسی کن", "🧾 Order summary — check before paying"},
	"checkout.note":          {"با تأیید، سفارش ثبت می‌شود و پرداخت مستقیم به فروشنده انجام می‌شود. رسید و تحویل همین‌جا در چت می‌آید.", "On confirm, the order is placed and payment goes directly to the seller. Receipt and delivery arrive here in chat."},
	"pay.title":              {"💳 پرداخت سفارش %s", "💳 Pay order %s"},
	"pay.waiting":            {"پرداختت هنوز تأیید نشده است. اگر تازه پرداخت کرده‌ای، چند لحظه صبر کن و دوباره «پرداخت کردم، بررسی کن» را بزن؛ دوباره پرداخت نکن.", "Your payment is not confirmed yet. If you just paid, wait a moment and tap “I paid, please check” again; do not pay twice."},
	"order.receipt":          {"✅ سفارش %s ثبت و پرداخت شد.\nجمع پرداختی: %s\nتحویل همین‌جا ارسال می‌شود.", "✅ Order %s is placed and paid.\nTotal paid: %s\nDelivery will be sent here."},
	"order.delivery":         {"🎁 تحویل سفارش %s:\n%s", "🎁 Delivery for order %s:\n%s"},
	"order.manual":           {"سفارش تو در صف تحویل فروشنده است. به‌محض آماده‌شدن، همین‌جا خبرت می‌کنیم؛ لازم نیست دوباره پیام بدهی.", "Your order is queued for seller delivery. We will message you here as soon as it is ready; no need to write again."},
	"orders.title":           {"🧾 سفارش‌های شما", "🧾 Your orders"},
	"orders.empty":           {"هنوز سفارشی نداری. از «دیدن محصول‌ها» اولین خریدت را شروع کن.", "You have no orders yet. Start your first purchase from “See products”."},
	"support.title":          {"💬 پشتیبانی", "💬 Support"},
	"ticket.status.open":     {"باز", "Open"},
	"ticket.status.closed":   {"بسته", "Closed"},
	"ticket.status.answered": {"پاسخ داده‌شده", "Answered"},
	"support.ask":            {"موضوع و پیامت را در یک پیام بنویس؛ تیکت ساخته می‌شود و پاسخ فروشنده همین‌جا می‌آید.\nمثال:\nمشکل پرداخت\nپرداخت کردم ولی سفارشم تحویل نشد.", "Write your subject and message in one message; a ticket is created and the seller's reply arrives here.\nExample:\nPayment problem\nI paid but my order was not delivered."},
	"ticket.created":         {"✅ تیکت %s ساخته شد. پاسخ فروشنده همین‌جا در چت می‌آید.", "✅ Ticket %s created. The seller's reply will arrive here in chat."},
	"ticket.reply":           {"💬 پاسخ پشتیبانی (تیکت %s):\n%s", "💬 Support reply (ticket %s):\n%s"},
	"ticket.closed":          {"تیکت %s بسته شد. اگر نیاز دیگری داری، تیکت تازه بساز.", "Ticket %s is closed. Open a new ticket if you need anything else."},
	"err.generic":            {"⚠️ مشکلی پیش آمد؛ سفارش یا پرداختی عوض نشد. دوباره تلاش کن.", "⚠️ Something went wrong; no order or payment changed. Please try again."},
	"err.stale":              {"این منو قدیمی است و دیگر کار نمی‌کند. از خانه ادامه بده؛ سبد و سفارش‌هایت سر جایشان است.", "This menu is old and no longer works. Continue from Home; your cart and orders are intact."},
	"err.rate":               {"⏳ خیلی سریع زدی؛ چند لحظه صبر کن و دوباره تلاش کن.", "⏳ Too fast; wait a moment and try again."},
	"err.out_stock":          {"این محصول ناموجود است و به سبد اضافه نشد. محصول دیگری را انتخاب کن.", "This product is out of stock and was not added. Pick another product."},
	"err.plan":               {"این فروشگاه فعلاً سفارش نمی‌گیرد و پولی گرفته نمی‌شود. بعداً دوباره تلاش کن.", "This shop is not taking orders right now and no payment is taken. Please try later."},
	"working":                {"در حال انجام… چند لحظه صبر کن.", "Working… please wait a moment."},
	"btn.search":             {"🔎 جست‌وجوی محصول", "🔎 Search products"},
	"search.ask":             {"🔎 نام محصول را بنویس و بفرست؛ محصول‌های هم‌نام را نشان می‌دهم.", "🔎 Type the product name and send it; I will show matching products."},
	"search.results":         {"🔎 نتیجه جست‌وجوی «%s»\nروی محصول بزن تا جزئیات و قیمتش را ببینی:", "🔎 Results for “%s”\nTap a product to see its details and price:"},
	"search.empty":           {"برای «%s» محصولی پیدا نشد. اسم دیگری امتحان کن یا همه محصول‌ها را ببین.", "No product matched “%s”. Try another name or see all products."},
	"btn.qty_minus":          {"− یکی کمتر", "− One less"},
	"btn.qty_plus":           {"+ یکی بیشتر", "+ One more"},
	"support.hint":           {"سؤالت را با تیکت بپرس؛ پاسخ فروشنده همین‌جا در چت می‌آید.", "Ask with a ticket; the seller's reply arrives here in chat."},
}

// T returns the localized string for key, formatted with args.
func T(lang Lang, key string, args ...any) string {
	pair, ok := catalog[key]
	if !ok {
		return key
	}
	s := pair[0]
	if lang == EN {
		s = pair[1]
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// Money formats an amount for display: English digits always (platform
// rule), تومان label for fa. The stored amount/currency never change.
func Money(lang Lang, amount int64, currency string) string {
	num := groupThousands(amount)
	if lang == FA {
		if currency == "IRT" {
			return num + " تومان"
		}
		return num + " " + currency
	}
	if currency == "IRT" {
		return num + " Toman"
	}
	return num + " " + currency
}

func groupThousands(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	out := strings.Join(parts, ",")
	if neg {
		out = "-" + out
	}
	return out
}
