// Package bot is the Telegram-facing logic, transport-agnostic: a Sender
// interface abstracts the Bot API so flows are fully testable locally with
// fake data (no real Telegram in v1).
//
// UX standard compliance:
//   - navigation / pagination / back / wizard steps / loading / errors
//     EDIT the same message; delivered files and payment receipts are NEW
//     messages that stay in history;
//   - every callback is answered immediately, before any heavy work;
//   - callback data carries only an action + a per-menu nonce (no price,
//     no plan trust): forged/stale callbacks are rejected, prices are read
//     server-side;
//   - fa/en complete, short professional texts, grouped settings;
//   - premium custom emoji / button style only when detected as supported,
//     always with a plain fallback carrying the same meaning.
package bot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"html"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/mrjvadi/products/downloader/internal/domain"
	"github.com/mrjvadi/products/downloader/internal/i18n"
	"github.com/mrjvadi/products/downloader/internal/linkparse"
	"github.com/mrjvadi/products/downloader/internal/service"
)

// Button is one inline button. Style is only set when the Bot API version
// in use really supports button styles and the bot is premium; otherwise
// it stays empty (safe fallback, meaning never carried by colour alone).
type Button struct {
	Text  string
	Data  string
	URL   string
	Style string
}

// Message is a text message with optional inline keyboard.
type Message struct {
	Text          string
	Buttons       [][]Button
	CustomEmojiID string // premium only; empty = plain fallback
}

// FileDelivery is the final, durable result: always a NEW message.
type FileDelivery struct {
	Media   domain.Media
	FileID  string // reuse when set (layer-2 cache)
	Caption string
	Buttons [][]Button
}

// Sender abstracts the Telegram Bot API surface used here.
type Sender interface {
	Send(chatID int64, m Message) (msgID int64, err error)
	Edit(chatID, msgID int64, m Message) error
	AnswerCallback(callbackID, text string) error
	SendFile(chatID int64, f FileDelivery) (fileID string, err error)
}

// Bot handles updates for one instance.
type Bot struct {
	Svc    *service.Service
	Sender Sender

	// Premium appearance, enabled only on detection, never assumed.
	Premium             bool
	SupportsButtonStyle bool
	PremiumEmojiID      string

	seq atomic.Int64
	wg  sync.WaitGroup

	mu         sync.Mutex
	pendingPay map[string]pendingPay // one-time pay tokens from confirm screens
	reported   map[string]bool       // user+shortcode report dedup
}

// pendingPay binds a pay button to the exact confirmation screen that
// created it: tier/months/amount live server-side, never in callback
// data, and the token is consumed before charging.
type pendingPay struct {
	userID int64
	chatID int64
	tier   domain.Tier
	months int
}

func randToken() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return ""
	}
	return hex.EncodeToString(b[:])
}

// WaitIdle blocks until async deliveries finish (tests, graceful stop).
func (b *Bot) WaitIdle() { b.wg.Wait() }

func (b *Bot) lang(userID int64) i18n.Lang {
	return b.Svc.Shared.Store.Lang(b.Svc.InstanceID, userID)
}

// nonce issues and stores a fresh menu nonce for this user/chat; buttons
// of older menus become stale and are rejected.
func (b *Bot) nonce(userID, chatID int64) string {
	n := randToken()[:16] // unguessable; older menus become stale
	b.Svc.Shared.Store.SetMenuNonce(b.Svc.InstanceID, userID, chatID, n)
	return n
}

func cb(nonce, action string, args ...string) string {
	parts := append([]string{"dl1", nonce, action}, args...)
	return strings.Join(parts, ".")
}

func (b *Bot) btn(text, data string) Button {
	btn := Button{Text: text, Data: data}
	if b.Premium && b.SupportsButtonStyle {
		btn.Style = "primary"
	}
	return btn
}

func (b *Bot) msg(text string, rows [][]Button) Message {
	m := Message{Text: text, Buttons: rows}
	if b.Premium && b.PremiumEmojiID != "" {
		m.CustomEmojiID = b.PremiumEmojiID
	}
	return m
}

// homeMessage renders the main menu (edit target for navigation).
func (b *Bot) homeMessage(userID, chatID int64) Message {
	lang := b.lang(userID)
	n := b.nonce(userID, chatID)
	t := func(k i18n.Key) string { return i18n.T(lang, k) }
	text := t(i18n.Welcome) + "\n\n" + t(i18n.WelcomeSub) + "\n" + t(i18n.SendLinkHint)
	return b.msg(text, [][]Button{
		{b.btn(t(i18n.BtnQuota), cb(n, "quota")), b.btn(t(i18n.BtnPlans), cb(n, "plans"))},
		{b.btn(t(i18n.BtnHistory), cb(n, "history", "0")), b.btn(t(i18n.BtnTerms), cb(n, "terms"))},
		{b.btn(t(i18n.BtnLanguage), cb(n, "lang"))},
	})
}

func (b *Bot) navRow(lang i18n.Lang, n string) []Button {
	// One clear way back, not two buttons doing the same thing.
	return []Button{b.btn(i18n.T(lang, i18n.BtnHome), cb(n, "home"))}
}

// staleReply answers the callback exactly once with a visible stale
// note and sends a fresh home message; the old message is left alone.
func (b *Bot) staleReply(callbackID string, userID, chatID int64, lang i18n.Lang) {
	_ = b.Sender.AnswerCallback(callbackID, i18n.T(lang, i18n.StaleMenu))
	n := b.nonce(userID, chatID)
	_, _ = b.Sender.Send(chatID, b.msg(i18n.T(lang, i18n.StaleMenu),
		[][]Button{{b.btn(i18n.T(lang, i18n.BtnHome), cb(n, "home"))}}))
}

// HandleMessage processes a text message: /start, or a link anywhere in
// the text.
func (b *Bot) HandleMessage(ctx context.Context, userID, chatID int64, text, langCode string) {
	store := b.Svc.Shared.Store
	store.TouchUser(b.Svc.InstanceID, userID, i18n.Parse(langCode))
	lang := b.lang(userID)

	if strings.HasPrefix(strings.TrimSpace(text), "/start") {
		_, _ = b.Sender.Send(chatID, b.homeMessage(userID, chatID))
		return
	}
	link, err := linkparse.Extract(text)
	if err != nil {
		n := b.nonce(userID, chatID)
		_, _ = b.Sender.Send(chatID, b.msg(i18n.T(lang, i18n.ErrNotInstagram),
			[][]Button{b.navRow(lang, n)}))
		return
	}
	b.submitLink(ctx, userID, chatID, link)
}

// submitLink runs the download flow: processing message (edited through
// queued → done), file as a new message, errors edited with retry.
func (b *Bot) submitLink(ctx context.Context, userID, chatID int64, link linkparse.Link) {
	lang := b.lang(userID)
	ticket, err := b.Svc.Submit(ctx, userID, link)
	if err != nil {
		_, _ = b.Sender.Send(chatID, b.errorMessage(userID, chatID, lang, err, link))
		return
	}
	statusText := i18n.T(lang, i18n.Processing)
	if ticket.Status == domain.JobQueued && ticket.Position > 1 {
		statusText = i18n.T(lang, i18n.Queued, num(lang, ticket.Position))
	}
	msgID, _ := b.Sender.Send(chatID, b.msg(statusText, nil))

	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		res := <-ticket.Done
		if res.Err != nil {
			_ = b.Sender.Edit(chatID, msgID,
				b.errorMessage(userID, chatID, lang, res.Err, link))
			return
		}
		caption := b.caption(lang, res.Media, link)
		report := Button{Text: i18n.T(lang, i18n.BtnReport),
			Data: cb("file", "report", res.Media.Shortcode)}
		fileID, ferr := b.Sender.SendFile(chatID, FileDelivery{
			Media: res.Media, FileID: res.FileID, Caption: caption,
			Buttons: [][]Button{{report}},
		})
		if ferr != nil {
			_ = b.Sender.Edit(chatID, msgID, b.errorMessage(userID, chatID, lang,
				&service.Error{Kind: service.KindGeneric, Err: ferr}, link))
			return
		}
		if fileID != "" && res.FileID == "" {
			b.Svc.RememberFileID(res.Media, fileID)
		}
		// Neutralise the processing message so it is not clickable again.
		_ = b.Sender.Edit(chatID, msgID, b.msg(i18n.T(lang, i18n.Delivered), nil))
	}()
}

func (b *Bot) caption(lang i18n.Lang, m domain.Media, link linkparse.Link) string {
	owner := m.Owner
	if owner == "" {
		owner = "instagram"
	}
	// Escape everything user/content-controlled (HTML injection guard).
	return i18n.T(lang, i18n.SourceLine,
		html.EscapeString(owner), html.EscapeString(link.Canonical))
}

// errorMessage maps a classified error to a clear, actionable message.
func (b *Bot) errorMessage(userID, chatID int64, lang i18n.Lang, err error, link linkparse.Link) Message {
	kind := service.KindGeneric
	var joinURLs []string
	if se, ok := err.(*service.Error); ok {
		kind, joinURLs = se.Kind, se.JoinURLs
	}
	key := map[service.ErrKind]i18n.Key{
		service.KindPrivate:   i18n.ErrPrivate,
		service.KindNotFound:  i18n.ErrNotFound,
		service.KindQuota:     i18n.ErrQuota,
		service.KindQueueFull: i18n.ErrQueueFull,
		service.KindBusy:      i18n.ErrBusy,
		service.KindRateLimit: i18n.ErrRateLimit,
		service.KindBlocked:   i18n.ErrBlocked,
		service.KindJoinFirst: i18n.ErrJoinFirst,
		service.KindTooLarge:  i18n.ErrTooLarge,
	}[kind]
	if key == "" {
		key = i18n.ErrGeneric
	}
	n := b.nonce(userID, chatID)
	var rows [][]Button
	switch kind {
	case service.KindJoinFirst:
		for _, u := range joinURLs {
			rows = append(rows, []Button{{Text: joinLabel(lang, u), URL: u}})
		}
		rows = append(rows, []Button{b.btn(i18n.T(lang, i18n.BtnCheck),
			cb(n, "retry", link.Shortcode))})
	case service.KindQuota:
		rows = append(rows, []Button{b.btn(i18n.T(lang, i18n.BtnPlans), cb(n, "plans"))})
	case service.KindGeneric, service.KindQueueFull, service.KindRateLimit, service.KindBusy:
		if link.Shortcode != "" {
			rows = append(rows, []Button{b.btn(i18n.T(lang, i18n.BtnRetry),
				cb(n, "retry", link.Shortcode))})
		}
	}
	rows = append(rows, b.navRow(lang, n))
	return b.msg(i18n.T(lang, key), rows)
}

// HandleCallback processes one inline-button tap. The callback is answered
// FIRST, always; then the nonce/action are validated (forged or stale
// taps do nothing); navigation edits the same message.
func (b *Bot) HandleCallback(ctx context.Context, callbackID string,
	userID, chatID, msgID int64, data string) {
	lang := b.lang(userID)
	parts := strings.Split(data, ".")
	if len(parts) < 3 || parts[0] != "dl1" {
		b.staleReply(callbackID, userID, chatID, lang)
		return
	}
	nonce, action, args := parts[1], parts[2], parts[3:]

	// Report lives under delivered files (durable messages) without a
	// menu nonce; it only files a request and is deduped per user+file.
	if action == "report" && nonce == "file" && len(args) == 1 && validCode(args[0]) {
		key := fmt.Sprintf("%d:%s", userID, args[0])
		b.mu.Lock()
		dup := b.reported[key]
		if b.reported == nil {
			b.reported = map[string]bool{}
		}
		b.reported[key] = true
		b.mu.Unlock()
		_ = b.Sender.AnswerCallback(callbackID, i18n.T(lang, i18n.ReportThanks))
		if !dup {
			b.Svc.Report(userID, args[0])
			n := b.nonce(userID, chatID)
			_, _ = b.Sender.Send(chatID, b.msg(i18n.T(lang, i18n.ReportThanks),
				[][]Button{b.navRow(lang, n)}))
		}
		return
	}
	if nonce != b.Svc.Shared.Store.MenuNonce(b.Svc.InstanceID, userID, chatID) {
		b.staleReply(callbackID, userID, chatID, lang)
		return
	}
	// Validate the action fully BEFORE the single answer, so no press
	// ends in silence and a forged pay (current nonce, invented token)
	// can never bypass the confirmation screen.
	var pay *pendingPay
	valid := true
	switch action {
	case "home", "quota", "plans", "terms", "lang", "wallet":
		valid = len(args) == 0
	case "setlang":
		valid = len(args) == 1 && (args[0] == "fa" || args[0] == "en")
	case "history":
		if len(args) == 1 {
			_, err := strconv.Atoi(args[0])
			valid = err == nil
		} else {
			valid = false
		}
	case "buy":
		valid = len(args) == 1 && (args[0] == "pro" || args[0] == "vip")
	case "confirm":
		if len(args) != 2 || (args[0] != "pro" && args[0] != "vip") {
			valid = false
		} else {
			m, err := strconv.Atoi(args[1])
			valid = err == nil && m >= 1 && m <= 12
		}
	case "pay":
		if len(args) != 1 {
			valid = false
			break
		}
		b.mu.Lock()
		if p, ok := b.pendingPay[args[0]]; ok && p.userID == userID && p.chatID == chatID {
			cp := p
			pay = &cp
			delete(b.pendingPay, args[0]) // one-time, consumed pre-charge
		}
		b.mu.Unlock()
		valid = pay != nil
	case "retry":
		valid = len(args) == 1 && validCode(args[0])
	default:
		valid = false
	}
	if !valid {
		b.staleReply(callbackID, userID, chatID, lang)
		return
	}
	_ = b.Sender.AnswerCallback(callbackID, "") // once, before heavy work

	edit := func(m Message) { _ = b.Sender.Edit(chatID, msgID, m) }
	switch action {
	case "home":
		edit(b.homeMessage(userID, chatID))
	case "quota":
		edit(b.quotaMessage(userID, chatID))
	case "plans":
		edit(b.plansMessage(userID, chatID))
	case "wallet":
		n := b.nonce(userID, chatID)
		edit(b.msg(i18n.T(lang, i18n.WalletTitle)+"\n\n"+i18n.T(lang, i18n.WalletBody),
			[][]Button{
				{b.btn(i18n.T(lang, i18n.BtnWallet), cb(n, "wallet"))},
				{b.btn(i18n.T(lang, i18n.BtnPlans), cb(n, "plans"))},
				b.navRow(lang, n),
			}))
	case "terms":
		n := b.nonce(userID, chatID)
		edit(b.msg(i18n.T(lang, i18n.Terms), [][]Button{b.navRow(lang, n)}))
	case "lang":
		n := b.nonce(userID, chatID)
		edit(b.msg(i18n.T(lang, i18n.SettingsTitle)+"\n\n"+i18n.T(lang, i18n.BtnLanguage),
			[][]Button{
				{b.btn("🇮🇷 فارسی", cb(n, "setlang", "fa")), b.btn("🇬🇧 English", cb(n, "setlang", "en"))},
				b.navRow(lang, n),
			}))
	case "setlang":
		b.Svc.Shared.Store.SetLang(b.Svc.InstanceID, userID, i18n.Lang(args[0]))
		edit(b.homeMessage(userID, chatID))
	case "history":
		page, _ := strconv.Atoi(args[0])
		edit(b.historyMessage(userID, chatID, page))
	case "buy":
		edit(b.monthsMessage(userID, chatID, domain.Tier(args[0])))
	case "confirm":
		months, _ := strconv.Atoi(args[1])
		edit(b.confirmMessage(userID, chatID, domain.Tier(args[0]), months))
	case "pay":
		b.pay(ctx, userID, chatID, msgID, pay.tier, pay.months, args[0])
	case "retry":
		link := linkparse.Link{Source: "instagram", Shortcode: args[0], Kind: "reel",
			Canonical: "https://www.instagram.com/reel/" + args[0] + "/"}
		b.submitLink(ctx, userID, chatID, link)
	}
}

func joinLabel(lang i18n.Lang, url string) string {
	name := strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(url, "https://t.me/"), "http://t.me/"), "/")
	if name != "" && !strings.ContainsAny(name, "/?# ") {
		return i18n.T(lang, i18n.BtnJoin) + " @" + name
	}
	return i18n.T(lang, i18n.BtnJoin)
}

func validCode(s string) bool {
	if len(s) < 5 || len(s) > 30 {
		return false
	}
	for _, r := range s {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' ||
			r >= '0' && r <= '9' || r == '_' || r == '-'
		if !ok {
			return false
		}
	}
	return true
}

func (b *Bot) quotaMessage(userID, chatID int64) Message {
	lang := b.lang(userID)
	store := b.Svc.Shared.Store
	tier := store.TierOf(b.Svc.InstanceID, userID)
	left := b.Svc.Shared.Quota.Remaining(b.Svc.InstanceID, userID, tier)
	total := domain.Limits(tier).DailyUnits
	n := b.nonce(userID, chatID)
	text := i18n.T(lang, i18n.QuotaTitle) + "\n\n" +
		i18n.T(lang, i18n.QuotaLine, tierName(lang, tier),
			half(lang, left), half(lang, total)) + "\n\n" + i18n.T(lang, i18n.QuotaNote)
	rows := [][]Button{}
	if tier == domain.TierFree {
		rows = append(rows, []Button{b.btn(i18n.T(lang, i18n.BtnPlans), cb(n, "plans"))})
	}
	rows = append(rows, b.navRow(lang, n))
	return b.msg(text, rows)
}

func (b *Bot) plansMessage(userID, chatID int64) Message {
	lang := b.lang(userID)
	n := b.nonce(userID, chatID)
	var sb strings.Builder
	sb.WriteString(i18n.T(lang, i18n.PlansTitle) + "\n")
	for _, p := range b.Svc.Shared.Store.Prices(b.Svc.InstanceID) {
		sb.WriteString("\n" + i18n.T(lang, i18n.PlanLine,
			tierName(lang, p.Tier), price(lang, p.MonthlyMilli),
			half(lang, domain.Limits(p.Tier).DailyUnits)) + "\n")
	}
	return b.msg(sb.String(), [][]Button{
		{b.btn(i18n.T(lang, i18n.BtnBuyPro), cb(n, "buy", "pro")),
			b.btn(i18n.T(lang, i18n.BtnBuyVIP), cb(n, "buy", "vip"))},
		{b.btn(i18n.T(lang, i18n.BtnWallet), cb(n, "wallet"))},
		b.navRow(lang, n),
	})
}

func (b *Bot) monthsMessage(userID, chatID int64, tier domain.Tier) Message {
	lang := b.lang(userID)
	n := b.nonce(userID, chatID)
	monthly, _ := b.Svc.Shared.Store.Price(b.Svc.InstanceID, tier)
	var row []Button
	for _, m := range []int{1, 3, 6, 12} {
		label := fmt.Sprintf("%d %s · %s", m, i18n.T(lang, i18n.MonthWord), price(lang, monthly*int64(m)))
		row = append(row, b.btn(label, cb(n, "confirm", string(tier), strconv.Itoa(m))))
	}
	return b.msg(i18n.T(lang, i18n.PlansTitle)+" — "+tierName(lang, tier),
		[][]Button{row[:2], row[2:], b.navRow(lang, n)})
}

func (b *Bot) confirmMessage(userID, chatID int64, tier domain.Tier, months int) Message {
	lang := b.lang(userID)
	n := b.nonce(userID, chatID)
	monthly, _ := b.Svc.Shared.Store.Price(b.Svc.InstanceID, tier)
	amount := price(lang, monthly*int64(months))
	token := randToken()
	b.mu.Lock()
	if b.pendingPay == nil {
		b.pendingPay = map[string]pendingPay{}
	}
	b.pendingPay[token] = pendingPay{userID: userID, chatID: chatID, tier: tier, months: months}
	b.mu.Unlock()
	text := i18n.T(lang, i18n.ConfirmBuy, tierName(lang, tier), months, amount)
	return b.msg(text, [][]Button{
		{b.btn(i18n.T(lang, i18n.BtnConfirm)+" · "+amount, cb(n, "pay", token))},
		{b.btn(i18n.T(lang, i18n.BtnWallet), cb(n, "wallet"))},
		{b.btn(i18n.T(lang, i18n.BtnCancel), cb(n, "plans"))},
	})
}

// pay charges via the shared payment interface. The confirmation message
// is edited to a neutral state; the receipt is a new, durable message.
func (b *Bot) pay(ctx context.Context, userID, chatID, msgID int64,
	tier domain.Tier, months int, attempt string) {
	lang := b.lang(userID)
	_ = b.Sender.Edit(chatID, msgID, b.msg(i18n.T(lang, i18n.Working), nil))
	sub, receipt, err := b.Svc.BuySubscription(ctx, userID, tier, months, attempt)
	if err != nil {
		n := b.nonce(userID, chatID)
		_ = b.Sender.Edit(chatID, msgID, b.msg(i18n.T(lang, i18n.ErrPayFailed),
			[][]Button{
				{b.btn(i18n.T(lang, i18n.BtnPlans), cb(n, "plans"))},
				b.navRow(lang, n),
			}))
		return
	}
	_ = b.Sender.Edit(chatID, msgID, b.msg(i18n.T(lang, i18n.Delivered), nil))
	n := b.nonce(userID, chatID)
	_, _ = b.Sender.Send(chatID, b.msg(i18n.T(lang, i18n.Receipt,
		tierName(lang, tier), sub.ExpiresAt.Format("2006-01-02"), receipt.ID),
		[][]Button{b.navRow(lang, n)}))
}

func (b *Bot) historyMessage(userID, chatID int64, page int) Message {
	lang := b.lang(userID)
	items := b.Svc.Shared.Store.History(b.Svc.InstanceID, userID)
	n := b.nonce(userID, chatID)
	if len(items) == 0 {
		return b.msg(i18n.T(lang, i18n.HistoryTitle)+"\n\n"+i18n.T(lang, i18n.HistoryEmpty),
			[][]Button{b.navRow(lang, n)})
	}
	const per = 8
	pages := (len(items) + per - 1) / per
	if page < 0 {
		page = 0
	}
	if page >= pages {
		page = pages - 1
	}
	var sb strings.Builder
	sb.WriteString(i18n.T(lang, i18n.HistoryTitle) + "\n")
	for _, it := range items[page*per : min(len(items), (page+1)*per)] {
		sb.WriteString(fmt.Sprintf("\n• @%s — %s", it.Owner,
			it.At.Format("2006-01-02 15:04")))
	}
	var pager []Button
	if page > 0 {
		pager = append(pager, b.btn(i18n.T(lang, i18n.BtnPrev),
			cb(n, "history", strconv.Itoa(page-1))))
	}
	if page < pages-1 {
		pager = append(pager, b.btn(i18n.T(lang, i18n.BtnNext),
			cb(n, "history", strconv.Itoa(page+1))))
	}
	rows := [][]Button{}
	if len(pager) > 0 {
		rows = append(rows, pager)
	}
	rows = append(rows, b.navRow(lang, n))
	return b.msg(sb.String(), rows)
}

func tierName(lang i18n.Lang, t domain.Tier) string {
	if lang == i18n.FA {
		switch t {
		case domain.TierPro:
			return "Pro"
		case domain.TierVIP:
			return "VIP"
		default:
			return "رایگان"
		}
	}
	switch t {
	case domain.TierPro:
		return "Pro"
	case domain.TierVIP:
		return "VIP"
	default:
		return "Free"
	}
}

// price renders milli-TON. Settlement is always TON; display conversion
// (toman for fa / dollar for en) is injected by the platform rate service
// at wiring time — v1 shows the settlement amount honestly.
func price(lang i18n.Lang, milli int64) string {
	s := fmt.Sprintf("%d.%03d", milli/1000, milli%1000)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	_ = lang // digits are always English, including in fa text
	return s + " TON"
}

// half renders half-units as downloads (e.g. 5 → 2.5).
func half(lang i18n.Lang, units int) string {
	s := strconv.Itoa(units / 2)
	if units%2 == 1 {
		s += ".5"
	}
	return numStr(lang, s)
}

func num(lang i18n.Lang, v int) string { return numStr(lang, strconv.Itoa(v)) }

func numStr(lang i18n.Lang, s string) string {
	_ = lang // owner rule: digits are always English
	return s
}
