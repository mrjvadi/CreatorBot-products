// Package i18n متن‌های کاربررو به فارسی و انگلیسی است؛ هیچ متن هاردکد
// تک‌زبانه‌ای در مسیر کاربر نیست و هر دو زبان هم‌سطح‌اند. در استقرار این
// جدول به kit/lang و kit/bottext وصل می‌شود تا مالک متن‌ها را ویرایش کند.
package i18n

import "fmt"

// Lang کد زبان پشتیبانی‌شده.
type Lang string

const (
	Fa Lang = "fa"
	En Lang = "en"
)

// Normalize هر کد ناشناخته را fail-safe به فارسی (زبان پیش‌فرض محصول) می‌برد،
// مگر اینکه صریحاً en باشد.
func Normalize(code string) Lang {
	if code == "en" {
		return En
	}
	return Fa
}

// Key کلید متن.
type Key string

const (
	Welcome         Key = "welcome"
	CampaignCard    Key = "campaign_card"
	JoinWall        Key = "join_wall"
	Joined          Key = "joined"
	AlreadyJoined   Key = "already_joined"
	InviteLink      Key = "invite_link"
	MyScore         Key = "my_score"
	Leaderboard     Key = "leaderboard"
	LeaderboardRow  Key = "leaderboard_row"
	NoCampaign      Key = "no_campaign"
	CampaignEnded   Key = "campaign_ended"
	NotMemberYet    Key = "not_member_yet"
	CheckFailed     Key = "check_failed"
	RateLimited     Key = "rate_limited"
	StaleMenu       Key = "stale_menu"
	Forbidden       Key = "forbidden"
	InviteEarned    Key = "invite_earned"
	InviteConfirmed Key = "invite_confirmed"
	InviteRevoked   Key = "invite_revoked"
	WinnersTitle    Key = "winners_title"
	YouWon          Key = "you_won"
	ClaimDone       Key = "claim_done"
	ClaimExpired    Key = "claim_expired"
	ConfirmAction   Key = "confirm_action"
	Cancelled       Key = "cancelled"
	SettingsTitle   Key = "settings_title"
	EmptyList       Key = "empty_list"
	AdFooter        Key = "ad_footer"
	CampaignsTitle  Key = "campaigns_title"

	BtnJoin        Key = "btn_join"
	BtnCheckJoin   Key = "btn_check_join"
	BtnMyScore     Key = "btn_my_score"
	BtnLeaderboard Key = "btn_leaderboard"
	BtnInvite      Key = "btn_invite"
	BtnShare       Key = "btn_share"
	BtnBack        Key = "btn_back"
	BtnHome        Key = "btn_home"
	BtnCancel      Key = "btn_cancel"
	BtnConfirm     Key = "btn_confirm"
	BtnRetry       Key = "btn_retry"
	BtnPrev        Key = "btn_prev"
	BtnNext        Key = "btn_next"
	BtnClaim       Key = "btn_claim"
	BtnSettings    Key = "btn_settings"
	BtnCampaigns   Key = "btn_campaigns"
	Participant    Key = "participant"
	ClaimPending   Key = "claim_pending"
	NotJoinedYet   Key = "not_joined_yet"
	Yes            Key = "yes_word"
	No             Key = "no_word"
)

var texts = map[Lang]map[Key]string{
	Fa: {
		Welcome:         "🎁 قرعه‌کشی رایگان کانال\nشرکت هیچ پولی نمی‌خواهد؛ جایزه را خود برگزارکننده می‌دهد.\nقدم اول: «دیدن کمپین‌های فعال» را بزن و کمپین را انتخاب کن.",
		CampaignCard:    "🎁 %s\n\n🏆 جایزه: %s (تحویل با برگزارکننده است)\n👥 شرکت‌کننده تا حالا: %d\n⏳ پایان شرکت: %s\n\nبرای شرکت: عضو کانال‌های شرطی شو، بعد «شرکت در قرعه‌کشی» را بزن. شرکت رایگان است.",
		JoinWall:        "قدم 1: در این کانال‌ها عضو شو (هر دکمه یک کانال):\nقدم 2: برگرد و «شرکت در قرعه‌کشی» را بزن.",
		Joined:          "✅ شرکتت ثبت شد؛ در قرعه هستی.\n🎟 بلیت پایه تو: %d\n\nدوست دعوت کنی بلیت اضافه می‌گیری. امتیاز دعوت اول «در انتظار» است؛ اگر دوستت عضو کانال‌ها بماند، بعد از 72 ساعت قطعی می‌شود. اگر زود خارج شود، آن امتیاز باطل می‌شود.",
		AlreadyJoined:   "قبلاً در این کمپین شرکت کرده‌ای و در قرعه هستی؛ دوباره شرکت لازم نیست. امتیاز و لینک دعوتت را از دکمه‌های زیر ببین.",
		InviteLink:      "🔗 لینک دعوت اختصاصی تو:\n%s\n\nهر دوست که با این لینک شرکت کند و عضو کانال‌های شرطی بماند، برایت بلیت اضافه می‌سازد؛ امتیازش بعد از 72 ساعت ماندگاری قطعی می‌شود.",
		MyScore:         "🎟 امتیاز تو\n✅ قطعی (در قرعه حساب می‌شود): %d\n⏳ در انتظار ماندگاری دوست‌ها: %d\n🏅 رتبه: %d از %d",
		Leaderboard:     "🏆 برترین‌های این کمپین (فقط امتیاز قطعی)",
		LeaderboardRow:  "%d. %s — %d بلیت",
		NoCampaign:      "فعلاً کمپین فعالی نیست؛ چیزی برای شرکت وجود ندارد. کمی بعد دوباره سر بزن.",
		CampaignEnded:   "این کمپین تمام شده و دیگر شرکت نمی‌گیرد. کمپین‌های فعال را از دکمه زیر ببین.",
		NotMemberYet:    "هنوز عضو همه کانال‌های شرطی نیستی، پس شرکت ثبت نشد.\nدر کانال‌ها عضو شو، برگرد و «عضو شدم، بررسی کن» را بزن. اگر با لینک دعوت آمده‌ای، امتیاز دعوت‌کننده از دست نمی‌رود.",
		CheckFailed:     "الان بررسی عضویت ممکن نیست؛ شرکتت ثبت نشد و چیزی از دست نرفت. چند لحظه بعد دوباره تلاش کن.",
		RateLimited:     "کمی آهسته‌تر 🙂 حدود %d ثانیه دیگر دوباره تلاش کنید.",
		StaleMenu:       "این منو قدیمی است و دیگر کار نمی‌کند. از خانه ادامه بده؛ شرکت و امتیازت سر جایش است.",
		Forbidden:       "به این بخش دسترسی نداری. اگر فکر می‌کنی اشتباه شده، از خانه دوباره شروع کن.",
		InviteEarned:    "🎉 یک دوست با لینک تو شرکت کرد.\n+%d بلیت در انتظار ماندگاری؛ اگر عضو کانال‌ها بماند، بعد از 72 ساعت قطعی می‌شود.",
		InviteConfirmed: "✅ امتیاز دعوتت قطعی شد: +%d بلیت. این بلیت‌ها در قرعه حساب می‌شوند.",
		InviteRevoked:   "امتیاز یک دعوت باطل شد، چون دوستت از کانال شرطی خارج شد. بلیت‌های قطعی دیگرت سر جایشان است.",
		WinnersTitle:    "🏆 برنده‌های «%s» مشخص شدند:",
		YouWon:          "🎉 تبریک، برنده شدی!\n🏆 جایزه: %s\n\nبرای گرفتن جایزه تا %s «ادعای جایزه» را بزن و عضو کانال‌های شرطی بمان. تحویل جایزه با برگزارکننده است.",
		ClaimDone:       "✅ ادعای جایزه‌ات ثبت شد. برگزارکننده برای تحویل جایزه با تو هماهنگ می‌کند؛ لازم نیست دوباره ادعا کنی.",
		ClaimExpired:    "مهلت ادعای جایزه تمام شد و جایزه به برنده جایگزین رسید. در کمپین‌های بعدی دوباره شرکت کن.",
		ConfirmAction:   "⚠️ %s\nمطمئن هستی؟ این کار برگشت‌پذیر نیست؛ اگر مطمئن نیستی «لغو» را بزن.",
		Cancelled:       "لغو شد؛ چیزی عوض نشد.",
		SettingsTitle:   "⚙️ تنظیمات قرعه‌کشی",
		EmptyList:       "فعلاً موردی اینجا نیست.",
		AdFooter:        "\n\n— %s",
		CampaignsTitle:  "🎁 کمپین‌های فعال\nیکی را انتخاب کن؛ شرکت رایگان است و جایزه با برگزارکننده است.",

		BtnJoin: "🎁 شرکت در قرعه‌کشی (رایگان)", BtnCheckJoin: "✅ عضو شدم، بررسی کن", BtnMyScore: "🎟 امتیاز و رتبه من",
		BtnLeaderboard: "🏆 برترین‌ها", BtnInvite: "🔗 لینک دعوت من", BtnShare: "📤 فرستادن برای دوست‌ها",
		BtnBack: "↩️ بازگشت", BtnHome: "🏠 منوی اصلی", BtnCancel: "✖️ لغو", BtnConfirm: "✅ بله، انجام شود",
		BtnRetry: "🔄 تلاش دوباره", BtnPrev: "▶️ قبلی", BtnNext: "بعدی ◀️", BtnClaim: "🏆 ادعای جایزه من",
		BtnSettings: "⚙️ تنظیمات", BtnCampaigns: "🎁 دیدن کمپین‌های فعال",
		Participant: "شرکت‌کننده", NotJoinedYet: "هنوز در این کمپین شرکت نکرده‌ای، پس امتیاز و رتبه‌ای نداری.\nاول «شرکت در قرعه‌کشی» را بزن؛ شرکت رایگان است.", Yes: "بله", No: "خیر", ClaimPending: "🏆 برنده شده‌ای و جایزه‌ات هنوز ادعا نشده است. تا پایان مهلت با دکمه ادعا آن را بگیر.",
	},
	En: {
		Welcome:         "🎁 Free channel giveaway\nEntry costs nothing; the organizer provides the prize.\nFirst step: tap “See active campaigns” and pick one.",
		CampaignCard:    "🎁 %s\n\n🏆 Prize: %s (delivered by the organizer)\n👥 Participants so far: %d\n⏳ Entry closes: %s\n\nTo enter: join the required channels, then tap “Join giveaway”. Entry is free.",
		JoinWall:        "Step 1: join these channels (one button per channel):\nStep 2: come back and tap “Join giveaway”.",
		Joined:          "✅ You are in the draw.\n🎟 Your base tickets: %d\n\nInviting friends earns extra tickets. Invite points start as “pending”; if your friend stays in the channels, they confirm after 72 hours. If they leave early, those points are revoked.",
		AlreadyJoined:   "You already entered this campaign and are in the draw; no need to join again. See your score and invite link below.",
		InviteLink:      "🔗 Your personal invite link:\n%s\n\nEvery friend who enters through it and stays in the required channels earns you extra tickets; points confirm after 72 hours of staying.",
		MyScore:         "🎟 Your score\n✅ Confirmed (counts in the draw): %d\n⏳ Waiting for friends to stay: %d\n🏅 Rank: %d of %d",
		Leaderboard:     "🏆 Top of this campaign (confirmed points only)",
		LeaderboardRow:  "%d. %s — %d tickets",
		NoCampaign:      "No active campaign right now; there is nothing to enter. Check back later.",
		CampaignEnded:   "This campaign has ended and no longer takes entries. See active campaigns below.",
		NotMemberYet:    "You are not in all required channels yet, so entry was not recorded.\nJoin the channels, come back and tap “I joined, check”. If you came via an invite link, the inviter's credit is kept.",
		CheckFailed:     "Membership check is unavailable right now; entry was not recorded and nothing was lost. Try again in a moment.",
		RateLimited:     "A little slower 🙂 Try again in about %d seconds.",
		StaleMenu:       "This menu is old and no longer works. Continue from Home; your entry and score are intact.",
		Forbidden:       "You do not have access to this section. If that seems wrong, start again from Home.",
		InviteEarned:    "🎉 A friend entered through your link.\n+%d tickets pending; if they stay in the channels, points confirm after 72 hours.",
		InviteConfirmed: "✅ Your invite points are confirmed: +%d tickets. They count in the draw.",
		InviteRevoked:   "Invite points were revoked because your friend left a required channel. Your other confirmed tickets are untouched.",
		WinnersTitle:    "🏆 Winners of “%s”:",
		YouWon:          "🎉 Congratulations, you won!\n🏆 Prize: %s\n\nTap “Claim prize” by %s and stay in the required channels. The organizer delivers the prize.",
		ClaimDone:       "✅ Your prize claim is recorded. The organizer will arrange delivery with you; no need to claim again.",
		ClaimExpired:    "The claim window ended and the prize went to an alternate winner. Join the next campaigns.",
		ConfirmAction:   "⚠️ %s\nAre you sure? This cannot be undone; if unsure, tap Cancel.",
		Cancelled:       "Cancelled; nothing changed.",
		SettingsTitle:   "⚙️ Giveaway settings",
		EmptyList:       "Nothing here yet.",
		AdFooter:        "\n\n— %s",
		CampaignsTitle:  "🎁 Active campaigns\nPick one; entry is free and the organizer provides the prize.",

		BtnJoin: "🎁 Join giveaway (free)", BtnCheckJoin: "✅ I joined, check", BtnMyScore: "🎟 My score & rank",
		BtnLeaderboard: "🏆 Leaderboard", BtnInvite: "🔗 My invite link", BtnShare: "📤 Send to friends",
		BtnBack: "↩️ Back", BtnHome: "🏠 Main menu", BtnCancel: "✖️ Cancel", BtnConfirm: "✅ Yes, do it",
		BtnRetry: "🔄 Retry", BtnPrev: "◀️ Prev", BtnNext: "Next ▶️", BtnClaim: "🏆 Claim my prize",
		BtnSettings: "⚙️ Settings", BtnCampaigns: "🎁 See active campaigns",
		Participant: "Participant", NotJoinedYet: "You have not entered this campaign yet, so you have no score or rank.\nTap “Join giveaway” first; entry is free.", Yes: "yes", No: "no", ClaimPending: "🏆 You won and your prize is still unclaimed. Claim it before the deadline.",
	},
}

// T متن را با جای‌گذاری برمی‌گرداند؛ کلید گمشده به‌جای خالی، خود کلید را نشان
// می‌دهد تا در تست و بازبینی دیده شود (نه سکوت).
func T(lang Lang, key Key, args ...any) string {
	s, ok := texts[lang][key]
	if !ok {
		s, ok = texts[Fa][key]
		if !ok {
			return string(key)
		}
	}
	if len(args) == 0 {
		return s
	}
	return fmt.Sprintf(s, args...)
}

// Keys همه کلیدها برای تست کامل‌بودن هر دو زبان.
func Keys() []Key {
	seen := map[Key]bool{}
	var out []Key
	for _, m := range texts {
		for k := range m {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	return out
}

// Has می‌گوید متن در آن زبان هست یا نه.
func Has(lang Lang, key Key) bool { _, ok := texts[lang][key]; return ok }
