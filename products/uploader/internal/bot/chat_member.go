package bot

import (
	"context"
	"fmt"
	"html"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

// Joins and leaves as they happen (Lane C).
//
// chat_member and my_chat_member are not delivered unless named in
// allowed_updates, and chat_member only reaches a bot that is an administrator
// of the chat (BOTAPI_FACTS.md). Registering this handler is what puts both
// names into allowed_updates (allowedUpdates in registry.go); nothing else
// edits the polling code. A lock chat where the bot is not an admin therefore
// gets no live updates, which is one more reason the library refuses to save
// one (lockverify).

// leaveNoticeCooldown is how long a person who left is not told again.
const leaveNoticeCooldown = 24 * time.Hour

func init() {
	RegisterUpdateHandler(UpdateHandler{
		Name:    "locks.chatmember",
		Allowed: []string{tg.UpdateChatMember, tg.UpdateMyChatMember},
		Run:     lockChatMember,
	})
}

func lockChatMember(ctx context.Context, b *Bot, u tg.Update) bool {
	switch {
	case u.ChatMember != nil:
		b.onChatMember(ctx, u.ChatMember)
		return true
	case u.MyChatMember != nil:
		b.onMyChatMember(ctx, u.MyChatMember)
		return true
	}
	return false
}

// onChatMember records a join or a leave in a lock chat, enforces the cap on a
// join, and tells a person who left.
func (b *Bot) onChatMember(ctx context.Context, cm *tg.ChatMemberUpdated) {
	ls, ok := b.locks()
	if !ok {
		return
	}
	user := cm.NewChatMember.User
	if user.ID == 0 || user.IsBot {
		return
	}
	was, is := memberIn(cm.OldChatMember), memberIn(cm.NewChatMember)
	b.trackRequest(ctx, cm.Chat.ID, user.ID, was, is, cm.NewChatMember.Status)
	if x := b.reports; x != nil {
		x.OnMember(ctx, cm.Chat.ID, user.ID, was, is, cm.InviteLink != nil)
	}
	if was == is {
		return // a rights change, a promotion: not a join or a leave
	}
	info, err := ls.LockChat(ctx, cm.Chat.ID)
	if err != nil {
		b.log.Warn("lock chat", "chat", cm.Chat.ID, "err", err)
		return
	}
	if !info.Tracked {
		return // some other chat the bot happens to be an admin of
	}
	chat := cm.Chat.ID
	b.remember(ctx, chat, user.ID, is)

	if is { // joined
		if err := ls.ClearLeaveNotice(ctx, chat, user.ID); err != nil {
			b.log.Warn("clear leave notice", "chat", chat, "err", err)
		}
		if l, err := ls.LockForChat(ctx, chat); err == nil && l.MemberCap > 0 {
			b.capReached(ctx, ls, l)
		}
		return
	}
	// left
	if info.Holds {
		b.tellLeft(ctx, ls, chat, user.ID)
	}
}

// tellLeft sends the leave notice, once per cooldown, to someone who has used
// the bot and has not blocked it, unless the renter switched it off.
func (b *Bot) tellLeft(ctx context.Context, ls lockStore, chat, user int64) {
	if !b.switchedOn(ctx, switches.LeaveNotice) {
		return
	}
	u, err := b.store.User(ctx, user)
	if err != nil || u.Blocked() || u.Banned() {
		return // never spoke to the bot: it cannot message them
	}
	send, err := ls.ClaimLeaveNotice(ctx, chat, user, leaveNoticeCooldown)
	if err != nil {
		b.log.Warn("leave notice", "chat", chat, "err", err)
		return
	}
	if !send {
		return
	}
	title, url := b.lockDisplay(ctx, chat)
	if l, err := ls.LockForChat(ctx, chat); err == nil {
		if l.Title != "" {
			title = l.Title
		}
		if u := l.JoinURL(); u != "" {
			url = u
		}
	}
	var kb *tg.InlineKeyboardMarkup
	if url != "" {
		kb = &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{{{Text: title, URL: url}}}}
	}
	b.sayKey(ctx, user, 0, "member.left", kb, "channel", title)
}

// onMyChatMember tells the renter when the bot loses its admin rights in a
// lock chat: from then on the lock cannot be checked.
func (b *Bot) onMyChatMember(ctx context.Context, cm *tg.ChatMemberUpdated) {
	ls, ok := b.locks()
	if !ok || cm.Chat.Type == "private" {
		return
	}
	admins := cm.NewChatMember.Status == "administrator" || cm.NewChatMember.Status == "creator"
	told := b.coverLock(ctx, cm, admins)
	if admins {
		return
	}
	if cm.OldChatMember.Status != "administrator" && cm.OldChatMember.Status != "creator" {
		return
	}
	info, err := ls.LockChat(ctx, cm.Chat.ID)
	if err != nil || !info.Holds || told {
		return
	}
	name := cm.Chat.Title
	if l, err := ls.LockForChat(ctx, cm.Chat.ID); err == nil {
		name = lockName(l)
	}
	if name == "" {
		name = fmt.Sprint(cm.Chat.ID)
	}
	b.notifyAdmins(ctx, fmt.Sprintf(msgBotLostAdmin, html.EscapeString(name)), admin.ManageSettings)
}

// coverLock records that a locked chat can or cannot be checked now. told is
// true when the reports answer for it, so no other warning is needed.
func (b *Bot) coverLock(ctx context.Context, cm *tg.ChatMemberUpdated, admins bool) (told bool) {
	x := b.reports
	if x == nil {
		return false
	}
	var by int64
	if !admins {
		by = cm.From.ID
	}
	return x.Cover(ctx, cm.Chat.ID, admins, time.Unix(cm.Date, 0), by)
}

const (
	msgBotLostAdmin = "ربات در «%s» دیگر ادمین نیست؛ قفل این کانال دیگر قابل بررسی نیست و کاربران پیام «نمی‌توانم عضویت را بررسی کنم» می‌گیرند. دوباره ربات را ادمین کنید."
)
