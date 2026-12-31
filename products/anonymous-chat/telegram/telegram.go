// Package telegram adapts the anonymous inbox to a host bot's update loop,
// following the platform UX standard:
//
//   - Navigation, pagination, wizards and confirmations edit the same
//     message; durable results (an incoming anonymous message, a reply, a
//     receipt) are always new messages (standard §1).
//   - Every callback is answered immediately, before any work (§3).
//   - Block/delete ask for confirmation by editing the same message (§5).
//   - Buttons are short, at most two per row, navigation last (§2).
//   - Premium custom emoji / button style are used only when the host says
//     the bot supports them, with an automatic plain fallback (§10). Note:
//     current Bot API has no arbitrary button colour; Style is passed
//     through only if the host's client supports it, and a send failure
//     retries plain — the feature never fakes an unsupported capability.
//   - Forwarded messages and media are rejected before relay (§7.2 of the
//     design); relay is always a fresh plain-text send, never forward/copy.
package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/mrjvadi/products/anonymous-chat/inbox"
)

// Button is one inline button. CustomEmojiID/Style are premium decoration
// only; meaning never depends on them.
type Button struct {
	Text          string
	Data          string // signed callback data (inbox.SignCallback)
	CustomEmojiID string
	Style         string
}

// Keyboard is rows of buttons.
type Keyboard [][]Button

// Sender is the host bot's Telegram client boundary. Production wiring
// calls the Bot API (sendMessage / editMessageText / answerCallbackQuery);
// tests use a recording fake.
type Sender interface {
	Send(ctx context.Context, chatID int64, text string, kb Keyboard) (msgID int64, err error)
	Edit(ctx context.Context, chatID, msgID int64, text string, kb Keyboard) error
	AnswerCallback(ctx context.Context, callbackID, text string) error
}

// Message is the subset of a Telegram message this feature reads.
// Forwarded/Media must be set by the host from forward_origin / media
// fields so such updates are rejected, never relayed.
type Message struct {
	ChatID    int64
	FromID    int64
	Text      string
	StartArg  string // /start payload, if this is a start command
	Forwarded bool
	Media     bool
}

// Callback is the subset of a callback query this feature reads.
type Callback struct {
	ID     string
	FromID int64
	ChatID int64
	MsgID  int64
	Data   string
}

// Handler serves one instance's inbox inside the host bot.
type Handler struct {
	Service     *inbox.Service
	InstanceID  inbox.InstanceID
	BotUsername string
	Sender      Sender
	// LangOf resolves a user's language ("fa"/"en"); nil means fa.
	LangOf func(userID int64) string
	// Premium enables custom-emoji/button-style decoration with fallback.
	Premium bool
	// PremiumEmoji maps a catalogue key prefix to a custom emoji id.
	PremiumEmoji map[string]string
	Now          func() time.Time

	mu      sync.Mutex
	pending map[int64]*pendingState // actor -> in-progress compose/reply
}

// pendingState is a short-lived wizard step, kept server-side so a forged
// callback cannot skip steps (UX standard §5). Bounded and expiring.
type pendingState struct {
	kind        string // "compose" (sender, via link), "continue", "reply" (owner)
	token       string // compose only
	code        string // continue/reply only
	draft       string // composed text awaiting confirmation
	promptMsgID int64
	expires     time.Time
}

const pendingTTL = 15 * time.Minute
const maxPending = 10000

func (h *Handler) lang(userID int64) string {
	if h.LangOf != nil {
		return inbox.NormalizeLang(h.LangOf(userID))
	}
	return "fa"
}

func (h *Handler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

func (h *Handler) setPending(actor int64, p *pendingState) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.pending == nil {
		h.pending = map[int64]*pendingState{}
	}
	if len(h.pending) >= maxPending {
		now := h.now()
		for k, v := range h.pending {
			if now.After(v.expires) {
				delete(h.pending, k)
			}
		}
	}
	p.expires = h.now().Add(pendingTTL)
	h.pending[actor] = p
}

func (h *Handler) getPending(actor int64) *pendingState {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, ok := h.pending[actor]
	if !ok || h.now().After(p.expires) {
		delete(h.pending, actor)
		return nil
	}
	return p
}

func (h *Handler) clearPending(actor int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.pending, actor)
}

// decorate applies premium decoration when enabled; send/edit fall back to
// plain on any error so the user never sees a premium failure (§10).
func (h *Handler) decorate(kb Keyboard) Keyboard {
	if !h.Premium || len(h.PremiumEmoji) == 0 {
		return kb
	}
	out := make(Keyboard, len(kb))
	for i, row := range kb {
		out[i] = make([]Button, len(row))
		for j, b := range row {
			out[i][j] = b
			for prefix, id := range h.PremiumEmoji {
				if strings.HasPrefix(b.Text, prefix) {
					out[i][j].CustomEmojiID = id
				}
			}
		}
	}
	return out
}

func plain(kb Keyboard) Keyboard {
	out := make(Keyboard, len(kb))
	for i, row := range kb {
		out[i] = make([]Button, len(row))
		for j, b := range row {
			b.CustomEmojiID, b.Style = "", ""
			out[i][j] = b
		}
	}
	return out
}

func (h *Handler) send(ctx context.Context, chatID int64, text string, kb Keyboard) (int64, error) {
	id, err := h.Sender.Send(ctx, chatID, text, h.decorate(kb))
	if err != nil && h.Premium {
		return h.Sender.Send(ctx, chatID, text, plain(kb))
	}
	return id, err
}

func (h *Handler) edit(ctx context.Context, chatID, msgID int64, text string, kb Keyboard) error {
	err := h.Sender.Edit(ctx, chatID, msgID, text, h.decorate(kb))
	if err != nil && h.Premium {
		err = h.Sender.Edit(ctx, chatID, msgID, text, plain(kb))
	}
	if err != nil {
		// Message too old / deleted / not modified: fall back to a fresh
		// message rather than showing the user an error (standard §1ج).
		_, serr := h.send(ctx, chatID, text, kb)
		return serr
	}
	return nil
}

func (h *Handler) btn(userID int64, lang, key, action, code string) Button {
	return Button{
		Text: inbox.T(lang, key),
		Data: h.Service.SignCallbackForUser(h.InstanceID, userID, action, code),
	}
}

// ownerKeyboard is attached to a delivered anonymous message (new message).
func (h *Handler) ownerKeyboard(userID int64, lang, code string) Keyboard {
	return Keyboard{
		{h.btn(userID, lang, "btn.reply", inbox.ActionReply, code)},
		{h.btn(userID, lang, "btn.block", inbox.ActionBlock, code), h.btn(userID, lang, "btn.report", inbox.ActionReport, code)},
		{h.btn(userID, lang, "btn.delete", inbox.ActionDelete, code), h.btn(userID, lang, "btn.close", inbox.ActionClose, code)},
	}
}

// senderKeyboard is attached to a delivered owner reply (new message).
func (h *Handler) senderKeyboard(userID int64, lang, code string) Keyboard {
	return Keyboard{
		{h.btn(userID, lang, "btn.continue", inbox.ActionContinue, code)},
		{h.btn(userID, lang, "btn.block", inbox.ActionBlock, code), h.btn(userID, lang, "btn.report", inbox.ActionReport, code)},
		{h.btn(userID, lang, "btn.close", inbox.ActionClose, code)},
	}
}

// HandleStart serves /start ask_<token>: the welcome is a new message with
// one clear action. Invalid/expired/blocked all get the neutral text.
func (h *Handler) HandleStart(ctx context.Context, msg Message) error {
	lang := h.lang(msg.FromID)
	token, ok := inbox.ParseStartPayload(msg.StartArg)
	if !ok {
		return nil // not our deep link; host handles plain /start
	}
	w, err := h.Service.OpenInbox(h.InstanceID, token, msg.FromID, lang)
	if err != nil {
		_, err := h.send(ctx, msg.ChatID, inbox.T(lang, "inbox.unavailable"), nil)
		return err
	}
	text := inbox.T(lang, "inbox.title") + "\n\n" + w.Text + "\n\n" + w.Rules + w.AdsLine
	kb := Keyboard{
		{h.btn(msg.FromID, lang, "btn.compose", inbox.ActionCompose, token)},
		{h.btn(msg.FromID, lang, "btn.cancel", inbox.ActionCancel, token)},
	}
	// Token rides in the signed code field: it is the inbox's public link
	// token, contains no sender identity, and the signature prevents edits.
	_, err = h.send(ctx, msg.ChatID, text, kb)
	return err
}

// HandleMessage serves plain text while a compose/reply step is pending,
// and rejects forwards/media outright. Returns handled=false when the
// message is not ours (host continues its own routing).
func (h *Handler) HandleMessage(ctx context.Context, msg Message) (handled bool, err error) {
	lang := h.lang(msg.FromID)
	p := h.getPending(msg.FromID)
	if p == nil {
		return false, nil
	}
	if msg.Forwarded {
		_, err := h.send(ctx, msg.ChatID, inbox.T(lang, "inbox.forward"), nil)
		return true, err
	}
	if msg.Media {
		_, err := h.send(ctx, msg.ChatID, inbox.T(lang, "inbox.media"), nil)
		return true, err
	}
	switch p.kind {
	case "compose", "continue":
		// Preview step: edit the prompt message into preview + confirm.
		p.draft = msg.Text
		h.setPending(msg.FromID, p)
		kb := Keyboard{
			{h.btn(msg.FromID, lang, "btn.send", inbox.ActionSend, "")},
			{h.btn(msg.FromID, lang, "btn.cancel", inbox.ActionCancel, "")},
		}
		return true, h.edit(ctx, msg.ChatID, p.promptMsgID,
			inbox.T(lang, "inbox.preview", inbox.CleanText(msg.Text)), kb)
	case "reply":
		// Same preview+confirm as the sender: a typo or wrong-thread
		// reply can still be cancelled; prompt and preview carry #code.
		p.draft = msg.Text
		h.setPending(msg.FromID, p)
		kb := Keyboard{
			{h.btn(msg.FromID, lang, "btn.send_reply", inbox.ActionSend, "")},
			{h.btn(msg.FromID, lang, "btn.cancel", inbox.ActionCancel, "")},
		}
		return true, h.edit(ctx, msg.ChatID, p.promptMsgID,
			inbox.T(lang, "inbox.reply_preview", p.code, inbox.CleanText(msg.Text)), kb)
	}
	return false, nil
}

func (h *Handler) errText(lang string, err error) string {
	switch {
	case errors.Is(err, inbox.ErrQuota):
		return inbox.T(lang, "inbox.quota")
	case errors.Is(err, inbox.ErrRateLimited):
		return inbox.T(lang, "inbox.rate")
	case errors.Is(err, inbox.ErrDuplicate):
		return inbox.T(lang, "inbox.duplicate")
	case errors.Is(err, inbox.ErrFiltered):
		return inbox.T(lang, "inbox.filtered")
	case errors.Is(err, inbox.ErrTooLong):
		return inbox.T(lang, "inbox.toolong")
	default:
		return inbox.T(lang, "inbox.unavailable")
	}
}

// HandleCallback answers immediately, verifies the signature, then acts.
// Navigation/confirmation edits the same message; delivered messages and
// receipts are new.
func (h *Handler) HandleCallback(ctx context.Context, cb Callback) error {
	lang := h.lang(cb.FromID)
	// Immediate answer before any work (UX standard §3).
	_ = h.Sender.AnswerCallback(ctx, cb.ID, "")

	action, code, err := h.Service.VerifyCallbackForUser(h.InstanceID, cb.FromID, cb.Data)
	if err != nil {
		// Forged/stale/foreign callback: neutral toast, no state change.
		_ = h.Sender.AnswerCallback(ctx, cb.ID, inbox.T(lang, "inbox.stale_menu"))
		return nil
	}

	switch action {
	case inbox.ActionCompose:
		h.setPending(cb.FromID, &pendingState{kind: "compose", token: code, promptMsgID: cb.MsgID})
		kb := Keyboard{{h.btn(cb.FromID, lang, "btn.cancel", inbox.ActionCancel, "")}}
		return h.edit(ctx, cb.ChatID, cb.MsgID, inbox.T(lang, "inbox.write"), kb)

	case inbox.ActionSend:
		p := h.getPending(cb.FromID)
		if p == nil || p.draft == "" {
			return h.edit(ctx, cb.ChatID, cb.MsgID, inbox.T(lang, "inbox.stale_menu"), nil)
		}
		h.clearPending(cb.FromID)
		if p.kind == "reply" {
			d, err := h.Service.Reply(ctx, h.InstanceID, cb.FromID, p.code, p.draft)
			if err != nil {
				return h.edit(ctx, cb.ChatID, cb.MsgID, h.errText(lang, err), nil)
			}
			if _, err := h.send(ctx, d.ToChatID,
				inbox.T(lang, "inbox.owner_reply", d.Code, d.Text),
				h.senderKeyboard(d.ToChatID, lang, d.Code)); err != nil {
				return err
			}
			return h.edit(ctx, cb.ChatID, cb.MsgID, inbox.T(lang, "inbox.reply_sent"), nil)
		}
		var res *inbox.SubmitResult
		var serr error
		if p.kind == "continue" {
			res, serr = h.Service.Continue(ctx, h.InstanceID, p.code, cb.FromID, p.draft)
		} else {
			res, serr = h.Service.Submit(ctx, h.InstanceID, p.token, cb.FromID, p.draft, lang)
		}
		if serr != nil {
			kb := Keyboard{{h.btn(cb.FromID, lang, "btn.retry", inbox.ActionCompose, p.token),
				h.btn(cb.FromID, lang, "btn.cancel", inbox.ActionCancel, "")}}
			if p.kind == "continue" {
				kb = Keyboard{{h.btn(cb.FromID, lang, "btn.cancel", inbox.ActionCancel, "")}}
			}
			return h.edit(ctx, cb.ChatID, cb.MsgID, h.errText(lang, serr), kb)
		}
		// Incoming anonymous message: always a NEW message for the owner.
		if _, err := h.send(ctx, res.Delivery.ToChatID,
			inbox.T(lang, "inbox.new_msg", res.Code, res.Delivery.Text),
			h.ownerKeyboard(res.Delivery.ToChatID, lang, res.Code)); err != nil {
			return err
		}
		receipt := inbox.T(lang, "inbox.sent") + res.AdsLine
		if res.AutoReply != "" {
			receipt += "\n\n" + res.AutoReply
		}
		return h.edit(ctx, cb.ChatID, cb.MsgID, receipt, nil)

	case inbox.ActionCancel:
		p := h.getPending(cb.FromID)
		h.clearPending(cb.FromID)
		var kb Keyboard
		if p != nil && p.kind == "compose" && p.token != "" {
			kb = Keyboard{{h.btn(cb.FromID, lang, "btn.compose", inbox.ActionCompose, p.token)}}
		}
		return h.edit(ctx, cb.ChatID, cb.MsgID, inbox.T(lang, "inbox.cancelled"), kb)

	case inbox.ActionReply:
		// Owner writes a reply: new prompt message (the anonymous message
		// itself stays untouched in history).
		h.setPending(cb.FromID, &pendingState{kind: "reply", code: code})
		kb := Keyboard{{h.btn(cb.FromID, lang, "btn.cancel", inbox.ActionCancel, "")}}
		id, err := h.send(ctx, cb.ChatID, inbox.T(lang, "inbox.reply_prompt")+fmt.Sprintf(" #%s", code), kb)
		if err == nil {
			if p := h.getPending(cb.FromID); p != nil {
				p.promptMsgID = id
				h.setPending(cb.FromID, p)
			}
		}
		return err

	case inbox.ActionContinue:
		h.setPending(cb.FromID, &pendingState{kind: "continue", code: code})
		kb := Keyboard{{h.btn(cb.FromID, lang, "btn.cancel", inbox.ActionCancel, "")}}
		id, err := h.send(ctx, cb.ChatID, inbox.T(lang, "inbox.continue_prompt")+fmt.Sprintf(" #%s", code), kb)
		if err == nil {
			if p := h.getPending(cb.FromID); p != nil {
				p.promptMsgID = id
				h.setPending(cb.FromID, p)
			}
		}
		return err

	case inbox.ActionBlock:
		// Confirmation edits the same message. Which side is asking is
		// decided server-side by ownership, not by the callback.
		isOwner := h.isOwner(cb.FromID)
		textKey := "inbox.block_owner_confirm"
		if isOwner {
			textKey = "inbox.block_confirm"
		}
		kb := Keyboard{
			{h.btn(cb.FromID, lang, "btn.block_confirm", inbox.ActionBlockConfirm, code)},
			{h.btn(cb.FromID, lang, "btn.back", inbox.ActionBack, code)},
		}
		// Confirmation is a NEW message: editing the delivered anonymous
		// message would destroy it, and Back could not restore it (jury P0).
		_, err := h.send(ctx, cb.ChatID, inbox.T(lang, textKey), kb)
		return err

	case inbox.ActionBlockConfirm:
		var berr error
		if h.isOwner(cb.FromID) {
			berr = h.Service.BlockSender(ctx, h.InstanceID, cb.FromID, code, true)
		} else {
			berr = h.Service.BlockOwner(ctx, h.InstanceID, cb.FromID, code, true)
		}
		if berr != nil {
			return h.edit(ctx, cb.ChatID, cb.MsgID, h.errText(lang, berr), nil)
		}
		return h.edit(ctx, cb.ChatID, cb.MsgID, inbox.T(lang, "inbox.blocked_done"), nil)

	case inbox.ActionDelete:
		kb := Keyboard{
			{h.btn(cb.FromID, lang, "btn.delete_confirm", inbox.ActionDeleteConfirm, code)},
			{h.btn(cb.FromID, lang, "btn.back", inbox.ActionBack, code)},
		}
		_, err := h.send(ctx, cb.ChatID, inbox.T(lang, "inbox.delete_confirm"), kb)
		return err

	case inbox.ActionDeleteConfirm:
		if err := h.Service.Delete(h.InstanceID, cb.FromID, code, true); err != nil {
			return h.edit(ctx, cb.ChatID, cb.MsgID, h.errText(lang, err), nil)
		}
		return h.edit(ctx, cb.ChatID, cb.MsgID, inbox.T(lang, "inbox.deleted_done"), nil)

	case inbox.ActionReport:
		cats := []inbox.ReportCategory{
			inbox.ReportAbuse, inbox.ReportSexual, inbox.ReportSpam,
			inbox.ReportScam, inbox.ReportMinor, inbox.ReportDoxxing, inbox.ReportOther,
		}
		var kb Keyboard
		for i := 0; i < len(cats); i += 2 {
			row := []Button{h.btn(cb.FromID, lang, "report."+string(cats[i]), inbox.ActionReportCat, code+":"+string(cats[i]))}
			if i+1 < len(cats) {
				row = append(row, h.btn(cb.FromID, lang, "report."+string(cats[i+1]), inbox.ActionReportCat, code+":"+string(cats[i+1])))
			}
			kb = append(kb, row)
		}
		kb = append(kb, []Button{h.btn(cb.FromID, lang, "btn.back", inbox.ActionBack, code)})
		_, err := h.send(ctx, cb.ChatID, inbox.T(lang, "inbox.report_title"), kb)
		return err

	case inbox.ActionReportCat:
		parts := strings.SplitN(code, ":", 2)
		if len(parts) != 2 {
			return h.edit(ctx, cb.ChatID, cb.MsgID, inbox.T(lang, "inbox.stale_menu"), nil)
		}
		role := inbox.RoleSender
		if h.isOwner(cb.FromID) {
			role = inbox.RoleOwner
		}
		if _, err := h.Service.Report(ctx, h.InstanceID, role, cb.FromID, parts[0], inbox.ReportCategory(parts[1])); err != nil {
			return h.edit(ctx, cb.ChatID, cb.MsgID, h.errText(lang, err), nil)
		}
		return h.edit(ctx, cb.ChatID, cb.MsgID, inbox.T(lang, "inbox.report_done"), nil)

	case inbox.ActionClose:
		// Closing needs confirmation, in a new message so the delivered
		// anonymous message is never edited away by a stray tap.
		kb := Keyboard{
			{h.btn(cb.FromID, lang, "btn.close_confirm", inbox.ActionCloseConfirm, code)},
			{h.btn(cb.FromID, lang, "btn.back", inbox.ActionBack, code)},
		}
		_, err := h.send(ctx, cb.ChatID, inbox.T(lang, "inbox.close_confirm"), kb)
		return err

	case inbox.ActionCloseConfirm:
		role := inbox.RoleSender
		if h.isOwner(cb.FromID) {
			role = inbox.RoleOwner
		}
		if err := h.Service.Close(ctx, h.InstanceID, role, cb.FromID, code); err != nil {
			return h.edit(ctx, cb.ChatID, cb.MsgID, h.errText(lang, err), nil)
		}
		return h.edit(ctx, cb.ChatID, cb.MsgID, inbox.T(lang, "inbox.closed"), nil)

	case inbox.ActionOpen:
		view, err := h.Service.OwnerThread(h.InstanceID, cb.FromID, code)
		if err != nil {
			return h.edit(ctx, cb.ChatID, cb.MsgID, h.errText(lang, err), nil)
		}
		text := inbox.T(lang, "inbox.thread_open", view.Code,
			inbox.T(lang, "state."+string(view.State)), view.SenderMsgs, view.OwnerMsgs)
		_, err = h.send(ctx, cb.ChatID, text, h.ownerKeyboard(cb.FromID, lang, view.Code))
		return err

	case inbox.ActionPage:
		return h.renderList(ctx, cb, inbox.ParsePage(code), true)

	case inbox.ActionBack:
		// Back from a confirmation prompt only neutralises that prompt;
		// the original anonymous message above it is untouched.
		return h.edit(ctx, cb.ChatID, cb.MsgID, inbox.T(lang, "inbox.cancelled"), nil)
	case inbox.ActionHome:
		if h.isOwner(cb.FromID) {
			return h.renderList(ctx, cb, 0, true)
		}
		return h.edit(ctx, cb.ChatID, cb.MsgID, inbox.T(lang, "inbox.title"), nil)
	}
	return nil
}

func (h *Handler) isOwner(userID int64) bool {
	_, err := h.Service.OwnerSettings(h.InstanceID, userID)
	return err == nil
}

// ShowInbox is the owner's /inbox list: a new message; pagination edits it.
func (h *Handler) ShowInbox(ctx context.Context, chatID, ownerID int64) error {
	cb := Callback{FromID: ownerID, ChatID: chatID}
	return h.renderList(ctx, cb, 0, false)
}

func (h *Handler) renderList(ctx context.Context, cb Callback, page int, edit bool) error {
	lang := h.lang(cb.FromID)
	const perPage = 8
	views, total, err := h.Service.ListForOwner(h.InstanceID, cb.FromID, page, perPage)
	if err != nil {
		_, serr := h.send(ctx, cb.ChatID, h.errText(lang, err), nil)
		return serr
	}
	var b strings.Builder
	if total == 0 {
		b.WriteString(inbox.T(lang, "inbox.list_empty"))
	} else {
		b.WriteString(inbox.T(lang, "inbox.list_title", total))
		for _, v := range views {
			// Code, hour and counts only — never identity or text.
			fmt.Fprintf(&b, "\n#%s · %s · ✉️%d 💬%d · %s",
				v.Code, v.LastHour.Format("2006-01-02 15:00"), v.SenderMsgs, v.OwnerMsgs,
				inbox.T(lang, "state."+string(v.State)))
		}
	}
	var kb Keyboard
	for _, v := range views {
		kb = append(kb, []Button{{
			Text: inbox.T(lang, "btn.open_thread", v.Code),
			Data: h.Service.SignCallbackForUser(h.InstanceID, cb.FromID, inbox.ActionOpen, v.Code),
		}})
	}
	var nav []Button
	if page > 0 {
		nav = append(nav, h.btn(cb.FromID, lang, "btn.prev", inbox.ActionPage, inbox.PageCode(page-1)))
	}
	if (page+1)*perPage < total {
		nav = append(nav, h.btn(cb.FromID, lang, "btn.next", inbox.ActionPage, inbox.PageCode(page+1)))
	}
	if len(nav) > 0 {
		kb = append(kb, nav)
	}
	if edit && cb.MsgID != 0 {
		return h.edit(ctx, cb.ChatID, cb.MsgID, b.String(), kb)
	}
	_, err = h.send(ctx, cb.ChatID, b.String(), kb)
	return err
}

// LinkMessage renders the owner's personal link as a durable new message
// (UX standard §1ب: links the user returns to are never edited away).
func (h *Handler) LinkMessage(ctx context.Context, chatID, ownerID int64, ttl time.Duration) error {
	lang := h.lang(ownerID)
	token, expires, err := h.Service.RotateLink(h.InstanceID, ownerID, ttl)
	if err != nil {
		_, serr := h.send(ctx, chatID, h.errText(lang, err), nil)
		return serr
	}
	link := fmt.Sprintf("https://t.me/%s?start=%s", h.BotUsername, inbox.StartPayload(token))
	_, err = h.send(ctx, chatID, inbox.T(lang, "inbox.link_ready", link, expires.Format("2006-01-02")), nil)
	return err
}
