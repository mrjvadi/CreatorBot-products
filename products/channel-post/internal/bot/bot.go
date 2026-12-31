// Package bot is the Telegram interaction layer, built to the platform UX
// standard:
//   - navigation / pagination / wizard steps / back: edit the same message
//   - durable results (post sent report, reply sent): a NEW message, and
//     the old menu is neutralised so it cannot be tapped again
//   - answerCallbackQuery immediately, before any heavy work
//   - double-tap safe (idempotency keys), duplicate update_id dedupe
//   - forged/stale callbacks rejected; ownership+instance checked per tap
//   - sensitive user messages (tokens/passwords pasted in chat) deleted
//   - confirmation before destructive actions
package bot

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/app"
	"github.com/mrjvadi/products/channel-post/internal/domain"
	"github.com/mrjvadi/products/channel-post/internal/i18n"
	"github.com/mrjvadi/products/channel-post/internal/telegram"
)

// Update is the subset of a Telegram update this bot consumes. The real
// poller/webhook adapter maps Bot API JSON onto it.
type Update struct {
	UpdateID     int64
	Message      *Message
	Callback     *Callback
	MyChatMember *ChatMemberChange
}

// Message is an incoming message.
type Message struct {
	MessageID int64
	ChatID    int64
	FromID    int64
	Text      string
	Media     []domain.MediaItem
}

// Callback is an inline-button press.
type Callback struct {
	ID        string
	FromID    int64
	ChatID    int64
	MessageID int64
	Data      string
}

// ChatMemberChange is a my_chat_member update (bot added/removed as admin).
type ChatMemberChange struct {
	ChatID    int64
	Title     string
	Username  string
	Kind      domain.ChannelKind
	IsAdmin   bool
	CanPost   bool
	CanDelete bool
	ActorID   int64
}

// session is one admin's in-progress wizard. The server owns the step;
// a forged callback cannot skip ahead.
type session struct {
	step      string // ""|compose_text|compose_pick|compose_confirm|compose_sched|inbox_reply|inbox_send
	contentID string
	picked    map[string]bool
	pickPage  int // destination picker page (8 per page)
	inboxID   string
	confirmID string // inbox message awaiting publish/block confirmation (server-side step lock)
	inboxCode string
	lang      i18n.Lang
	updatedAt time.Time
}

// Bot serves one instance.
type Bot struct {
	Svc        *app.Service
	InstanceID string
	OwnerID    int64
	BotName    string // for inbox link rendering

	mu       sync.Mutex
	sessions map[int64]*session
	seen     map[int64]bool
}

// New builds a bot for one instance.
func New(svc *app.Service, instanceID string, ownerID int64, botName string) *Bot {
	return &Bot{Svc: svc, InstanceID: instanceID, OwnerID: ownerID, BotName: botName,
		sessions: map[int64]*session{}, seen: map[int64]bool{}}
}

func (b *Bot) lang(userID int64) i18n.Lang {
	if a, err := b.Svc.Store.Admin(b.InstanceID, userID); err == nil && a.Lang != "" {
		return i18n.Normalise(a.Lang)
	}
	if st, err := b.Svc.Store.Settings(b.InstanceID); err == nil {
		return i18n.Normalise(st.Lang)
	}
	return i18n.FA
}

func (b *Bot) sess(userID int64) *session {
	b.mu.Lock()
	defer b.mu.Unlock()
	s, ok := b.sessions[userID]
	if !ok || time.Since(s.updatedAt) > 30*time.Minute {
		s = &session{picked: map[string]bool{}, lang: b.lang(userID)}
		b.sessions[userID] = s
	}
	s.updatedAt = time.Now()
	return s
}

func btn(text, data string) domain.Button {
	return domain.Button{Text: text, Kind: domain.ButtonCallback, Key: data}
}

// navRow is the fixed last row: back / home (never mixed up).
func navRow(l i18n.Lang, back string) []domain.Button {
	row := []domain.Button{}
	if back != "" {
		row = append(row, btn(i18n.T(l, "btn.back"), back))
	}
	return append(row, btn(i18n.T(l, "btn.home"), "home"))
}

// Handle processes one update. Duplicate update_ids are dropped.
func (b *Bot) Handle(ctx context.Context, u Update) {
	b.mu.Lock()
	if b.seen[u.UpdateID] {
		b.mu.Unlock()
		return
	}
	b.seen[u.UpdateID] = true
	if len(b.seen) > 10000 { // bound memory; ids are monotonic in practice
		b.seen = map[int64]bool{u.UpdateID: true}
	}
	b.mu.Unlock()

	switch {
	case u.MyChatMember != nil:
		b.onChatMember(ctx, u.MyChatMember)
	case u.Callback != nil:
		b.onCallback(ctx, u.Callback)
	case u.Message != nil:
		b.onMessage(ctx, u.Message)
	}
}

func (b *Bot) onChatMember(ctx context.Context, c *ChatMemberChange) {
	if c.IsAdmin {
		_, _ = b.Svc.ConnectChannel(ctx, b.InstanceID, c.ActorID, c.ChatID, c.Title, c.Username, c.Kind, c.CanPost, c.CanDelete)
	} else {
		_ = b.Svc.MarkChannelLost(ctx, b.InstanceID, c.ChatID, "demoted")
	}
}

// looksSensitive detects pasted bot tokens / passwords so they can be
// deleted from chat immediately and never echoed (UX standard §4).
func looksSensitive(text string) bool {
	t := strings.TrimSpace(text)
	// Bot token shape: <digits>:<35ish chars>
	if i := strings.Index(t, ":"); i >= 8 && i <= 12 && len(t) >= 40 {
		digits := true
		for _, r := range t[:i] {
			if r < '0' || r > '9' {
				digits = false
			}
		}
		if digits && !strings.Contains(t, " ") {
			return true
		}
	}
	return false
}

func (b *Bot) onMessage(ctx context.Context, m *Message) {
	_ = b.Svc.EnsureOwner(b.InstanceID, b.OwnerID)
	if looksSensitive(m.Text) {
		_ = b.Svc.TG.Delete(ctx, m.ChatID, m.MessageID)
		b.sendNew(ctx, m.ChatID, i18n.T(b.lang(m.FromID), "err.invalid"), nil)
		return
	}
	s := b.sess(m.FromID)
	l := s.lang

	// Anonymous-inbox sender flow (not an admin).
	if strings.HasPrefix(m.Text, "/start inbox_") {
		code := strings.TrimPrefix(m.Text, "/start inbox_")
		if !b.Svc.InboxLinkValid(b.InstanceID, code) {
			b.sendNew(ctx, m.ChatID, i18n.T(l, "inbox.disabled"), nil)
			return
		}
		s.step, s.inboxCode = "inbox_send", code
		b.sendNew(ctx, m.ChatID, i18n.T(l, "inbox.ask"), [][]domain.Button{{btn(i18n.T(l, "btn.cancel"), "cancel")}})
		return
	}
	if s.step == "inbox_send" {
		_, err := b.Svc.SubmitInbox(b.InstanceID, s.inboxCode, m.FromID, m.ChatID, m.Text, m.Media)
		if err != nil {
			// Keep the step so the sender can simply resend; cancel works too.
			b.sendNew(ctx, m.ChatID, b.errText(l, err)+"\n"+i18n.T(l, "inbox.ask"),
				[][]domain.Button{{btn(i18n.T(l, "btn.cancel"), "cancel")}})
			return
		}
		s.step = ""
		// Durable confirmation = new message.
		b.sendNew(ctx, m.ChatID, i18n.T(l, "inbox.sent"), nil)
		return
	}

	// Everything below is admin-only.
	if _, err := b.Svc.Actor(b.InstanceID, m.FromID, ""); err != nil {
		b.sendNew(ctx, m.ChatID, i18n.T(l, "err.forbidden"), nil)
		return
	}
	switch {
	case m.Text == "/start" || m.Text == "/menu":
		s.step = ""
		b.sendNew(ctx, m.ChatID, i18n.T(l, "home.title")+"\n"+i18n.T(l, "home.body"), b.homeButtons(l))
	case s.step == "compose_text":
		content, err := b.Svc.CreateContent(ctx, b.InstanceID, m.FromID, domain.Content{Text: m.Text, Media: m.Media})
		if err != nil {
			b.sendNew(ctx, m.ChatID, b.errText(l, err), [][]domain.Button{{btn(i18n.T(l, "btn.retry"), "compose"), btn(i18n.T(l, "btn.cancel"), "cancel")}})
			return
		}
		s.contentID, s.step, s.picked = content.ID, "compose_pick", map[string]bool{}
		b.sendNew(ctx, m.ChatID, i18n.T(l, "compose.pick"), b.pickButtons(l, s))
	case s.step == "inbox_reply":
		err := b.Svc.ReplyInbox(ctx, b.InstanceID, m.FromID, s.inboxID, m.Text)
		s.step = ""
		if err != nil {
			b.sendNew(ctx, m.ChatID, b.errText(l, err), [][]domain.Button{navRow(l, "inbox:0")})
			return
		}
		b.sendNew(ctx, m.ChatID, i18n.T(l, "inbox.replied"), [][]domain.Button{navRow(l, "inbox:0")})
	default:
		b.sendNew(ctx, m.ChatID, i18n.T(l, "home.title"), b.homeButtons(l))
	}
}

func (b *Bot) homeButtons(l i18n.Lang) [][]domain.Button {
	return [][]domain.Button{
		{btn(i18n.T(l, "btn.new_post"), "compose")},
		{btn(i18n.T(l, "btn.channels"), "channels:0"), btn(i18n.T(l, "btn.queue"), "queue:0")},
		{btn(i18n.T(l, "btn.templates"), "templates:0"), btn(i18n.T(l, "btn.inbox"), "inbox:0")},
		{btn(i18n.T(l, "btn.ads"), "ads"), btn(i18n.T(l, "btn.stats"), "stats")},
		{btn(i18n.T(l, "btn.settings"), "settings")},
	}
}

func (b *Bot) pickButtons(l i18n.Lang, s *session) [][]domain.Button {
	channels := b.Svc.Store.Channels(b.InstanceID)
	if len(channels) == 0 {
		return [][]domain.Button{
			{btn(i18n.T(l, "btn.channels"), "channels:0")},
			navRow(l, "compose"),
		}
	}
	const perPage = 8
	pages := (len(channels) + perPage - 1) / perPage
	if s.pickPage < 0 {
		s.pickPage = 0
	}
	if s.pickPage >= pages {
		s.pickPage = pages - 1
	}
	start, end := s.pickPage*perPage, min(len(channels), (s.pickPage+1)*perPage)
	var rows [][]domain.Button
	for _, ch := range channels[start:end] {
		mark := "▫️ "
		if s.picked[ch.ID] {
			mark = "✅ "
		}
		title := ch.Title
		if r := []rune(title); len(r) > 40 {
			title = string(r[:40]) + "…"
		}
		rows = append(rows, []domain.Button{btn(mark+title, "pick:"+ch.ID)})
	}
	if pages > 1 {
		var nav []domain.Button
		if s.pickPage > 0 {
			nav = append(nav, btn(i18n.T(l, "btn.prev"), "pickpage:"+itoa(s.pickPage-1)))
		}
		if s.pickPage < pages-1 {
			nav = append(nav, btn(i18n.T(l, "btn.next"), "pickpage:"+itoa(s.pickPage+1)))
		}
		rows = append(rows, nav)
	}
	rows = append(rows,
		[]domain.Button{btn(i18n.T(l, "btn.preview"), "preview"), btn(i18n.T(l, "btn.save_template"), "savetpl")},
		[]domain.Button{btn(i18n.T(l, "btn.send_now"), "sendnow")},
		[]domain.Button{btn(i18n.T(l, "btn.schedule"), "schedule")},
		navRow(l, "compose"))
	return rows
}

func itoa(n int) string { return strconv.Itoa(n) }

// pickedChannels returns ticked destinations in store order (stable names
// for the confirmation screen).
func (b *Bot) pickedChannels(s *session) []domain.Channel {
	var out []domain.Channel
	for _, ch := range b.Svc.Store.Channels(b.InstanceID) {
		if s.picked[ch.ID] {
			out = append(out, ch)
		}
	}
	return out
}

func channelNames(channels []domain.Channel) string {
	var lines []string
	for _, ch := range channels {
		lines = append(lines, "• "+ch.Title)
	}
	return strings.Join(lines, "\n")
}

// sendNew sends a durable/new message.
func (b *Bot) sendNew(ctx context.Context, chatID int64, text string, buttons [][]domain.Button) {
	_, _ = b.Svc.TG.Send(ctx, telegram.Outgoing{ChatID: chatID, Text: text, Buttons: buttons})
}

// edit edits the menu message in place; not-modified is swallowed, and an
// uneditable message falls back to a fresh one (UX standard §1ج).
func (b *Bot) edit(ctx context.Context, cb *Callback, text string, buttons [][]domain.Button) {
	err := b.Svc.TG.Edit(ctx, cb.ChatID, cb.MessageID, telegram.Outgoing{Text: text, Buttons: buttons})
	if err != nil && err != telegram.ErrNotModified {
		b.sendNew(ctx, cb.ChatID, text, buttons)
	}
}

func (b *Bot) errText(l i18n.Lang, err error) string {
	switch {
	case err == app.ErrForbidden:
		return i18n.T(l, "err.forbidden")
	case err == app.ErrLimit:
		return i18n.T(l, "err.limit")
	case err == app.ErrRateLimit:
		return i18n.T(l, "err.rate")
	case err == app.ErrInvalid:
		return i18n.T(l, "err.invalid")
	default:
		return i18n.T(l, "err.generic")
	}
}

// parsePage extracts a page number from "name:N" callback data.
func parsePage(data, prefix string) (int, bool) {
	if !strings.HasPrefix(data, prefix) {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(data, prefix))
	return n, err == nil && n >= 0 && n < 10000
}

// paginate slices items for one page (8 per page) and builds nav buttons.
func paginate[T any](items []T, page int, l i18n.Lang, prefix, back string) ([]T, [][]domain.Button) {
	const per = 8
	pages := (len(items) + per - 1) / per
	if pages == 0 {
		pages = 1
	}
	if page >= pages {
		page = pages - 1
	}
	lo, hi := page*per, page*per+per
	if hi > len(items) {
		hi = len(items)
	}
	var rows [][]domain.Button
	if pages > 1 {
		row := []domain.Button{}
		if page > 0 {
			row = append(row, btn(i18n.T(l, "btn.prev"), fmt.Sprintf("%s%d", prefix, page-1)))
		}
		if page < pages-1 {
			row = append(row, btn(i18n.T(l, "btn.next"), fmt.Sprintf("%s%d", prefix, page+1)))
		}
		rows = append(rows, row)
	}
	rows = append(rows, navRow(l, back))
	return items[lo:hi], rows
}
