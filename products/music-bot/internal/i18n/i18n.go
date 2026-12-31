package i18n

import "fmt"

var texts = map[string]map[string]string{
	"fa": {
		"welcome": "🎵 اسم آهنگ، خواننده یا تکه‌ای از متن را بفرست تا پیدایش کنم.",
		"search":  "🔎 جست‌وجو", "chart": "🔥 پرتکرارها", "new": "🆕 تازه‌ها",
		"favorites": "❤️ علاقه‌مندی‌ها", "playlists": "🎧 پلی‌لیست‌ها",
		"history": "🕘 تاریخچه", "back": "↩️ بازگشت", "home": "🏠 خانه",
		"retry": "🔄 تلاش مجدد", "lyrics": "📝 متن آهنگ", "share": "↗️ اشتراک",
		"similar": "🎶 مشابه‌ها", "follow": "➕ دنبال‌کردن خواننده",
		"private_label": "آرشیو این ربات", "central_label": "آرشیو مرکزی",
		"not_found": "چیزی پیدا نشد. اسم خواننده یا تکه‌ای از متن را امتحان کن.",
		"quota":     "سقف امروز این ربات تمام شده است. فردا دوباره امتحان کن.",
		"error":     "مشکلی پیش آمد. دوباره تلاش کن.",
		"results":   "نتیجه‌ها:", "added_fav": "به علاقه‌مندی‌ها اضافه شد ✅",
		"removed_fav": "از علاقه‌مندی‌ها حذف شد.",
		"heard":       "شنیدم: «%s»", "voice_hint": "🎙 ویس بفرست: اسم آهنگ یا متن را بگو، یا خود آهنگ را پخش کن. زمزمه سخت‌تر پیدا می‌شود.",
		"recognizer_off": "تشخیص از روی صدای آهنگ هنوز فعال نیست؛ اسم یا متن را بگو یا تایپ کن.",
		"prev":           "▶️ قبلی", "next": "بعدی ◀️", "fav_add": "❤️ علاقه‌مندی",
		"search_prompt": "🔎 اسم آهنگ، خواننده یا تکه‌ای از متن را همین‌جا بفرست.",
		"chart_title":   "🔥 پرتکرارها:", "new_title": "🆕 تازه‌ها:",
		"fav_title": "❤️ علاقه‌مندی‌های تو:", "pl_title": "🎧 پلی‌لیست‌های تو:",
		"hist_title": "🕘 تاریخچه‌ی تو:", "empty_list": "اینجا هنوز چیزی نیست.",
		"stale":             "این دکمه قدیمی شده است؛ از خانه ادامه بده.",
		"share_unavailable": "لینک اشتراک برای این ربات هنوز فعال نیست.",
		"followed":          "دنبال‌کردن %s فعال شد ✅", "unfollowed": "دنبال‌کردن %s خاموش شد.",
		"no_lyrics":     "متن این آهنگ موجود نیست.",
		"playlist_line": "🎧 %s — %d آهنگ",
		"results_for":   "نتیجه‌ها برای «%s»:",
	},
	"en": {
		"welcome": "🎵 Send a song name, artist, or a line of the lyrics and I'll find it.",
		"search":  "🔎 Search", "chart": "🔥 Trending", "new": "🆕 New releases",
		"favorites": "❤️ Favorites", "playlists": "🎧 Playlists",
		"history": "🕘 History", "back": "⬅️ Back", "home": "🏠 Home",
		"retry": "🔄 Retry", "lyrics": "📝 Lyrics", "share": "↗️ Share",
		"similar": "🎶 Similar", "follow": "➕ Follow artist",
		"private_label": "This bot's archive", "central_label": "Central archive",
		"not_found": "Nothing found. Try the artist name or a line of the lyrics.",
		"quota":     "This bot's daily limit is reached. Try again tomorrow.",
		"error":     "Something went wrong. Please retry.",
		"results":   "Results:", "added_fav": "Added to favorites ✅",
		"removed_fav": "Removed from favorites.",
		"heard":       "I heard: \"%s\"", "voice_hint": "🎙 Send a voice: say the song name or lyrics, or play the song itself. Humming is harder to match.",
		"recognizer_off": "Recognition from the song audio is not enabled yet; say or type the name or lyrics.",
		"prev":           "⬅️ Prev", "next": "Next ➡️", "fav_add": "❤️ Favorite",
		"search_prompt": "🔎 Send a song name, artist, or a line of the lyrics here.",
		"chart_title":   "🔥 Trending:", "new_title": "🆕 New releases:",
		"fav_title": "❤️ Your favorites:", "pl_title": "🎧 Your playlists:",
		"hist_title": "🕘 Your history:", "empty_list": "Nothing here yet.",
		"stale":             "This button is outdated; continue from Home.",
		"share_unavailable": "Share links are not enabled for this bot yet.",
		"followed":          "Following %s ✅", "unfollowed": "Unfollowed %s.",
		"no_lyrics":     "Lyrics are not available for this track.",
		"playlist_line": "🎧 %s — %d tracks",
		"results_for":   "Results for \"%s\":",
	},
}

func T(lang, key string, args ...any) string {
	msg := ""
	if m, ok := texts[lang]; ok {
		msg = m[key]
	}
	if msg == "" {
		msg = texts["fa"][key]
	}
	if msg == "" {
		return key
	}
	if len(args) > 0 {
		return fmt.Sprintf(msg, args...)
	}
	return msg
}
