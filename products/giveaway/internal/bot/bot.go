// Package bot لایه تلگرام است و استاندارد UX پلتفرم را پیاده می‌کند:
//
//   - ناوبری، صفحه‌بندی، برگشت و تغییر وضعیت همان صفحه با ویرایش همان پیام؛
//     نتیجه ماندگار (لینک دعوت، اعلام برنده، ادعای جایزه) با پیام جدید.
//   - answerCallbackQuery بلافاصله، قبل از هر کار سنگین؛ دابل‌تپ بی‌اثر.
//   - callback امضاشده با انقضا و بسته به کاربر؛ callback جعلی/قدیمی عمل نمی‌کند.
//   - مالکیت و instance در هر callback چک می‌شود؛ rate limit روی چک عضویت و کلیک.
//   - ایموجی پریمیوم و رنگ/استایل دکمه اگر API پشتیبانی کند، با fallback امن.
//   - نسخه رایگان تبلیغ پلتفرم دارد (بدون برچسب «اجباری»)؛ پولی فقط با تأیید مالک.
package bot

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/giveaway/internal/domain"
	"github.com/mrjvadi/products/giveaway/internal/i18n"
	"github.com/mrjvadi/products/giveaway/internal/platform"
	"github.com/mrjvadi/products/giveaway/internal/ratelimit"
	"github.com/mrjvadi/products/giveaway/internal/service"
	"github.com/mrjvadi/products/giveaway/internal/store"
)

// Update زیرمجموعه آپدیت تلگرام که این ربات لازم دارد (آداپتور tg آن را پر می‌کند).
type Update struct {
	UpdateID     int64
	ChatID       int64
	UserID       int64
	DisplayName  string
	IsBot        bool
	LangCode     string // کد زبان تلگرام کاربر
	Text         string // برای پیام متنی مثل /start
	CallbackID   string
	CallbackData string
	MessageID    int64 // پیام دکمه‌ای که کلیک شده
}

// Bot هندلر آپدیت‌های یک instance.
type Bot struct {
	InstanceID string
	Svc        *service.Service
	Store      store.Store
	TG         platform.Telegram
	Secret     []byte // کلید امضای callback؛ از secretbox پلتفرم می‌آید، لاگ نمی‌شود
	Clock      platform.Clock
	// AdText متن تبلیغ پلتفرم/شبکه؛ در استقرار از ads-bot می‌آید.
	AdText string
	// PremiumIcon شناسه ایموجی سفارشی عنوان‌ها برای ربات Premium.
	PremiumIcon string

	limiter *ratelimit.Limiter
	seen    map[int64]bool
	pending map[string]string // کد دعوت نشست کاربر تا کلیک شرکت
}

func (b *Bot) now() time.Time {
	if b.Clock != nil {
		return b.Clock.Now()
	}
	return time.Now()
}

func (b *Bot) rate() *ratelimit.Limiter {
	if b.limiter == nil {
		b.limiter = ratelimit.New(20, time.Minute, b.now)
	}
	return b.limiter
}

func (b *Bot) instance() (*domain.Instance, error) {
	return b.Store.Instance(b.InstanceID)
}

func (b *Bot) lang(u Update, inst *domain.Instance) i18n.Lang {
	if u.LangCode != "" {
		return i18n.Normalize(u.LangCode)
	}
	return i18n.Normalize(inst.DefaultLang)
}

// Handle یک آپدیت را پردازش می‌کند. update تکراری dedupe می‌شود.
func (b *Bot) Handle(ctx context.Context, u Update) error {
	if b.seen == nil {
		b.seen = map[int64]bool{}
	}
	if u.UpdateID != 0 {
		if b.seen[u.UpdateID] {
			return nil
		}
		b.seen[u.UpdateID] = true
	}
	inst, err := b.instance()
	if err != nil {
		return err
	}
	if u.CallbackID != "" {
		return b.handleCallback(ctx, u, inst)
	}
	return b.handleText(ctx, u, inst)
}

func (b *Bot) handleText(ctx context.Context, u Update, inst *domain.Instance) error {
	lang := b.lang(u, inst)
	if strings.HasPrefix(u.Text, "/start") {
		parts := strings.Fields(u.Text)
		if len(parts) == 2 {
			// g_<campaign>_<code> یا g_<campaign>
			if cmpID, code, ok := parseStart(parts[1]); ok {
				return b.showCampaign(ctx, u, inst, lang, cmpID, code, 0)
			}
		}
		return b.send(ctx, u.ChatID, b.homeMessage(u, inst, lang))
	}
	return b.send(ctx, u.ChatID, b.homeMessage(u, inst, lang))
}

func parseStart(s string) (campaignID, code string, ok bool) {
	if !strings.HasPrefix(s, "g_") {
		return "", "", false
	}
	rest := s[2:]
	// قالب: g_<campaign> یا g_<campaign>_<code>؛ هیچ‌کدام زیرخط داخلی ندارند.
	i := strings.LastIndex(rest, "_")
	if i < 0 {
		return rest, "", rest != ""
	}
	return rest[:i], rest[i+1:], true
}

// --- callback امضاشده ---

const callbackTTL = 30 * time.Minute

// sign داده callback کوتاه، بدون داده حساس و با انقضا می‌سازد:
// action.campaign.page.exp.sig — امضا به instance و کاربر بسته است.
func (b *Bot) sign(userID int64, action, campaignID string, page int) string {
	return b.signUntil(userID, action, campaignID, page, b.now().Add(callbackTTL))
}

// signUntil mints a callback expiring at a given time. The claim button
// uses the claim deadline itself, so it never dies before the prize does.
func (b *Bot) signUntil(userID int64, action, campaignID string, page int, until time.Time) string {
	base := fmt.Sprintf("%s.%s.%d.%d", action, campaignID, page, until.Unix())
	return base + "." + b.mac(userID, base)
}

// pendingClaim returns the user's still-claimable prize, if any.
func (b *Bot) pendingClaim(userID int64, campaignID string) *domain.Claim {
	for _, c := range b.Svc.Campaigns(b.InstanceID) {
		if campaignID != "" && c.ID != campaignID {
			continue
		}
		for _, cl := range b.Store.Claims(b.InstanceID, c.ID) {
			if cl.TelegramID == userID && cl.Status == "pending" && !b.now().After(cl.Deadline) {
				return cl
			}
		}
	}
	return nil
}

// claimButton is a fresh claim button valid until the claim deadline.
func (b *Bot) claimButton(u Update, lang i18n.Lang, cl *domain.Claim) platform.Button {
	return platform.Button{Text: i18n.T(lang, i18n.BtnClaim), Style: "success",
		CallbackData: b.signUntil(u.UserID, "claim", cl.CampaignID, 0, cl.Deadline)}
}

func (b *Bot) mac(userID int64, base string) string {
	m := hmac.New(sha256.New, b.Secret)
	fmt.Fprintf(m, "%s|%d|%s", b.InstanceID, userID, base)
	return hex.EncodeToString(m.Sum(nil))[:16]
}

type callback struct {
	action, campaignID string
	page               int
}

func (b *Bot) verify(userID int64, data string) (callback, bool) {
	parts := strings.Split(data, ".")
	if len(parts) != 5 {
		return callback{}, false
	}
	base := strings.Join(parts[:4], ".")
	if !hmac.Equal([]byte(parts[4]), []byte(b.mac(userID, base))) {
		return callback{}, false
	}
	exp, err := strconv.ParseInt(parts[3], 10, 64)
	if err != nil || b.now().Unix() > exp {
		return callback{}, false // توکن منقضی
	}
	page, _ := strconv.Atoi(parts[2])
	return callback{action: parts[0], campaignID: parts[1], page: page}, true
}

func (b *Bot) handleCallback(ctx context.Context, u Update, inst *domain.Instance) error {
	lang := b.lang(u, inst)
	// پاسخ فوری به کلیک، قبل از هر کار سنگین.
	_ = b.TG.AnswerCallback(ctx, u.CallbackID, "")
	cb, ok := b.verify(u.UserID, u.CallbackData)
	if !ok {
		// Expired claim button: if the prize is still claimable, hand back
		// a fresh claim button instead of a dead stale menu (jury P0).
		if parts := strings.Split(u.CallbackData, "."); len(parts) == 5 && parts[0] == "claim" {
			if cl := b.pendingClaim(u.UserID, parts[1]); cl != nil {
				return b.edit(ctx, u, platform.Message{
					Text: i18n.T(lang, i18n.ClaimPending),
					Buttons: [][]platform.Button{
						{b.claimButton(u, lang, cl)},
						{b.btn(u, lang, i18n.BtnHome, "home", "", 0, "")},
					},
				})
			}
		}
		// callback جعلی یا قدیمی: هیچ عملی انجام نمی‌شود، فقط راه خروج.
		return b.edit(ctx, u, platform.Message{
			Text:    i18n.T(lang, i18n.StaleMenu),
			Buttons: [][]platform.Button{{{Text: i18n.T(lang, i18n.BtnHome), CallbackData: b.sign(u.UserID, "home", "", 0)}}},
		})
	}
	if ok, wait := b.rate().Allow(fmt.Sprintf("%s:%d", b.InstanceID, u.UserID)); !ok {
		return b.edit(ctx, u, platform.Message{
			Text:    i18n.T(lang, i18n.RateLimited, int(wait.Seconds())+1),
			Buttons: [][]platform.Button{{{Text: i18n.T(lang, i18n.BtnHome), CallbackData: b.sign(u.UserID, "home", "", 0)}}},
		})
	}
	switch cb.action {
	case "home":
		return b.edit(ctx, u, b.homeMessage(u, inst, lang))
	case "list":
		return b.edit(ctx, u, b.campaignListMessage(u, inst, lang, cb.page))
	case "view":
		return b.showCampaignEdit(ctx, u, inst, lang, cb.campaignID, "")
	case "join":
		return b.join(ctx, u, inst, lang, cb.campaignID, "")
	case "score":
		return b.edit(ctx, u, b.scoreMessage(u, lang, cb.campaignID))
	case "board":
		return b.edit(ctx, u, b.boardMessage(u, lang, cb.campaignID, cb.page))
	case "invite":
		return b.sendInvite(ctx, u, inst, lang, cb.campaignID)
	case "claim":
		return b.claim(ctx, u, lang, cb.campaignID)
	case "settings":
		if u.UserID != inst.OwnerID {
			return b.edit(ctx, u, b.homeMessage(u, inst, lang))
		}
		return b.edit(ctx, u, b.settingsMessage(u, inst, lang))
	default:
		return b.edit(ctx, u, platform.Message{Text: i18n.T(lang, i18n.StaleMenu),
			Buttons: [][]platform.Button{{{Text: i18n.T(lang, i18n.BtnHome), CallbackData: b.sign(u.UserID, "home", "", 0)}}}})
	}
}

// --- صفحه‌ها ---

func (b *Bot) btn(u Update, lang i18n.Lang, key i18n.Key, action, campaignID string, page int, style string) platform.Button {
	btn := platform.Button{Text: i18n.T(lang, key), CallbackData: b.sign(u.UserID, action, campaignID, page), Style: style}
	return btn
}

func (b *Bot) withAd(inst *domain.Instance, lang i18n.Lang, text string) string {
	plan := inst.EffectivePlan(b.now())
	show := false
	if domain.LimitsFor(plan).PlatformAds {
		show = true // رایگان: تبلیغ پلتفرم، بدون برچسب «اجباری»
	} else if inst.AdsApproved {
		show = true // پولی: فقط با تأیید مالک
	}
	if show && b.AdText != "" {
		return text + i18n.T(lang, i18n.AdFooter, b.AdText)
	}
	return text
}

func (b *Bot) homeMessage(u Update, inst *domain.Instance, lang i18n.Lang) platform.Message {
	rows := [][]platform.Button{}
	if cl := b.pendingClaim(u.UserID, ""); cl != nil {
		rows = append(rows, []platform.Button{b.claimButton(u, lang, cl)})
	}
	rows = append(rows, []platform.Button{b.btn(u, lang, i18n.BtnCampaigns, "list", "", 0, "primary")})
	if u.UserID == inst.OwnerID {
		rows = append(rows, []platform.Button{b.btn(u, lang, i18n.BtnSettings, "settings", "", 0, "")})
	}
	text := i18n.T(lang, i18n.Welcome)
	if inst.Settings.WelcomeText != "" {
		text = inst.Settings.WelcomeText
	}
	return platform.Message{Text: b.withAd(inst, lang, text), Buttons: rows}
}

const pageSize = 8

func (b *Bot) campaignListMessage(u Update, inst *domain.Instance, lang i18n.Lang, page int) platform.Message {
	var active []*domain.Campaign
	for _, c := range b.Svc.Campaigns(b.InstanceID) {
		if c.Status == domain.StatusActive {
			active = append(active, c)
		}
	}
	if len(active) == 0 {
		return platform.Message{Text: i18n.T(lang, i18n.NoCampaign),
			Buttons: [][]platform.Button{{{Text: i18n.T(lang, i18n.BtnBack), CallbackData: b.sign(u.UserID, "home", "", 0)}}}}
	}
	start := page * pageSize
	if start >= len(active) {
		start = 0
		page = 0
	}
	end := min(start+pageSize, len(active))
	var rows [][]platform.Button
	for _, c := range active[start:end] {
		rows = append(rows, []platform.Button{{Text: "🎁 " + c.Title, CallbackData: b.sign(u.UserID, "view", c.ID, 0)}})
	}
	var nav []platform.Button
	if page > 0 {
		nav = append(nav, b.btn(u, lang, i18n.BtnPrev, "list", "", page-1, ""))
	}
	if end < len(active) {
		nav = append(nav, b.btn(u, lang, i18n.BtnNext, "list", "", page+1, ""))
	}
	if len(nav) > 0 {
		rows = append(rows, nav)
	}
	rows = append(rows, []platform.Button{b.btn(u, lang, i18n.BtnBack, "home", "", 0, "")})
	return platform.Message{Text: i18n.T(lang, i18n.CampaignsTitle), Buttons: rows}
}

func (b *Bot) campaignMessage(u Update, inst *domain.Instance, lang i18n.Lang, c *domain.Campaign, inviteCode string) platform.Message {
	participants := len(b.Svc.Participants(b.InstanceID, c.ID))
	text := i18n.T(lang, i18n.CampaignCard, c.Title, c.PrizeText, participants, c.EndsAt.Format("2006-01-02 15:04"))
	rows := [][]platform.Button{}
	if cl := b.pendingClaim(u.UserID, c.ID); cl != nil {
		rows = append(rows, []platform.Button{b.claimButton(u, lang, cl)})
	}
	rows = append(rows, []platform.Button{b.btn(u, lang, i18n.BtnJoin, "join", c.ID, 0, "success")})
	rows = append(rows,
		[]platform.Button{b.btn(u, lang, i18n.BtnLeaderboard, "board", c.ID, 0, ""), b.btn(u, lang, i18n.BtnMyScore, "score", c.ID, 0, "")},
		[]platform.Button{b.btn(u, lang, i18n.BtnBack, "list", "", 0, "")})
	// دیوار عضویت: هر کانال شرطی یک ردیف جدا (عنوان بلند بریده نمی‌شود).
	var wall [][]platform.Button
	for _, ch := range c.Channels {
		if ch.InviteLink != "" {
			wall = append(wall, []platform.Button{{Text: "📢 عضویت در " + ch.Title, URL: ch.InviteLink}})
		}
	}
	if len(wall) > 0 {
		text += "\n\n" + i18n.T(lang, i18n.JoinWall)
		rows = append(wall, rows...)
	}
	return platform.Message{Text: b.withAd(inst, lang, text), Buttons: rows}
}

// endedMessage: an ended/unknown campaign is never a buttonless dead end;
// a winner still gets their claim button here.
func (b *Bot) endedMessage(u Update, lang i18n.Lang, campaignID string) platform.Message {
	rows := [][]platform.Button{}
	if cl := b.pendingClaim(u.UserID, campaignID); cl != nil {
		rows = append(rows, []platform.Button{b.claimButton(u, lang, cl)})
	}
	rows = append(rows,
		[]platform.Button{b.btn(u, lang, i18n.BtnCampaigns, "list", "", 0, "primary")},
		[]platform.Button{b.btn(u, lang, i18n.BtnHome, "home", "", 0, "")})
	return platform.Message{Text: i18n.T(lang, i18n.CampaignEnded), Buttons: rows}
}

func (b *Bot) showCampaign(ctx context.Context, u Update, inst *domain.Instance, lang i18n.Lang, campaignID, code string, _ int) error {
	c, err := b.Svc.Campaign(b.InstanceID, campaignID)
	if err != nil || c.Status != domain.StatusActive {
		return b.send(ctx, u.ChatID, b.endedMessage(u, lang, campaignID))
	}
	// کد دعوت در حافظه نشست نگه داشته می‌شود تا دکمه شرکت از آن استفاده کند.
	b.rememberInvite(u.UserID, campaignID, code)
	return b.send(ctx, u.ChatID, b.campaignMessage(u, inst, lang, c, code))
}

func (b *Bot) showCampaignEdit(ctx context.Context, u Update, inst *domain.Instance, lang i18n.Lang, campaignID, code string) error {
	c, err := b.Svc.Campaign(b.InstanceID, campaignID)
	if err != nil || c.Status != domain.StatusActive {
		return b.edit(ctx, u, b.endedMessage(u, lang, campaignID))
	}
	return b.edit(ctx, u, b.campaignMessage(u, inst, lang, c, code))
}

func (b *Bot) rememberInvite(userID int64, campaignID, code string) {
	if code == "" {
		return
	}
	if b.pending == nil {
		b.pending = map[string]string{}
	}
	b.pending[fmt.Sprintf("%d:%s", userID, campaignID)] = code
}

func (b *Bot) takeInvite(userID int64, campaignID string) string {
	k := fmt.Sprintf("%d:%s", userID, campaignID)
	code := b.pending[k]
	delete(b.pending, k)
	return code
}

func (b *Bot) join(ctx context.Context, u Update, inst *domain.Instance, lang i18n.Lang, campaignID, _ string) error {
	code := b.takeInvite(u.UserID, campaignID)
	res, err := b.Svc.Join(ctx, b.InstanceID, campaignID, service.JoinInput{
		TelegramID: u.UserID, DisplayName: u.DisplayName, IsBot: u.IsBot, InviteCode: code, AccountAgeDays: -1,
	})
	if err != nil {
		if errors.Is(err, service.ErrNotMember) && code != "" {
			b.rememberInvite(u.UserID, campaignID, code) // retry after joining keeps inviter credit
		}
		// خطا روی همان پیام ویرایش می‌شود، با تلاش دوباره؛ پیام خطای تازه اسپم نمی‌شود.
		text := i18n.T(lang, i18n.CheckFailed)
		switch {
		case errors.Is(err, service.ErrNotMember):
			text = i18n.T(lang, i18n.NotMemberYet)
		case errors.Is(err, service.ErrAlreadyJoined):
			text = i18n.T(lang, i18n.AlreadyJoined)
		case errors.Is(err, service.ErrCampaignClosed):
			text = i18n.T(lang, i18n.CampaignEnded)
		case errors.Is(err, service.ErrForbidden), errors.Is(err, service.ErrBotAccount):
			text = i18n.T(lang, i18n.Forbidden)
		}
		return b.edit(ctx, u, platform.Message{Text: text, Buttons: [][]platform.Button{
			{b.btn(u, lang, i18n.BtnCheckJoin, "join", campaignID, 0, "primary")},
			{b.btn(u, lang, i18n.BtnBack, "view", campaignID, 0, "")},
		}})
	}
	c, _ := b.Svc.Campaign(b.InstanceID, campaignID)
	base := 1
	if c != nil {
		base = c.BaseTickets
	}
	// نتیجه شرکت و لینک دعوت ماندگار است: پیام جدید، نه ویرایش منو.
	if err := b.send(ctx, u.ChatID, platform.Message{
		Text: i18n.T(lang, i18n.Joined, base) + "\n\n" + i18n.T(lang, i18n.InviteLink, res.InviteLink),
		Buttons: [][]platform.Button{
			{{Text: i18n.T(lang, i18n.BtnShare), URL: "https://t.me/share/url?url=" + url.QueryEscape(res.InviteLink)}},
			{b.btn(u, lang, i18n.BtnMyScore, "score", campaignID, 0, ""), b.btn(u, lang, i18n.BtnLeaderboard, "board", campaignID, 0, "")},
		},
	}); err != nil {
		return err
	}
	// منوی قبلی خنثی می‌شود تا دوباره قابل کلیک نباشد.
	return b.edit(ctx, u, platform.Message{Text: i18n.T(lang, i18n.Joined, base)})
}

func (b *Bot) sendInvite(ctx context.Context, u Update, inst *domain.Instance, lang i18n.Lang, campaignID string) error {
	p, err := b.Store.Participant(b.InstanceID, campaignID, u.UserID)
	if err != nil {
		return b.edit(ctx, u, platform.Message{Text: i18n.T(lang, i18n.NotMemberYet),
			Buttons: [][]platform.Button{{b.btn(u, lang, i18n.BtnJoin, "join", campaignID, 0, "success")}}})
	}
	link := service.InviteLink(inst.BotUsername, campaignID, p.InviteCode)
	return b.send(ctx, u.ChatID, platform.Message{Text: i18n.T(lang, i18n.InviteLink, link),
		Buttons: [][]platform.Button{{{Text: i18n.T(lang, i18n.BtnShare), URL: "https://t.me/share/url?url=" + url.QueryEscape(link)}}}})
}

func (b *Bot) scoreMessage(u Update, lang i18n.Lang, campaignID string) platform.Message {
	conf, pend, rank, total := b.Svc.Score(b.InstanceID, campaignID, u.UserID)
	if rank == 0 {
		return platform.Message{
			Text: i18n.T(lang, i18n.NotJoinedYet),
			Buttons: [][]platform.Button{
				{b.btn(u, lang, i18n.BtnJoin, "join", campaignID, 0, "success")},
				{b.btn(u, lang, i18n.BtnBack, "view", campaignID, 0, "")},
			},
		}
	}
	return platform.Message{
		Text: i18n.T(lang, i18n.MyScore, conf, pend, rank, total),
		Buttons: [][]platform.Button{
			{b.btn(u, lang, i18n.BtnInvite, "invite", campaignID, 0, "primary")},
			{b.btn(u, lang, i18n.BtnBack, "view", campaignID, 0, "")},
		},
	}
}

func (b *Bot) boardMessage(u Update, lang i18n.Lang, campaignID string, page int) platform.Message {
	board := b.Svc.Leaderboard(b.InstanceID, campaignID)
	if len(board) == 0 {
		return platform.Message{Text: i18n.T(lang, i18n.EmptyList),
			Buttons: [][]platform.Button{{b.btn(u, lang, i18n.BtnBack, "view", campaignID, 0, "")}}}
	}
	start := page * pageSize
	if start >= len(board) {
		start, page = 0, 0
	}
	end := min(start+pageSize, len(board))
	var sb strings.Builder
	sb.WriteString(i18n.T(lang, i18n.Leaderboard) + "\n")
	for i := start; i < end; i++ {
		name := board[i].DisplayName
		if name == "" {
			name = i18n.T(lang, i18n.Participant)
		}
		sb.WriteString("\n" + i18n.T(lang, i18n.LeaderboardRow, i+1, name, board[i].Confirmed))
	}
	var rows [][]platform.Button
	var nav []platform.Button
	if page > 0 {
		nav = append(nav, b.btn(u, lang, i18n.BtnPrev, "board", campaignID, page-1, ""))
	}
	if end < len(board) {
		nav = append(nav, b.btn(u, lang, i18n.BtnNext, "board", campaignID, page+1, ""))
	}
	if len(nav) > 0 {
		rows = append(rows, nav)
	}
	rows = append(rows, []platform.Button{b.btn(u, lang, i18n.BtnBack, "view", campaignID, 0, "")})
	return platform.Message{Text: sb.String(), Buttons: rows}
}

func (b *Bot) claim(ctx context.Context, u Update, lang i18n.Lang, campaignID string) error {
	_, err := b.Svc.ClaimPrize(ctx, b.InstanceID, campaignID, u.UserID)
	if err != nil {
		// Already claimed: say so instead of a generic retry loop.
		for _, cl := range b.Store.Claims(b.InstanceID, campaignID) {
			if cl.TelegramID == u.UserID && (cl.Status == "claimed" || cl.Status == "delivered") {
				return b.edit(ctx, u, platform.Message{Text: i18n.T(lang, i18n.ClaimDone),
					Buttons: [][]platform.Button{{b.btn(u, lang, i18n.BtnHome, "home", "", 0, "")}}})
			}
		}
		text := i18n.T(lang, i18n.CheckFailed)
		if errors.Is(err, service.ErrNotMember) || errors.Is(err, service.ErrCheckUnknown) {
			text = i18n.T(lang, i18n.NotMemberYet)
		}
		rows := [][]platform.Button{}
		if cl := b.pendingClaim(u.UserID, campaignID); cl != nil {
			rows = append(rows, []platform.Button{b.claimButton(u, lang, cl)})
		}
		rows = append(rows, []platform.Button{
			b.btn(u, lang, i18n.BtnBack, "list", "", 0, ""),
			b.btn(u, lang, i18n.BtnHome, "home", "", 0, ""),
		})
		return b.edit(ctx, u, platform.Message{Text: text, Buttons: rows})
	}
	// ادعای جایزه نتیجه ماندگار است: پیام جدید.
	return b.send(ctx, u.ChatID, platform.Message{Text: i18n.T(lang, i18n.ClaimDone)})
}

func (b *Bot) settingsMessage(u Update, inst *domain.Instance, lang i18n.Lang) platform.Message {
	s := inst.Settings
	admins := i18n.T(lang, i18n.No)
	if s.AllowAdminsJoin {
		admins = i18n.T(lang, i18n.Yes)
	}
	text := fmt.Sprintf("%s\n\n• مهلت ادعای جایزه: %d ساعت\n• قطعی‌شدن امتیاز دعوت: %d ساعت\n• پنجره ابطال: %d ساعت\n• شرکت ادمین‌ها: %s",
		i18n.T(lang, i18n.SettingsTitle), s.ClaimWindowHours, s.RetentionHours, s.RevokeWindowHours, admins)
	if lang == i18n.En {
		text = fmt.Sprintf("%s\n\n• Claim window: %d h\n• Invite confirmation: %d h\n• Revoke window: %d h\n• Admins may join: %s",
			i18n.T(lang, i18n.SettingsTitle), s.ClaimWindowHours, s.RetentionHours, s.RevokeWindowHours, admins)
	}
	return platform.Message{Text: text, Buttons: [][]platform.Button{{b.btn(u, lang, i18n.BtnBack, "home", "", 0, "")}}}
}

// AnnounceWinners اعلام برنده نتیجه مهم نهایی است و همیشه پیام جدید می‌رود،
// هرگز روی پیام منو ویرایش نمی‌شود.
func (b *Bot) AnnounceWinners(ctx context.Context, chatID int64, lang i18n.Lang, c *domain.Campaign, winners []int64) error {
	var sb strings.Builder
	sb.WriteString(i18n.T(lang, i18n.WinnersTitle, c.Title))
	for i, w := range winners {
		name := i18n.T(lang, i18n.Participant)
		if p, err := b.Store.Participant(b.InstanceID, c.ID, w); err == nil && p.DisplayName != "" {
			name = p.DisplayName
		}
		fmt.Fprintf(&sb, "\n%d. %s", i+1, name)
	}
	return b.send(ctx, chatID, platform.Message{Text: sb.String()})
}

// NotifyWinner به برنده پیام جدید با دکمه ادعا می‌فرستد.
func (b *Bot) NotifyWinner(ctx context.Context, lang i18n.Lang, c *domain.Campaign, winnerID int64, deadline time.Time) error {
	u := Update{UserID: winnerID, ChatID: winnerID}
	cl := &domain.Claim{CampaignID: c.ID, TelegramID: winnerID, Deadline: deadline}
	return b.send(ctx, winnerID, platform.Message{
		Text: i18n.T(lang, i18n.YouWon, c.PrizeText, deadline.Format("2006-01-02 15:04")),
		Buttons: [][]platform.Button{
			{b.claimButton(u, lang, cl)},
			{b.btn(u, lang, i18n.BtnHome, "home", "", 0, "")},
		},
	})
}

// --- ارسال با fallback پریمیوم ---

func (b *Bot) decorate(inst *domain.Instance, m platform.Message) platform.Message {
	if inst == nil || !inst.Premium {
		// غیرپریمیوم: استایل و ایموجی سفارشی حذف می‌شود، معنا همان می‌ماند.
		for i := range m.Buttons {
			for j := range m.Buttons[i] {
				m.Buttons[i][j].Style = ""
				m.Buttons[i][j].IconCustomEmojiID = ""
			}
		}
		return m
	}
	if b.PremiumIcon != "" && len(m.Buttons) > 0 && len(m.Buttons[0]) > 0 {
		m.Buttons[0][0].IconCustomEmojiID = b.PremiumIcon
	}
	return m
}

func stripPremium(m platform.Message) platform.Message {
	for i := range m.Buttons {
		for j := range m.Buttons[i] {
			m.Buttons[i][j].Style = ""
			m.Buttons[i][j].IconCustomEmojiID = ""
		}
	}
	return m
}

func (b *Bot) send(ctx context.Context, chatID int64, m platform.Message) error {
	inst, _ := b.instance()
	m.ChatID = chatID
	m = b.decorate(inst, m)
	_, err := b.TG.Send(ctx, m)
	if errors.Is(err, platform.ErrUnsupported) {
		_, err = b.TG.Send(ctx, stripPremium(m)) // fallback امن، کاربر خطا نمی‌بیند
	}
	return err
}

func (b *Bot) edit(ctx context.Context, u Update, m platform.Message) error {
	inst, _ := b.instance()
	m.ChatID = u.ChatID
	m = b.decorate(inst, m)
	err := b.TG.Edit(ctx, u.ChatID, u.MessageID, m)
	if errors.Is(err, platform.ErrUnsupported) {
		err = b.TG.Edit(ctx, u.ChatID, u.MessageID, stripPremium(m))
	}
	if err != nil {
		// پیام قبلی قابل ویرایش نیست (قدیمی/حذف‌شده): پیام جدید، طبق استاندارد UX.
		_, serr := b.TG.Send(ctx, stripPremium(m))
		return serr
	}
	return nil
}
