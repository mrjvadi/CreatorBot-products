package botcopy

import "github.com/mrjvadi/products/kit/bottext"

func browseTexts() []bottext.Text {
	return []bottext.Text{
		msg(groupBrowse, "text.search_prompt", "درخواست عبارت جستجو", "دکمهٔ جستجو",
			"<b>🔍 جستجو</b>\n\nنام یا بخشی از عنوان را بنویسید."),
		msg(groupBrowse, "text.search_short", "عبارت کوتاه", "عبارت کمتر از دو حرف", "<b>🔍 جستجو</b>\n\n⚠️ عبارت جستجو را دست‌کم دو حرف بنویسید."),
		msg(groupBrowse, "search.results", "عنوان نتیجه‌ها", "بالای نتیجهٔ جستجو", "<b>🔍 نتیجهٔ «{query}»</b>", words("query", "عبارت کاربر", "آموزش", 80)),
		msg(groupBrowse, "text.search_empty", "جستجو بی‌نتیجه", "چیزی پیدا نشد", "🔍 نتیجه‌ای پیدا نشد. کوتاه‌تر بنویسید."),
		msg(groupBrowse, "text.list_empty", "فهرست خالی", "فهرست‌های جدید و پربازدید خالی‌اند", "📭 موردی برای نمایش نیست."),
		msg(groupBrowse, "folder.root", "عنوان پوشه‌ها", "بالای فهرست پوشه‌ها", "<b>📁 پوشه‌ها</b>"),
		msg(groupBrowse, "folder.empty", "پوشهٔ خالی", "پوشه چیزی برای نمایش ندارد", "فعلاً چیزی برای نمایش نیست."),
		msg(groupBrowse, "folder.unavailable", "پوشه‌ها در دسترس نیست", "فهرست پوشه‌ها خوانده نشد", "فهرست پوشه‌ها در دسترس نیست."),
	}
}

func uploadTexts() []bottext.Text {
	limit := number("cap", "سقف روزانه", "5")
	size := number("mb", "حجم مجاز (مگابایت)", "50")
	code := exact("code", "کد فایل", "film-12", 64)
	t := func(key, title, when, def string, vars ...bottext.Var) bottext.Text {
		return msg(groupUpload, key, title, when, def, vars...)
	}
	return []bottext.Text{
		t("text.upload_prompt", "راهنمای ارسال", "دکمهٔ «ارسال فایل»",
			"<b>📤 فایلتان را بفرستید</b>\n\nبعد از تأیید ادمین، کد برایتان فرستاده می‌شود. امروز تا {cap} فایل می‌توانید بفرستید؛ هر فایل تا {mb} مگابایت.", limit, size),
		t("text.upload_received", "فایل رسید", "فایل در صف تأیید رفت", "✅ فایلتان رسید. تأیید که شد همین‌جا خبر می‌گیرید."),
		t("text.upload_duplicate", "فایل تکراری", "همان فایل دوباره فرستاده شد", "این فایل را قبلاً فرستاده‌اید و در انتظار تأیید است."),
		t("text.upload_banned", "منع ارسال", "کاربر از ارسال منع شده", "⛔ ارسال فایل برای شما مسدود شده است."),
		t("text.upload_kind", "نوع نامجاز", "نوع پیام پذیرفته نمی‌شود", "⚠️ این نوع فایل پذیرفته نمی‌شود. فایل، عکس، ویدیو یا صدا بفرستید."),
		t("text.upload_too_big", "حجم زیاد", "فایل بزرگ‌تر از حد است", "⚠️ حجمِ فایل از {mb} مگابایت بیشتر است. فایلِ کوچک‌تر بفرستید.", size),
		t("text.upload_no_size", "حجم نامشخص", "تلگرام حجم را نمی‌گوید",
			"حجم این فایل مشخص نیست و نمی‌توانم بپذیرمش. آن را به‌صورت فایل (document) بفرستید."),
		t("text.upload_quota", "سقف امروز", "سقف ارسال روزانه پر شده", "سقف ارسال امروز شما ({cap} فایل) پر شده است. فردا دوباره امتحان کنید.", limit),
		t("text.upload_full", "صف پر", "صف تأیید پر است", "صف تأیید الان پر است. کمی بعد دوباره امتحان کنید."),
		t("text.upload_join", "عضویت پیش از ارسال", "فرستنده عضو کانال‌ها نیست",
			"برای ارسال فایل، اول عضو کانال‌های زیر شوید و بعد دوباره فایل را بفرستید:"),
		require(t("text.upload_approved", "تأیید فایل", "ادمین فایل را تأیید کرد", "✅ فایلتان تأیید شد.\nکد: <code>{code}</code>\n{link}",
			code, line("link", "خط لینک", "لینک: https://t.me/bot?start=film-12", 200)), "code"),
		t("text.upload_rejected", "رد فایل", "ادمین فایل را رد کرد", "⚠️ فایلتان رد شد.\n{reason}", line("reason", "خط دلیل", "دلیل: تکراری", 80)),
	}
}

func seriesTexts() []bottext.Text {
	title := words("title", "نام مجموعه", "آموزش عکاسی", 120)
	t := func(key, name, when, def string, vars ...bottext.Var) bottext.Text {
		return msg(groupSeries, key, name, when, def, vars...)
	}
	return []bottext.Text{
		t("series.list", "فهرست مجموعه‌ها", "دکمهٔ مجموعه‌ها", "<b>🎬 مجموعه‌ها</b>\n\nیکی را انتخاب کنید."),
		t("series.none", "مجموعه‌ای نیست", "هنوز مجموعه‌ای ساخته نشده", "<b>🎬 مجموعه‌ها</b>\n\nهنوز مجموعه‌ای نیست."),
		require(t("series.page", "صفحهٔ مجموعه", "باز کردن یک مجموعه", "<b>🎬 {title}</b>", title), "title"),
		t("series.owned", "مجموعه خریده‌شده", "کاربر کل مجموعه را دارد", "✅ این مجموعه کامل برای شماست؛ قسمت‌های تازه خودکار اضافه می‌شوند."),
		t("series.no_episodes", "بدون قسمت", "مجموعه هنوز قسمتی ندارد", "هنوز قسمتی اضافه نشده است."),
		t("series.count", "تعداد قسمت‌ها", "زیر صفحهٔ مجموعه", "قسمت‌ها: {count}", number("count", "تعداد", "12")),
		t("series.price_free", "قیمت رایگان", "زیر صفحهٔ مجموعهٔ رایگان", "قیمت: رایگان"),
		t("series.price_whole", "قیمت کل مجموعه", "زیر صفحهٔ مجموعهٔ پولی", "کل مجموعه: {amount} (با قسمت‌های بعدی)", amount),
		t("series.price_episode", "قیمت هر قسمت", "زیر صفحهٔ مجموعهٔ پولی", "هر قسمت: {amount}", amount),
		t("series.section_new", "بخش قسمت‌های جدید", "دکمهٔ «جدید»", "<b>🎬 {title}</b>\n\n<b>🆕 جدید</b> · {page}", title, words("page", "صفحه", "صفحهٔ 1 از 2", 40)),
		t("series.section_owned", "بخش خریداری‌شده", "دکمهٔ «خریداری‌شده»", "<b>🎬 {title}</b>\n\n<b>✅ خریداری‌شده</b> · {page}", title, words("page", "صفحه", "صفحهٔ 1 از 2", 40)),
		t("series.section_empty", "بخش خالی", "بخشی که قسمتی ندارد", "موردی نیست."),
		t("series.gone", "مجموعه حذف‌شده", "مجموعه دیگر نیست", "⚠️ این مجموعه دیگر نیست."),
		t("series.not_for_sale", "فروشی نیست", "قسمت قیمت ندارد", "⚠️ این مورد الان برای فروش نیست."),
		require(t("series.new_episode", "قسمت تازه", "به خریدار کل مجموعه، وقتی قسمت تازه می‌آید",
			"<b>🆕 قسمت تازه</b>\n\n{title} · {episode}", title, words("episode", "نام قسمت", "قسمت 3", 120)), "title"),
	}
}
