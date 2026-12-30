package botcopy

import (
	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/uploader/internal/lang"
)

var (
	amount  = money("amount", "مبلغ", "120,000 تومان")
	balance = money("balance", "موجودی", "185,000 تومان")
	subject = words("subject", "چیزِ خریده‌شده", "پلن «یک‌ماهه»", 140)
)

func payTexts() []bottext.Text {
	t := func(key, title, when, def string, vars ...bottext.Var) bottext.Text {
		return msg(groupPay, key, title, when, def, vars...)
	}
	out := []bottext.Text{
		t("pay.plans", "فهرست پلن‌ها", "دستور /plans یا دکمهٔ پلن‌ها", "<b>💳 پلن‌ها</b>\n\nبرای خرید، یکی از پلن‌ها را انتخاب کنید."),
		t("pay.subs", "عنوان اشتراک‌های فعال", "بالای فهرست اشتراک‌های کاربر", "<b>اشتراک‌های فعال شما:</b>"),
		t("pay.none", "فروش خاموش", "فروشی فعال نیست", "<b>💳 پلن‌ها</b>\n\nفروش اشتراک فعال نیست."),
		require(t("pay.plan", "انتخاب روش پرداخت", "پس از انتخاب پلن",
			"<b>💳 {plan}</b>\n\nمبلغ: {amount}\nمدت: {days}\n\nروش پرداخت را انتخاب کنید.",
			words("plan", "نام پلن", "یک‌ماهه", 100), amount, words("days", "مدت", "30 روز", 40)), "amount"),
		t("pay.invoice", "فاکتور ستاره", "پرداخت با ستاره", "<b>💳 فاکتور پرداخت</b>\n\nفاکتور ستاره برایتان فرستاده شد. با پرداخت آن، به‌طور خودکار انجام می‌شود."),
		require(t("pay.gateway", "پرداخت در درگاه", "پرداخت آنلاین",
			"<b>💳 پرداخت در درگاه</b>\n\nمبلغ: {amount}\n\nبعد از پرداخت، «پرداخت کردم» را بزنید تا بررسی شود.", amount), "amount"),
	}
	out = append(out, manualTexts()...)
	return append(out, outcomeTexts()...)
}

func manualTexts() []bottext.Text {
	t := func(key, title, when, def string, vars ...bottext.Var) bottext.Text {
		return msg(groupPay, key, title, when, def, vars...)
	}
	return []bottext.Text{
		require(t("pay.card", "کارت‌به‌کارت", "پرداخت با کارت",
			"<b>💳 کارت‌به‌کارت</b>\n\nمبلغ {amount} را به این کارت بریزید:\n<code>{card}</code>\n{holder}\n\nبعد از پرداخت، عکس رسید را همین‌جا بفرستید.",
			amount, exact("card", "شمارهٔ کارت", "6037-9900-0000-0000", 40), line("holder", "خط «به نام»", "به نام: سارا محمدی", 80)), "amount", "card"),
		require(t("pay.ton", "پرداخت TON", "پرداخت با تون",
			"<b>💳 TON</b>\n\nمقدار {amount} را به این آدرس TON بفرستید:\n<code>{address}</code>\nکامنت: <code>{comment}</code>\n\nبعد از پرداخت، هش تراکنش را همین‌جا بفرستید.",
			amount, exact("address", "آدرس کیف پول", "UQBdemo-address", 100), exact("comment", "کامنت", "1042", 20)), "amount", "address", "comment"),
		require(t("pay.tron", "پرداخت ترون", "پرداخت با ترون",
			"<b>💳 ترون</b>\n\nمقدار {amount} را به این آدرس ترون بفرستید:\n<code>{address}</code>\n\nبعد از پرداخت، هش تراکنش را همین‌جا بفرستید.",
			amount, exact("address", "آدرس کیف پول", "TDemoAddress", 100)), "amount", "address"),
		t("pay.proof_ask", "پرسش دربارهٔ رسید", "عکس یا هش خارج از مرحلهٔ پرداخت",
			"این رسید پرداخت <code>{id}</code> به مبلغ {amount} است؟", exact("id", "شمارهٔ پرداخت", "7KQ2MX", 20), amount),
		t("pay.proof_declined", "رسید نبود", "کاربر «رسید نیست» را زد",
			"ثبت نشد. اگر برای پرداخت <code>{id}</code> پول واریز کرده‌اید، رسیدش را بفرستید.", exact("id", "شمارهٔ پرداخت", "7KQ2MX", 20)),
		t("pay.proof_send", "رسید را بفرستید", "کاربر می‌خواهد رسید بفرستد", "عکس رسید یا هش تراکنش را همین‌جا بفرستید."),
		t("pay.submitted", "رسید ثبت شد", "پس از فرستادن رسید یا هش", "<b>✅ پرداخت ثبت شد</b>\n\nادمین بررسی می‌کند. نتیجه را همین‌جا می‌بینید."),
		t("pay.duplicate_ref", "رسید تکراری", "رسید یا هش قبلاً ثبت شده", "⚠️ این مورد قبلاً ثبت شده است. مورد دیگری بفرستید."),
		t("pay.need_receipt", "عکس رسید لازم است", "به‌جای عکس رسید، متن فرستاده شد", "⚠️ برای تأیید، عکس رسید را بفرستید؛ نوشتنِ متن کافی نیست."),
		t("pay.need_hash", "هش فرستاده نشد", "به‌جای هش، فایل یا پیام خالی فرستاده شد", "⚠️ هش تراکنش را بنویسید."),
		t("pay.bad_ref", "هش نادرست", "متن فرستاده‌شده پذیرفته نشد", "⚠️ درست نیست. دوباره بفرستید یا /cancel بزنید."),
		t("pay.closed", "پرداخت بسته‌شده", "پرداخت دیگر باز نیست", "⚠️ این پرداخت دیگر باز نیست. از /plans دوباره شروع کنید."),
	}
}

func outcomeTexts() []bottext.Text {
	t := func(key, title, when, def string, vars ...bottext.Var) bottext.Text {
		return msg(groupPay, key, title, when, def, vars...)
	}
	id := exact("id", "شمارهٔ پرداخت", "7KQ2MX", 20)
	return []bottext.Text{
		t("pay.verified", "پرداخت تأیید شده", "«پرداخت کردم» دوباره زده شد", "<b>✅ پرداخت تأیید شد</b>\n\nپرداخت شما تأیید شده است."),
		t("pay.active", "اشتراک فعال شد", "پرداخت اشتراک تأیید شد", "<b>✅ پرداخت تأیید شد</b>\n\nاشتراکِ «{plan}» فعال است {until}",
			words("plan", "نام پلن", "یک‌ماهه", 100), words("until", "تا تاریخ", "تا 1 بهمن 1405", 60)),
		t("pay.unlocked", "مجموعه یا قسمت باز شد", "خرید مجموعه یا قسمت تأیید شد", "<b>✅ پرداخت تأیید شد</b>\n\n{subject} برای شما باز شد.", subject),
		t("pay.approved", "تأیید دستی", "ادمین رسید را تأیید کرد", "<b>پرداخت تأیید شد ✅</b>\n\n{subject} فعال شد.", subject),
		t("pay.approved_topup", "تأیید شارژ", "ادمین رسیدِ شارژ را تأیید کرد", "<b>پرداخت تأیید شد ✅</b>\n\n{subject} به حساب شما اضافه شد.", subject),
		t("pay.rejected", "رد پرداخت", "ادمین رسید را رد کرد", "<b>پرداخت رد شد ❌</b>\n\n{subject}. اگر پرداخت کرده‌اید، با پشتیبانی تماس بگیرید.", subject),
		t("pay.unconfirmed", "تأیید نشد", "بررسی خودکار پرداخت را پیدا نکرد",
			"پرداخت <code>{id}</code> تأیید نشد. اگر پرداخت کرده‌اید، با پشتیبانی تماس بگیرید یا مرجع درست را دوباره بفرستید.", id),
		t("pay.refunded", "بازگردانده شد", "پرداخت برگشت خورد", "پرداخت <code>{id}</code> بازگردانده شد و دسترسی آن لغو شد.", id),
		t("pay.expired", "مهلت پرداخت تمام شد", "پرداختِ تخفیف‌دار انجام نشد",
			"مهلت پرداخت <code>{id}</code> تمام شد و کد تخفیف آزاد شد. اگر پول را واریز کرده‌اید، عکس رسید یا هش تراکنش را همین‌جا بفرستید تا بررسی شود؛ وگرنه دوباره خرید را شروع کنید.", id),
		t("pay.held", lang.Own.FA("text.pay.held.title"), lang.Own.FA("text.pay.held.when"), lang.Own.FA("text.pay.held"), id),
	}
}

func walletTexts() []bottext.Text {
	t := func(key, title, when, def string, vars ...bottext.Var) bottext.Text {
		return msg(groupWallet, key, title, when, def, vars...)
	}
	low, high := money("min", "کمترین", "10,000 تومان"), money("max", "بیشترین", "50,000,000 تومان")
	thing := words("item", "نام کالا", "آموزش عکاسی", 120)
	return []bottext.Text{
		require(t("wallet.home", "حساب من", "دکمهٔ «حساب من»", "<b>💰 حساب من</b>\n\nموجودی: {balance}", balance), "balance"),
		t("code.ask", "پرسش کد تخفیف", "کاربر «کد تخفیف دارم» را می‌زند", "کد تخفیف را بفرستید."),
		t("code.too_many", "کدهای نادرست زیاد", "چند کد غلط پشت سر هم", "چند کد نادرست فرستادید. چند دقیقه بعد دوباره امتحان کنید."),
		t("code.used_up", "ظرفیت کد تمام", "کد به سقف استفاده رسیده", "ظرفیت این کد تخفیف تمام شده است."),
		t("code.per_user", "کد قبلاً استفاده شده", "کاربر کد را قبلاً زده", "شما قبلاً از این کد استفاده کرده‌اید."),
		t("code.min_order", "مبلغ کم برای کد", "خرید به حداقل نرسیده", "مبلغ این خرید برای این کد کافی نیست."),
		t("code.not_here", "کد مخصوص جای دیگر", "کد روی این خرید نیست", "این کد روی این خرید قابل استفاده نیست."),
		t("code.invalid", "کد نامعتبر", "کدی با این نام نیست", "این کد تخفیف معتبر نیست."),
		t("referral.off", "دعوت خاموش", "دعوت دوستان فعال نیست", "دعوت دوستان فعال نیست."),
		require(t("referral.card", "دعوت دوستان", "صفحهٔ دعوت",
			"<b>👥 دعوت دوستان</b>\nاز هر خرید دوستانتان {percent} به کیف پول شما می‌رسد.\n\nلینک شما:\n<code>{link}</code>\n\nدعوت‌شده‌ها: {invited}",
			words("percent", "درصد پاداش", "10%", 16), exact("link", "لینک دعوت", "https://t.me/demo_bot?start=ref_73519264", 200),
			number("invited", "تعداد دعوت‌شده", "4")), "link"),
		require(t("referral.earned", "خط درآمد دعوت", "زیر کارت دعوت، به‌ازای هر واحد پول", "درآمد شما: {amount}", amount), "amount"),
		t("wallet.off", "کیف پول خاموش", "پرداخت فعال نیست", "<b>💰 حساب من</b>\n\nفروش اشتراک فعال نیست."),
		t("wallet.currency", "انتخاب واحد", "شارژ با چند واحد ممکن است", "<b>➕ شارژ حساب</b>\n\nبا کدام واحد شارژ کنید؟"),
		t("wallet.topup", "انتخاب مبلغ", "دکمهٔ «شارژ حساب»",
			"<b>➕ شارژ حساب</b>\n\nمبلغ را انتخاب کنید یا مبلغ دلخواه بنویسید.\nکمترین: {min}\nبیشترین: {max}", low, high),
		require(t("wallet.ask_amount", "مبلغ دلخواه", "دکمهٔ «مبلغ دلخواه»", "<b>➕ مبلغ شارژ</b>\n\nمبلغ را به {unit} بنویسید.", words("unit", "واحد پول", "تومان", 20)), "unit"),
		t("wallet.bought", "خرید انجام شد", "پس از خرید از موجودی",
			"<b>✅ خرید انجام شد</b>\n\nخرید: {item}\nپرداخت‌شده: {amount}\nموجودی باقی‌مانده: {balance}", thing, amount, balance),
		t("wallet.buy", "تأیید خرید", "پیش از خرید یک مجموعه یا قسمت", "<b>💳 {item}</b>\n\nمبلغ: {amount}", thing, amount),
		require(t("wallet.topped", "حساب شارژ شد", "شارژ تأیید شد", "<b>✅ حساب شما شارژ شد</b>\n\nمبلغ: {amount}\nموجودی: {balance}", amount, balance), "amount"),
		t("wallet.history", "عنوان تاریخچه", "بالای آخرین تغییرهای موجودی", "<b>آخرین تغییرها</b>"),
		t("wallet.balance_line", "موجودی زیر خرید", "زیر صفحهٔ تأیید خرید", "موجودی حساب: {balance}", balance),
		t("wallet.short", "موجودی کم است", "موجودی برای خرید کافی نیست", "⚠️ موجودی کافی نیست؛ {amount} کم دارید.", amount),
		t("wallet.includes_series", "خرید کل مجموعه شامل", "زیر خرید کل مجموعه", "شامل: همهٔ قسمت‌ها، با قسمت‌های بعدی"),
		t("wallet.includes_episode", "خرید قسمت شامل", "زیر خرید یک قسمت", "شامل: همین قسمت"),
		t("wallet.pick_method", "راهنمای انتخاب روش", "زیر خرید، وقتی روش پرداخت هست", "روش پرداخت را انتخاب کنید."),
		t("wallet.no_method", "روش پرداختی نیست", "برای این مبلغ روشی فعال نیست", "⚠️ روش پرداختی برای این مبلغ فعال نیست."),
		t("wallet.not_number", "مبلغ عدد نیست", "مبلغ دلخواه نادرست", "⚠️ مبلغ را فقط با عدد بنویسید."),
		t("wallet.out_of_range", "مبلغ خارج از بازه", "مبلغ دلخواه کم یا زیاد", "⚠️ مبلغ باید بین {min} و {max} باشد.", low, high),
		require(t("wallet.discounted", "خط تخفیف", "خریدی که کد تخفیف دارد", "قیمت: {price}\nتخفیف ({code}): {discount}",
			money("price", "قیمت پیش از تخفیف", "180,000 تومان"), exact("code", "کد تخفیف", "NOWRUZ", 64),
			money("discount", "مقدار تخفیف", "30,000 تومان")), "discount"),
		t("wallet.returned", "بازگشت وجه", "پولی به حساب برگشت", "مبلغ {amount} به حساب شما برگشت ({subject}).", amount, subject),
	}
}
