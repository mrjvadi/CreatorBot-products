package publish

import (
	"context"
	"errors"
	"strings"
	"time"

	publisherv1 "github.com/mrjvadi/platform-contracts/publisher/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

// StartText is the reply to /start: the owner must open the chat once so the
// bot may write to them later.
const StartText = "سلام! من ربات عضویت پلتفرم هستم.\n\n" +
	"اگر صاحب یک کانال هستید، مرا در کانالتان ادمین کنید (با دسترسی ارسال پیام و دعوت کاربران) تا بتوانید از تبلیغات درآمد داشته باشید.\n\n" +
	"همین که /start را زده‌اید کافی است: قبل از هر تبلیغ، پیش‌نمایش آن را همین‌جا برایتان می‌فرستم و شما با «بگذار» یا «نه» تصمیم می‌گیرید."

func isAdmin(m tg.ChatMember) bool { return m.Status == "administrator" || m.Status == "creator" }

// inChat reports whether a ChatMember is inside the chat. A restricted user
// who left is still "restricted" with is_member=false.
func inChat(m tg.ChatMember) bool {
	switch m.Status {
	case "member", "administrator", "creator":
		return true
	case "restricted":
		return m.IsMember == nil || *m.IsMember
	}
	return false
}

// OnMyChatMember registers, updates or forgets a channel. Groups are ignored
// on purpose: the group watcher registers groups, and registering one here
// would give a second, unmeasured path to ad money.
func (a *Agent) OnMyChatMember(u tg.ChatMemberUpdated) {
	switch u.Chat.Type {
	case "private":
		return
	case "channel":
	default:
		a.log.Debug("not a channel, not registered", "bot", a.id, "chat_type", u.Chat.Type)
		return
	}
	ctx := context.Background()
	n := u.NewChatMember
	a.mu.Lock()
	cur, had := a.channels[u.Chat.ID]
	if !isAdmin(n) {
		if had {
			delete(a.channels, u.Chat.ID)
			a.mark()
		}
		a.mu.Unlock()
		if had {
			a.seen(ctx, cur, publisherv1.SeenRemoved)
		}
		return
	}
	ch := Channel{ID: u.Chat.ID, Title: u.Chat.Title, Username: u.Chat.Username, Owner: u.From.ID,
		Members: cur.Members, CanPost: n.CanPostMessages, CanDelete: n.CanDeleteMessages}
	change := publisherv1.SeenAdded
	if had {
		ch.Owner = cur.Owner
		if ch.Title == "" {
			ch.Title = cur.Title
		}
		change = publisherv1.SeenRights
		if ch.CanPost == cur.CanPost && ch.CanDelete == cur.CanDelete {
			a.mu.Unlock()
			return
		}
	}
	a.mu.Unlock()
	if !had {
		count, err := a.countOf(ctx, ch.ID)
		if err != nil {
			a.log.Warn("member count failed, registering with 0", "bot", a.id, "chat", ch.ID, "err", err)
		}
		ch.Members = count
	}
	a.mu.Lock()
	a.channels[ch.ID] = ch
	a.mark()
	a.mu.Unlock()
	a.seen(ctx, ch, change)
}

func (a *Agent) seen(ctx context.Context, c Channel, change string) {
	a.emit(ctx, publisherv1.SubjChatSeen, publisherv1.ChatSeen{
		BotKind: publisherv1.BotMember, Bot: a.id, ChatID: c.ID, Kind: publisherv1.KindChannel,
		Title: c.Title, Username: c.Username, Members: c.Members, Change: change, AddedBy: c.Owner,
		CanPost: c.CanPost, CanDelete: c.CanDelete, At: a.now().UTC(),
	})
}

func (a *Agent) countOf(ctx context.Context, chat int64) (n int, err error) {
	err = a.call(ctx, func(c context.Context) (e error) {
		n, e = a.tg.GetChatMemberCount(c, chat)
		return e
	})
	return n, err
}

// Sample publishes the member count of every registered channel. A channel
// Telegram says the bot is no longer in is forgotten and reported removed.
func (a *Agent) Sample(ctx context.Context) {
	for _, c := range a.Channels() {
		if ctx.Err() != nil {
			return
		}
		n, err := a.countOf(ctx, c.ID)
		var api *tg.APIError
		switch {
		case errors.As(err, &api) && (api.Code == 403 || strings.Contains(strings.ToLower(api.Description), "chat not found")):
			a.mu.Lock()
			delete(a.channels, c.ID)
			a.mark()
			a.mu.Unlock()
			a.seen(ctx, c, publisherv1.SeenRemoved)
		case err != nil:
			a.log.Warn("sampling failed", "bot", a.id, "chat", c.ID, "err", err)
		default:
			a.mu.Lock()
			if cur, ok := a.channels[c.ID]; ok {
				cur.Members = n
				a.channels[c.ID] = cur
				a.mark()
			}
			a.mu.Unlock()
			a.emit(ctx, publisherv1.SubjChatMembers, publisherv1.ChatMembers{
				BotKind: publisherv1.BotMember, Bot: a.id, ChatID: c.ID, Members: n, At: a.now().UTC()})
		}
		a.sleep(ctx, sampleGap)
	}
}

// OnChatMember attributes a join or a leave in an advertiser chat to the link
// it came through: a publisher's ("pub:", channels only) or a showing bot's
// ("bot:", channel or group). A join request approved through such a link
// carries it too. A leave is reported only for a user this agent attributed
// before.
func (a *Agent) OnChatMember(u tg.ChatMemberUpdated) {
	channel := u.Chat.Type == "channel"
	if u.Chat.Type == "private" {
		return
	}
	user := u.NewChatMember.User
	if user.ID == 0 {
		return
	}
	at := time.Unix(u.Date, 0).UTC()
	if u.Date == 0 {
		at = a.now().UTC()
	}
	was, is := inChat(u.OldChatMember), inChat(u.NewChatMember)
	ctx := context.Background()
	switch {
	case !was && is:
		if u.InviteLink == nil || !channel && !publisherv1.IsBotLink(u.InviteLink.Name) {
			return
		}
		campaign, chat, err := publisherv1.ParseLinkName(u.InviteLink.Name)
		if err != nil {
			return
		}
		a.mu.Lock()
		if a.attr[u.Chat.ID] == nil {
			a.attr[u.Chat.ID] = map[int64]attrRec{}
		}
		a.attr[u.Chat.ID][user.ID] = attrRec{Link: u.InviteLink.Name, At: at}
		a.mark()
		a.mu.Unlock()
		a.report(ctx, publisherv1.Join{
			Bot: a.id, AdvertiserChat: u.Chat.ID, Campaign: campaign, Chat: chat, User: user.ID, Link: u.InviteLink.Name,
			At: at, IsBot: user.IsBot, HasUsername: user.Username != "", IsPremium: user.IsPremium,
		})
	case was && !is:
		a.mu.Lock()
		rec, ok := a.attr[u.Chat.ID][user.ID]
		if ok {
			delete(a.attr[u.Chat.ID], user.ID)
			a.mark()
		}
		a.mu.Unlock()
		if !ok {
			return
		}
		campaign, chat, err := publisherv1.ParseLinkName(rec.Link)
		if err != nil {
			return
		}
		a.report(ctx, publisherv1.Join{
			Bot: a.id, AdvertiserChat: u.Chat.ID, Campaign: campaign, Chat: chat, User: user.ID, Link: rec.Link,
			Left: true, At: at, IsBot: user.IsBot, HasUsername: user.Username != "", IsPremium: user.IsPremium,
		})
	}
}

// OnMessage answers /start in private; nothing else is read.
func (a *Agent) OnMessage(m tg.Message) {
	if m.Chat.Type != "private" || !strings.HasPrefix(m.Text, "/start") {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*callTimeout)
	defer cancel()
	if err := a.call(ctx, func(c context.Context) error {
		_, err := a.tg.SendMessageOpts(c, m.Chat.ID, StartText, tg.SendOpts{})
		return err
	}); err != nil {
		a.log.Warn("start reply failed", "bot", a.id, "err", err)
	}
}
