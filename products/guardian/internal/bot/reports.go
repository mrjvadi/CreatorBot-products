package bot

import (
	"cmp"
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/guardian/internal/admin"
	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/forcejoin"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/runreport"
)

// updateKinds is what the bot asks Telegram for. my_chat_member and
// chat_member are how it learns at once that it lost a locked chat, and who
// joined or left one.
func updateKinds() []string {
	return []string{"message", "callback_query", "my_chat_member", "chat_member"}
}

// sharePrefix starts the /start argument of a shared report.
const sharePrefix = runreport.SharePrefix

// lookupsPerMinute bounds report lookups when the owner set no limit.
const lookupsPerMinute = 30

// inside reports whether a member status is in the chat.
func inside(m tg.ChatMember) bool {
	switch m.Status {
	case "creator", "administrator", "member":
		return true
	case "restricted":
		return m.IsMember != nil && *m.IsMember
	}
	return false
}

// handleMyChat notes that the bot gained or lost its place in a chat.
func (b *Bot) handleMyChat(ctx context.Context, u *tg.ChatMemberUpdated) {
	if b.cfg.Reports == nil {
		return
	}
	admin := u.NewChatMember.Status == "administrator" || u.NewChatMember.Status == "creator"
	var by int64
	if !admin {
		by = u.From.ID
	}
	b.cfg.Reports.Cover(ctx, u.Chat.ID, admin, time.Unix(u.Date, 0), by)
}

// handleChatMember keeps a locked chat's joins and leaves.
func (b *Bot) handleChatMember(ctx context.Context, u *tg.ChatMemberUpdated) {
	chat, user := u.Chat.ID, u.NewChatMember.User.ID
	was, is := inside(u.OldChatMember), inside(u.NewChatMember)
	if user == 0 {
		return
	}
	b.wall.OnMember(ctx, chat, user, was, is, u.NewChatMember.Status == "kicked")
	if b.cfg.Reports != nil {
		b.cfg.Reports.OnMember(ctx, chat, user, was, is, u.InviteLink != nil)
	}
}

// TellLockAdmins sends each admin who manages locks what say writes, in their
// language.
func (b *Bot) TellLockAdmins(ctx context.Context, say forcejoin.Notice) {
	on := b.cfg.Features.Snapshot(ctx)
	if !on.On(texts.FeatureLockWarnings) {
		return
	}
	admins, err := b.st.Admins(ctx)
	if err != nil {
		b.log.Warn("tell lock admins", "err", err)
		return
	}
	for _, a := range admins {
		if a.Can(admin.ManageLocks) {
			// ctx may be the update of the user who ran into the lock.
			p := b.words(b.speaking(ctx, on, a.TelegramID))
			var kb *tg.InlineKeyboardMarkup
			if b.seesReports(on, a) {
				kb = &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{{btn(p.T("admin.reports"), cbReports, "")}}}
			}
			if _, err := b.tg.SendMessage(ctx, a.TelegramID, say(p), kb); err != nil {
				b.log.Info("tell lock admin", "err", err)
			}
		}
	}
}

// reportText is the report of id as a message; ok is false when there is none
// this person may read: admins who manage locks read any, others only a shared
// one while sharing is on.
func (b *Bot) reportText(ctx context.Context, on features.Set, user int64, id string) (string, bool) {
	if b.cfg.Reports == nil {
		return "", false
	}
	a, err := b.st.Admin(ctx, user)
	text, ok, err := b.cfg.Reports.Runs.ReadText(ctx, id, runreport.Reading{Admin: err == nil && b.seesReports(on, a),
		SharingOn: on.On(texts.FeatureReportShare), Settings: b.st, Words: b.words(ctx)})
	if err != nil && !errors.Is(err, context.Canceled) {
		b.log.Warn("report", "err", err)
	}
	return text, ok
}

func (b *Bot) seesReports(on features.Set, a admin.Admin) bool {
	return b.cfg.Reports != nil && on.On(texts.FeatureReportView) && a.Can(admin.ManageLocks)
}

// askedReport answers "/report", "/report ID", a bare id and a shared report's
// link.
func (b *Bot) askedReport(ctx context.Context, on features.Set, chat, user int64, cmd, arg, text string) bool {
	var id string
	switch {
	case cmd == "report" && arg == "":
		return b.listReports(ctx, on, chat, 0, user)
	case cmd == "report":
		id = arg
	case cmd == "start" && strings.HasPrefix(arg, sharePrefix):
		id = strings.TrimPrefix(arg, sharePrefix)
	case cmd == "":
		id = text
	default:
		return false
	}
	// Ids are guessable only by asking often; the per-user rate limit applies.
	if _, ok := runreport.ParseCode(id); !ok || b.overRate(ctx, user) {
		return false
	}
	msg, ok := b.reportText(ctx, on, user, id)
	if !ok {
		// A link or the command asked for by name gets an answer when it is
		// switched off.
		if cmd == "" || on.On(texts.FeatureReportView) && (cmd == "report" || on.On(texts.FeatureReportShare)) {
			return false
		}
		b.say(ctx, chat, 0, texts.KeyFeatureOff, nil, nil)
		return true
	}
	if _, err := b.tg.SendMessage(ctx, chat, msg, nil); err != nil {
		b.log.Info("send report", "err", err)
	}
	return true
}

// listReports shows a lock admin one «جزئیات» button for each lock; it is
// false for anyone else.
func (b *Bot) listReports(ctx context.Context, on features.Set, chat, edit, user int64) bool {
	a, err := b.st.Admin(ctx, user)
	if err != nil || b.cfg.Reports == nil || !a.Can(admin.ManageLocks) {
		return false
	}
	if !on.On(texts.FeatureReportView) {
		b.say(ctx, chat, edit, texts.KeyFeatureOff, nil, nil)
		return true
	}
	locks, err := b.st.Locks(ctx)
	if err != nil {
		b.log.Warn("list reports", "err", err)
		b.say(ctx, chat, edit, texts.KeyTryLater, nil, nil)
		return true
	}
	var rows [][]tg.InlineKeyboardButton
	for _, l := range locks {
		runs, _, err := b.cfg.Reports.Runs.List(ctx, forcejoin.Subject(l.ID), 1, 0)
		if err != nil || len(runs) == 0 {
			continue
		}
		name := cmp.Or(l.Title, strconv.FormatInt(l.ChatID, 10))
		rows = append(rows, []tg.InlineKeyboardButton{btn(b.words(ctx).T("admin.report_of", kitlang.V{"name": name}), cbReport+":"+runs[0].ID, "")})
	}
	msg := b.words(ctx).T("admin.reports_title")
	if len(rows) == 0 {
		msg = b.words(ctx).T("admin.reports_empty")
	}
	if err := b.deliver(ctx, chat, edit, msg, &tg.InlineKeyboardMarkup{InlineKeyboard: rows}); err != nil {
		b.log.Info("send report list", "err", err)
	}
	return true
}

// reportPress answers the report buttons, which only lock admins may press.
func (b *Bot) reportPress(ctx context.Context, on features.Set, q *tg.CallbackQuery, kind, id string) {
	chat, user, msg := q.Message.Chat.ID, q.From.ID, q.Message.MessageID
	_ = b.tg.AnswerCallbackQuery(ctx, q.ID, "", false)
	if kind == cbReports {
		b.listReports(ctx, on, chat, msg, user)
		return
	}
	a, err := b.st.Admin(ctx, user)
	if err != nil || !a.Can(admin.ManageLocks) {
		return
	}
	text, ok := b.reportText(ctx, on, user, id)
	if !ok {
		b.say(ctx, chat, msg, texts.KeyFeatureOff, nil, nil)
		return
	}
	back := &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{{btn(b.words(ctx).T("admin.back_locks"), cbReports, "")}}}
	if err := b.deliver(ctx, chat, msg, text, back); err != nil {
		b.log.Info("send report", "err", err)
	}
}

// overRate counts a request of user against the owner's per-minute limit; with
// the limit switched off, report lookups stay bounded.
func (b *Bot) overRate(ctx context.Context, user int64) bool {
	limit := b.checks(ctx).Int(texts.KeyRatePerMin)
	if limit <= 0 {
		limit = lookupsPerMinute
	}
	n, err := b.cfg.Limiter.Hit(ctx, user, b.now())
	return err == nil && n > int64(limit)
}
