// Package telegram is the bot interaction layer.
//
// UX contract (platform standard):
//   - Navigation, pagination, back, loading and errors EDIT the same
//     message; a lasting result (the AI answer) is a NEW message and
//     the old menu is neutralised so it cannot be tapped again.
//   - Every callback is answered immediately, before heavy work.
//   - Callback data carries only an action and an id — never a price
//     or a balance. The server re-checks instance, user, session state
//     and tier permission on every callback; forged or stale callbacks
//     do nothing but show the home menu.
//   - Premium presentation (custom emoji id / button style) is added
//     only when the instance enables it, with automatic fallback to a
//     plain button if the API rejects it. Meaning never depends on it.
package telegram

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/mrjvadi/products/ai-credit/internal/ai"
	"github.com/mrjvadi/products/ai-credit/internal/i18n"
	"github.com/mrjvadi/products/ai-credit/internal/ledger"
	"github.com/mrjvadi/products/ai-credit/internal/model"
	"github.com/mrjvadi/products/ai-credit/internal/service"
)

// Button is one inline button. Style and IconCustomEmojiID are the
// premium fields; both are omitted for non-premium bots (fallback).
type Button struct {
	Text              string `json:"text"`
	CallbackData      string `json:"callback_data"`
	Style             string `json:"style,omitempty"`
	IconCustomEmojiID string `json:"icon_custom_emoji_id,omitempty"`
}

// Keyboard is rows of buttons (max 2 per row for fa/en labels).
type Keyboard [][]Button

// Message is an outgoing bot message.
type Message struct {
	ChatID   int64
	Text     string
	Keyboard Keyboard
}

// ErrPremiumUnsupported is returned by a transport when the Bot API
// rejects premium fields; the handler retries plain automatically.
var ErrPremiumUnsupported = errors.New("telegram: premium fields unsupported")

// Transport is the Bot API surface this product uses. Production wires
// kit/run's telegram client; tests use a recording fake.
type Transport interface {
	Send(ctx context.Context, msg Message) (messageID int64, err error)
	Edit(ctx context.Context, chatID, messageID int64, msg Message) error
	AnswerCallback(ctx context.Context, callbackID, text string) error
}

// Update is the subset of a telegram update this bot consumes.
type Update struct {
	UpdateID int64
	// Message fields (zero when this is a callback).
	ChatID    int64
	UserID    int64
	MessageID int64
	Text      string
	// Callback fields.
	CallbackID   string
	CallbackData string
	CallbackMsg  int64 // message the button belongs to
}

// session is server-side state for one user in one instance. Callback
// actions are validated against it, so a forged callback cannot skip
// steps or act on another user's flow.
type session struct {
	tier       model.Tier
	lastPrompt string
	lastTier   model.Tier
	// pendingRetry / pendingNew bind a money- or memory-changing
	// button to the exact attempt/message that created it. The
	// callback carries only an unguessable one-time token; a stale
	// button from an old message matches nothing and charges or
	// clears nothing.
	pendingRetry *pendingAction
	pendingNew   *pendingAction
}

// pendingAction is one armed confirmable action (retry / new chat).
type pendingAction struct {
	token  string
	prompt string // retry only: the exact failed prompt
	tier   model.Tier
	msgID  int64 // message the button belongs to (0 = unknown)
}

func newToken() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "" // fail closed: no token, button never validates
	}
	return hex.EncodeToString(b[:])
}

func validToken(t string) bool {
	if len(t) != 16 {
		return false
	}
	for _, r := range t {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// Handler serves one rented instance.
type Handler struct {
	InstanceID string
	Svc        *service.Service
	T          Transport

	mu       sync.Mutex
	sessions map[int64]*session
	seen     map[int64]bool // update dedup
}

func New(instanceID string, svc *service.Service, t Transport) *Handler {
	return &Handler{
		InstanceID: instanceID, Svc: svc, T: t,
		sessions: map[int64]*session{}, seen: map[int64]bool{},
	}
}

func (h *Handler) lang(userID int64) i18n.Lang {
	return i18n.Normalize(h.Svc.Lang(h.InstanceID, userID))
}

func (h *Handler) sess(userID int64) *session {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.sessions[userID]
	if !ok {
		s = &session{tier: model.TierChatLight}
		h.sessions[userID] = s
	}
	return s
}

// peekPending validates a token against the armed action without
// consuming it (retry first shows its confirmation page).
func (h *Handler) peekPending(userID int64, isRetry bool, token string, msgID int64) (*pendingAction, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.sessions[userID]
	if !ok || !validToken(token) {
		return nil, false
	}
	p := s.pendingNew
	if isRetry {
		p = s.pendingRetry
	}
	if p == nil || p.token != token {
		return nil, false
	}
	if p.msgID != 0 && msgID != 0 && p.msgID != msgID {
		return nil, false
	}
	cp := *p
	return &cp, true
}

// takePending validates and consumes a token atomically, so a double
// tap (or a replayed callback) can never run the action twice.
func (h *Handler) takePending(userID int64, isRetry bool, token string, msgID int64) (*pendingAction, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.sessions[userID]
	if !ok || !validToken(token) {
		return nil, false
	}
	p := s.pendingNew
	if isRetry {
		p = s.pendingRetry
	}
	if p == nil || p.token != token {
		return nil, false
	}
	if p.msgID != 0 && msgID != 0 && p.msgID != msgID {
		return nil, false
	}
	if isRetry {
		s.pendingRetry = nil
	} else {
		s.pendingNew = nil
	}
	cp := *p
	return &cp, true
}

func (h *Handler) armPending(userID int64, isRetry bool, p *pendingAction) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.sessions[userID]
	if !ok {
		s = &session{tier: model.TierChatLight}
		h.sessions[userID] = s
	}
	if isRetry {
		s.pendingRetry = p
	} else {
		s.pendingNew = p
	}
}

// Handle processes one update. Duplicate update ids are dropped, so a
// redelivered update never charges or answers twice.
func (h *Handler) Handle(ctx context.Context, u Update) {
	h.mu.Lock()
	if h.seen[u.UpdateID] {
		h.mu.Unlock()
		return
	}
	h.seen[u.UpdateID] = true
	h.mu.Unlock()

	if u.CallbackID != "" {
		h.handleCallback(ctx, u)
		return
	}
	h.handleMessage(ctx, u)
}

func (h *Handler) handleMessage(ctx context.Context, u Update) {
	lang := h.lang(u.UserID)
	switch strings.TrimSpace(u.Text) {
	case "/start", "/menu":
		h.sendHome(ctx, u.ChatID, u.UserID)
		return
	case "/balance":
		h.send(ctx, Message{ChatID: u.ChatID, Text: h.balanceText(u.UserID, lang), Keyboard: h.homeKeyboard(lang)})
		return
	case "/help":
		h.send(ctx, Message{ChatID: u.ChatID, Text: i18n.T(lang, "help_title") + "\n\n" + i18n.T(lang, "help_body"), Keyboard: h.homeKeyboard(lang)})
		return
	}
	if strings.TrimSpace(u.Text) == "" {
		h.send(ctx, Message{ChatID: u.ChatID, Text: i18n.T(lang, "send_text_hint"),
			Keyboard: h.homeKeyboard(lang)})
		return
	}
	s := h.sess(u.UserID)
	h.ask(ctx, u.ChatID, u.UserID, s.tier, u.Text, fmt.Sprintf("upd:%d", u.UpdateID), 0)
}

// ask runs the AI flow: loading edit (when editing a menu), then the
// answer as a NEW lasting message; errors edit in place with retry.
func (h *Handler) ask(ctx context.Context, chatID, userID int64, tier model.Tier, prompt, idemKey string, editMsgID int64) {
	lang := h.lang(userID)
	s := h.sess(userID)
	s.lastPrompt, s.lastTier = prompt, tier
	// A new attempt invalidates every older retry button: it can no
	// longer re-ask a different (the latest) question and charge.
	h.armPending(userID, true, nil)

	loading := Message{ChatID: chatID, Text: i18n.T(lang, "thinking")}
	loadingID := editMsgID
	if editMsgID != 0 {
		_ = h.edit(ctx, chatID, editMsgID, loading)
	} else {
		loadingID, _ = h.send(ctx, loading)
	}

	res, err := h.Svc.Ask(ctx, service.AskRequest{
		InstanceID: h.InstanceID, UserID: userID, Tier: tier,
		Prompt: prompt, IdempotencyKey: idemKey,
	})
	if err != nil {
		// Error: edit the same message, understandable text, retry.
		text, retryable := h.errorText(lang, err)
		kb := Keyboard{}
		var retryToken string
		if retryable {
			// Retry is bound to THIS failed attempt with a one-time
			// token; tapping it first asks for confirmation with the
			// credit cost, it never charges by itself.
			retryToken = newToken()
			h.armPending(userID, true, &pendingAction{
				token: retryToken, prompt: prompt, tier: tier, msgID: loadingID,
			})
			kb = append(kb, []Button{h.btn(lang, "retry", "a:retry:"+retryToken)})
		}
		if errors.Is(err, ledger.ErrNoCredit) {
			kb = append(kb, []Button{h.btn(lang, "menu_buy", "a:buy")})
		}
		kb = append(kb, []Button{h.btn(lang, "home", "a:home")})
		if loadingID != 0 {
			_ = h.edit(ctx, chatID, loadingID, Message{ChatID: chatID, Text: text, Keyboard: kb})
		} else if id, serr := h.send(ctx, Message{ChatID: chatID, Text: text, Keyboard: kb}); serr == nil && retryToken != "" {
			if p, ok := h.peekPending(userID, true, retryToken, 0); ok {
				p.msgID = id
				h.armPending(userID, true, p)
			}
		}
		return
	}

	text := res.Text
	if res.Cached {
		text += "\n" + i18n.T(lang, "cached_note")
	}
	text += i18n.T(lang, "answer_footer", i18n.TierName(lang, string(tier)), res.BalanceLeft)
	kb := Keyboard{
		{h.btn(lang, "new_chat", "a:new"), h.btn(lang, "report", "a:report")},
		{h.btn(lang, "menu_balance", "a:bal"), h.btn(lang, "home", "a:home")},
	}
	// Lasting result: new message. The loading/menu message is
	// neutralised (buttons removed) so it cannot be tapped again.
	h.send(ctx, Message{ChatID: chatID, Text: text, Keyboard: kb})
	if loadingID != 0 {
		_ = h.edit(ctx, chatID, loadingID, Message{ChatID: chatID, Text: i18n.T(lang, "thinking") + " ✅"})
	}
}

func (h *Handler) errorText(lang i18n.Lang, err error) (string, bool) {
	switch {
	case errors.Is(err, ledger.ErrNoCredit):
		return i18n.T(lang, "no_credit_title") + "\n" + i18n.T(lang, "no_credit_body"), false
	case errors.Is(err, ledger.ErrDailyCap):
		return i18n.T(lang, "daily_cap_title") + "\n" + i18n.T(lang, "daily_cap_body"), false
	case errors.Is(err, ledger.ErrCostCap):
		return i18n.T(lang, "cost_cap_title") + "\n" + i18n.T(lang, "cost_cap_body"), false
	case errors.Is(err, service.ErrRateLimited):
		return i18n.T(lang, "rate_limited"), true
	case errors.Is(err, service.ErrBusy):
		return i18n.T(lang, "busy_title") + "\n" + i18n.T(lang, "busy_body"), true
	case errors.Is(err, service.ErrTierUnavailable), errors.Is(err, service.ErrSubscription):
		return i18n.T(lang, "tier_unavailable"), false
	case errors.Is(err, ai.ErrTooLong):
		return i18n.T(lang, "input_too_long"), false
	case errors.Is(err, ai.ErrContentBlocked):
		return i18n.T(lang, "content_blocked"), false
	default:
		return i18n.T(lang, "provider_error"), true
	}
}

// handleCallback answers immediately, validates the action against
// server-side state, then edits the same message (navigation rule).
func (h *Handler) handleCallback(ctx context.Context, u Update) {
	lang := h.lang(u.UserID)
	action, arg, ok := parseCallback(u.CallbackData)
	// Immediate answer, before any heavy work (UX standard §3).
	// Report is the exception: Telegram accepts one answer per
	// callback, so its single answer carries the thank-you text.
	if !(ok && action == "report") {
		_ = h.T.AnswerCallback(ctx, u.CallbackID, "")
	}
	if !ok {
		h.editHome(ctx, u, i18n.T(lang, "stale_menu"))
		return
	}
	s := h.sess(u.UserID)

	switch action {
	case "home":
		h.editHome(ctx, u, "")
	case "ask":
		h.edit(ctx, u.ChatID, u.CallbackMsg, Message{
			ChatID: u.ChatID, Text: i18n.T(lang, "choose_tier"),
			Keyboard: h.tierKeyboard(lang),
		})
	case "tier":
		tier := model.Tier(arg)
		st, _ := h.Svc.Settings(h.InstanceID)
		// Forged tier (not enabled on this instance / free plan) is
		// refused server-side, whatever the button claimed.
		if !st.TierAllowed(tier) {
			h.edit(ctx, u.ChatID, u.CallbackMsg, Message{
				ChatID: u.ChatID, Text: i18n.T(lang, "tier_unavailable"),
				Keyboard: h.tierKeyboard(lang),
			})
			return
		}
		s.tier = tier
		h.edit(ctx, u.ChatID, u.CallbackMsg, Message{
			ChatID:   u.ChatID,
			Text:     i18n.T(lang, "tier_chosen", i18n.TierName(lang, arg)),
			Keyboard: Keyboard{{h.btn(lang, "back", "a:ask"), h.btn(lang, "home", "a:home")}},
		})
	case "bal":
		h.edit(ctx, u.ChatID, u.CallbackMsg, Message{
			ChatID: u.ChatID, Text: h.balanceText(u.UserID, lang),
			Keyboard: h.homeKeyboard(lang),
		})
	case "help":
		h.edit(ctx, u.ChatID, u.CallbackMsg, Message{
			ChatID:   u.ChatID,
			Text:     i18n.T(lang, "help_title") + "\n\n" + i18n.T(lang, "help_body"),
			Keyboard: h.homeKeyboard(lang),
		})
	case "hist":
		page, _ := strconv.Atoi(arg)
		h.edit(ctx, u.ChatID, u.CallbackMsg, Message{
			ChatID: u.ChatID, Text: h.historyText(u.UserID, lang, page),
			Keyboard: h.historyKeyboard(u.UserID, lang, page),
		})
	case "lang":
		if arg == "fa" || arg == "en" {
			h.Svc.SetLang(h.InstanceID, u.UserID, arg)
			lang = i18n.Normalize(arg)
			h.editHome(ctx, u, i18n.T(lang, "lang_changed"))
			return
		}
		h.edit(ctx, u.ChatID, u.CallbackMsg, Message{
			ChatID: u.ChatID, Text: i18n.T(lang, "lang_title"),
			Keyboard: Keyboard{
				{{Text: i18n.T(lang, "lang_fa"), CallbackData: "a:lang:fa"},
					{Text: i18n.T(lang, "lang_en"), CallbackData: "a:lang:en"}},
				{h.btn(lang, "back", "a:home")},
			},
		})
	case "new":
		// Never clear memory on this tap and never edit the lasting
		// answer away: send a separate confirmation that says the
		// conversation memory will be cleared.
		tier := s.lastTier
		if tier == "" {
			tier = s.tier
		}
		token := newToken()
		h.armPending(u.UserID, false, &pendingAction{token: token, tier: tier})
		id, _ := h.send(ctx, Message{
			ChatID: u.ChatID, Text: i18n.T(lang, "new_chat_confirm"),
			Keyboard: Keyboard{
				{{Text: i18n.T(lang, "new_chat_yes"), CallbackData: "a:newok:" + token}},
				{h.btn(lang, "cancel", "a:newcancel:"+token)},
			},
		})
		if id != 0 {
			if p, ok := h.peekPending(u.UserID, false, token, 0); ok {
				p.msgID = id
				h.armPending(u.UserID, false, p)
			}
		}
	case "newok":
		p, valid := h.takePending(u.UserID, false, arg, u.CallbackMsg)
		if !valid {
			h.editHome(ctx, u, i18n.T(lang, "stale_menu"))
			return
		}
		h.Svc.NewChat(h.InstanceID, u.UserID, p.tier)
		h.edit(ctx, u.ChatID, u.CallbackMsg, Message{
			ChatID: u.ChatID, Text: i18n.T(lang, "new_chat_done"),
			Keyboard: h.homeKeyboard(lang),
		})
	case "newcancel":
		if _, valid := h.takePending(u.UserID, false, arg, u.CallbackMsg); !valid {
			h.editHome(ctx, u, i18n.T(lang, "stale_menu"))
			return
		}
		h.edit(ctx, u.ChatID, u.CallbackMsg, Message{
			ChatID: u.ChatID, Text: i18n.T(lang, "cancelled"),
			Keyboard: h.homeKeyboard(lang),
		})
	case "buy":
		h.edit(ctx, u.ChatID, u.CallbackMsg, Message{
			ChatID: u.ChatID,
			Text:   i18n.T(lang, "buy_title") + "\n\n" + i18n.T(lang, "buy_body"),
			Keyboard: Keyboard{
				{h.btn(lang, "buy_request", "a:buyreq")},
				{h.btn(lang, "home", "a:home")},
			},
		})
	case "buyreq":
		sent := h.Svc.RequestCredit(h.InstanceID, u.UserID, s.tier)
		text := i18n.T(lang, "buy_already")
		if sent {
			text = i18n.T(lang, "buy_sent")
			if st, ok := h.Svc.Settings(h.InstanceID); ok && st.OwnerID != 0 && st.OwnerID != u.UserID {
				h.send(ctx, Message{
					ChatID: st.OwnerID,
					Text: i18n.T(h.lang(st.OwnerID), "buy_owner_note",
						u.UserID, i18n.TierName(h.lang(st.OwnerID), string(s.tier))),
				})
			}
		}
		h.edit(ctx, u.ChatID, u.CallbackMsg, Message{
			ChatID: u.ChatID, Text: text, Keyboard: h.homeKeyboard(lang),
		})
	case "report":
		h.Svc.ReportAnswer(h.InstanceID, u.UserID, s.lastTier)
		_ = h.T.AnswerCallback(ctx, u.CallbackID, i18n.T(lang, "report_done"))
	case "retry":
		// A stale/legacy retry button (no token, wrong message, or
		// superseded by a newer question) charges nothing.
		p, valid := h.peekPending(u.UserID, true, arg, u.CallbackMsg)
		if !valid {
			h.editHome(ctx, u, i18n.T(lang, "stale_menu"))
			return
		}
		// Fresh retry still confirms first, with the credit cost.
		h.edit(ctx, u.ChatID, u.CallbackMsg, Message{
			ChatID: u.ChatID,
			Text:   i18n.T(lang, "retry_confirm", i18n.TierName(lang, string(p.tier))),
			Keyboard: Keyboard{
				{{Text: i18n.T(lang, "retry_yes"), CallbackData: "a:retryok:" + p.token}},
				{h.btn(lang, "cancel", "a:retrycancel:"+p.token)},
			},
		})
	case "retryok":
		p, valid := h.takePending(u.UserID, true, arg, u.CallbackMsg)
		if !valid {
			h.editHome(ctx, u, i18n.T(lang, "stale_menu"))
			return
		}
		// Token consumed before the attempt and reused as the
		// idempotency key: a double tap cannot charge twice.
		h.ask(ctx, u.ChatID, u.UserID, p.tier, p.prompt,
			"retry:"+p.token, u.CallbackMsg)
	case "retrycancel":
		if _, valid := h.takePending(u.UserID, true, arg, u.CallbackMsg); !valid {
			h.editHome(ctx, u, i18n.T(lang, "stale_menu"))
			return
		}
		h.editHome(ctx, u, i18n.T(lang, "cancelled"))
	case "cancel":
		h.edit(ctx, u.ChatID, u.CallbackMsg, Message{
			ChatID: u.ChatID, Text: i18n.T(lang, "cancelled"),
			Keyboard: h.homeKeyboard(lang),
		})
	default:
		h.editHome(ctx, u, i18n.T(lang, "stale_menu"))
	}
}

// parseCallback accepts only the known action vocabulary. Anything
// else (forged data, prices, foreign ids) is rejected.
func parseCallback(data string) (action, arg string, ok bool) {
	if len(data) > 64 || !strings.HasPrefix(data, "a:") {
		return "", "", false
	}
	parts := strings.SplitN(data[2:], ":", 2)
	action = parts[0]
	if len(parts) == 2 {
		arg = parts[1]
	}
	switch action {
	case "home", "ask", "bal", "help", "new", "report", "cancel", "buy", "buyreq":
		return action, "", arg == ""
	case "retry", "retryok", "retrycancel", "newok", "newcancel":
		// Empty arg = a legacy button from before tokens; it parses
		// so the handler can answer "stale menu" instead of acting.
		return action, arg, arg == "" || validToken(arg)
	case "tier":
		return action, arg, model.Tier(arg).Valid()
	case "hist":
		n, err := strconv.Atoi(arg)
		return action, arg, err == nil && n >= 0 && n < 1000
	case "lang":
		return action, arg, arg == "" || arg == "fa" || arg == "en"
	}
	return "", "", false
}

func (h *Handler) balanceText(userID int64, lang i18n.Lang) string {
	st, _ := h.Svc.Settings(h.InstanceID)
	bal := h.Svc.Balances(h.InstanceID, userID)
	var b strings.Builder
	b.WriteString(i18n.T(lang, "balance_title") + "\n")
	for _, t := range model.AllTiers {
		if st.TierAllowed(t) {
			b.WriteString("\n" + i18n.T(lang, "balance_line", i18n.TierName(lang, string(t)), bal[t]))
		}
	}
	b.WriteString("\n\n" + i18n.T(lang, "daily_free_left", h.Svc.DailyFreeLeft(h.InstanceID, userID)))
	if st.AdsMandatory() {
		b.WriteString("\n" + i18n.T(lang, "free_plan_note"))
	}
	return b.String()
}

const historyPageSize = 8

func (h *Handler) historyText(userID int64, lang i18n.Lang, page int) string {
	items := h.Svc.Ledger.History(h.InstanceID, userID, 200)
	if len(items) == 0 {
		return i18n.T(lang, "history_title") + "\n\n" + i18n.T(lang, "history_empty")
	}
	start := page * historyPageSize
	if start >= len(items) {
		start = 0
		page = 0
	}
	end := start + historyPageSize
	if end > len(items) {
		end = len(items)
	}
	var b strings.Builder
	b.WriteString(i18n.T(lang, "history_title") + "\n")
	for _, u := range items[start:end] {
		status := i18n.T(lang, "status_settled")
		if u.Status != ledger.StatusSettled {
			status = i18n.T(lang, "status_refunded")
		}
		b.WriteString("\n• " + i18n.T(lang, "history_line", i18n.TierName(lang, string(u.Tier)), status))
	}
	pages := (len(items) + historyPageSize - 1) / historyPageSize
	b.WriteString("\n\n" + i18n.T(lang, "page_of", page+1, pages))
	return b.String()
}

func (h *Handler) historyKeyboard(userID int64, lang i18n.Lang, page int) Keyboard {
	items := h.Svc.Ledger.History(h.InstanceID, userID, 200)
	pages := (len(items) + historyPageSize - 1) / historyPageSize
	row := []Button{}
	if page > 0 {
		row = append(row, h.btn(lang, "prev", fmt.Sprintf("a:hist:%d", page-1)))
	}
	if page < pages-1 {
		row = append(row, h.btn(lang, "next", fmt.Sprintf("a:hist:%d", page+1)))
	}
	kb := Keyboard{}
	if len(row) > 0 {
		kb = append(kb, row)
	}
	return append(kb, []Button{h.btn(lang, "back", "a:home")})
}

func (h *Handler) tierKeyboard(lang i18n.Lang) Keyboard {
	st, _ := h.Svc.Settings(h.InstanceID)
	bal := h.Svc.Balances(h.InstanceID, 0)
	_ = bal
	kb := Keyboard{}
	row := []Button{}
	for _, t := range model.AllTiers {
		if !st.TierAllowed(t) {
			continue // a meaningless button is not shown at all
		}
		row = append(row, Button{
			Text: fmt.Sprintf("%s · 1 %s", i18n.TierName(lang, string(t)), i18n.T(lang, "credit_word")), CallbackData: "a:tier:" + string(t),
		})
		if len(row) == 2 {
			kb = append(kb, row)
			row = []Button{}
		}
	}
	if len(row) > 0 {
		kb = append(kb, row)
	}
	kb = append(kb, []Button{h.btn(lang, "back", "a:home")})
	return h.premium(kb)
}

func (h *Handler) homeKeyboard(lang i18n.Lang) Keyboard {
	return h.premium(Keyboard{
		{h.btn(lang, "menu_ask", "a:ask")},
		{h.btn(lang, "menu_buy", "a:buy")},
		{h.btn(lang, "menu_balance", "a:bal"), h.btn(lang, "menu_history", "a:hist:0")},
		{h.btn(lang, "menu_help", "a:help"), h.btn(lang, "menu_lang", "a:lang")},
	})
}

// btn builds a labelled button from the catalogue.
func (h *Handler) btn(lang i18n.Lang, key, data string) Button {
	return Button{Text: i18n.T(lang, key), CallbackData: data}
}

// premium decorates the primary button when the instance enables
// premium presentation. Plain fallback is automatic in send/edit.
func (h *Handler) premium(kb Keyboard) Keyboard {
	st, _ := h.Svc.Settings(h.InstanceID)
	if !st.Premium || len(kb) == 0 || len(kb[0]) == 0 {
		return kb
	}
	kb[0][0].Style = "primary"
	return kb
}

func (h *Handler) sendHome(ctx context.Context, chatID, userID int64) {
	lang := h.lang(userID)
	st, _ := h.Svc.Settings(h.InstanceID)
	body := st.WelcomeText
	if body == "" {
		body = i18n.T(lang, "welcome_body")
	}
	text := i18n.T(lang, "welcome_title") + "\n\n" + body +
		"\n\n" + i18n.T(lang, "daily_free_left", h.Svc.DailyFreeLeft(h.InstanceID, userID))
	h.send(ctx, Message{ChatID: chatID, Text: text, Keyboard: h.homeKeyboard(lang)})
}

func (h *Handler) editHome(ctx context.Context, u Update, note string) {
	lang := h.lang(u.UserID)
	st, _ := h.Svc.Settings(h.InstanceID)
	body := st.WelcomeText
	if body == "" {
		body = i18n.T(lang, "welcome_body")
	}
	text := i18n.T(lang, "welcome_title") + "\n\n" + body
	if note != "" {
		text = note + "\n\n" + text
	}
	kb := h.homeKeyboard(lang)
	if note != "" {
		// Stale/cancelled pages always carry an explicit Home button.
		kb = append(kb, []Button{h.btn(lang, "home", "a:home")})
	}
	h.edit(ctx, u.ChatID, u.CallbackMsg, Message{
		ChatID: u.ChatID, Text: text, Keyboard: kb,
	})
}

// send/edit implement the premium fallback: if the API rejects premium
// fields, retry once with plain buttons; the user never sees the error.
func (h *Handler) send(ctx context.Context, msg Message) (int64, error) {
	id, err := h.T.Send(ctx, msg)
	if errors.Is(err, ErrPremiumUnsupported) {
		return h.T.Send(ctx, Message{ChatID: msg.ChatID, Text: msg.Text, Keyboard: plain(msg.Keyboard)})
	}
	return id, err
}

func (h *Handler) edit(ctx context.Context, chatID, msgID int64, msg Message) error {
	err := h.T.Edit(ctx, chatID, msgID, msg)
	if errors.Is(err, ErrPremiumUnsupported) {
		return h.T.Edit(ctx, chatID, msgID, Message{ChatID: msg.ChatID, Text: msg.Text, Keyboard: plain(msg.Keyboard)})
	}
	return err
}

func plain(kb Keyboard) Keyboard {
	out := make(Keyboard, len(kb))
	for i, row := range kb {
		out[i] = make([]Button, len(row))
		for j, b := range row {
			b.Style = ""
			b.IconCustomEmojiID = ""
			out[i][j] = b
		}
	}
	return out
}
