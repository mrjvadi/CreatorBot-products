package bot

import (
	"context"
	"errors"
	"github.com/mrjvadi/products/kit/bottext"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/referral"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Flow names.
const (
	flowTopup   = "topup"
	flowReceipt = "receipt" // the card screen is open: a photo is its receipt
	flowHash    = "hash"    // a wallet address is shown: a message is its transaction
)

// ensureSender records who wrote; a first /start with an invitation link also
// records the inviter, when invitations are on.
func (b *Bot) ensureSender(r req, text string) (store.User, error) {
	if inviter := referral.InviterOf(text); inviter > 0 && b.cfgValues(r.ctx).Sales.Referral.Active() {
		u, _, err := b.st.EnsureInvitedUser(r.ctx, r.user, r.username, inviter)
		return b.seen(r, u, err)
	}
	u, _, err := b.st.EnsureUser(r.ctx, r.user, r.username)
	return b.seen(r, u, err)
}

// seen records the visit; failing to is no reason to turn the customer away.
func (b *Bot) seen(r req, u store.User, err error) (store.User, error) {
	if err == nil {
		if serr := b.st.Seen(r.ctx, r.user); serr != nil {
			b.log.Warn("visit not recorded", "user", r.user, "err", serr)
		}
		if serr := b.st.SetFirstName(r.ctx, r.user, r.first); serr != nil {
			b.log.Warn("name not recorded", "user", r.user, "err", serr)
		}
	}
	return u, err
}

func (b *Bot) onMessage(ctx context.Context, m *tg.Message) {
	if m.From == nil || m.Chat.Type != "private" || m.From.IsBot {
		return
	}
	ctx = b.speaking(botcopy.WithPerson(ctx, m.From.FirstName, m.From.Username), m.From.ID)
	r := req{ctx: ctx, user: m.From.ID, chat: m.Chat.ID, username: m.From.Username, first: m.From.FirstName}
	u, err := b.ensureSender(r, m.Text)
	if err != nil {
		b.oops(r, err)
		return
	}
	if u.Blocked {
		return
	}
	if b.broadcastSource(r, m) {
		return
	}
	switch {
	case len(m.Photo) > 0:
		last := m.Photo[len(m.Photo)-1]
		b.onReceipt(r, b.proofOf(m, last.FileID, last.FileUniqueID, "photo"))
	case m.Document != nil && isImage(m.Document):
		b.onReceipt(r, b.proofOf(m, m.Document.FileID, m.Document.FileUniqueID, "document"))
	case strings.HasPrefix(m.Text, "/"):
		_ = b.flows.Clear(ctx, r.user)
		cmd, _, _ := strings.Cut(strings.ToLower(strings.TrimPrefix(strings.Fields(m.Text)[0], "/")), "@")
		if !b.blockedByWall(r, commandReach(cmd), "/"+cmd, "join.wall") {
			b.onCommand(r, cmd)
		}
	case m.Text != "":
		b.onText(r, m.Text)
	}
}

// onText answers a typed message with the question that is open, if any.
func (b *Bot) onText(r req, text string) {
	f, err := b.flows.Get(r.ctx, r.user)
	if b.blockedByWall(r, textReach(f.Name), "", "join.wall") {
		return
	}
	switch {
	case err != nil:
		b.home(r)
	case f.Name == flowTopup:
		b.onTopupAmount(r, f, text)
	case f.Name == flowCode:
		b.onCode(r, f, text)
	case f.Name == flowCustomGB:
		b.onCustomGB(r, f, text)
	case f.Name == flowCustomDays:
		b.onCustomDays(r, f, text)
	case f.Name == flowHash:
		b.onHash(r, f, text)
	default:
		b.home(r)
	}
}

// isImage accepts a document that is a picture: Telegram does not say the kind
// in FileRef, so the file's name decides downstream and any document is let
// through to the admin, who looks at it (the receipt route only serves images).
func isImage(d *tg.FileRef) bool { return d != nil && d.FileID != "" }

func (b *Bot) onCommand(r req, cmd string) {
	switch cmd {
	case "start", "menu":
		b.home(r)
	case "wallet":
		b.walletHome(r)
	case "services":
		b.myServices(r, 0)
	case "buy":
		b.buyLocations(r)
	case "help":
		b.faq(r)
	case "support":
		b.support(r)
	case "lang":
		b.languageScreen(r)
	default:
		b.home(r)
	}
}

func (b *Bot) onCallback(ctx context.Context, q *tg.CallbackQuery) {
	ctx = b.speaking(botcopy.WithPerson(ctx, q.From.FirstName, q.From.Username), q.From.ID)
	r := req{ctx: ctx, user: q.From.ID, chat: q.From.ID, cbID: q.ID, username: q.From.Username, first: q.From.FirstName}
	if q.Message != nil {
		r.msg = q.Message.MessageID
		r.chat = q.Message.Chat.ID
	}
	defer func() { _ = b.tg.AnswerCallbackQuery(ctx, q.ID, "", false) }()
	u, err := b.ensureSender(r, "")
	if err != nil {
		b.oops(r, err)
		return
	}
	if u.Blocked {
		return
	}
	_ = b.flows.Clear(ctx, r.user)
	data := b.ownScreen(ctx, q.Data)
	if verb := parts(data)[0]; verb == "fj" {
		b.onJoined(r)
	} else if !b.blockedByWall(r, callbackReach(verb), data, "join.wall") {
		b.dispatch(r, data)
	}
}

// dispatch routes a button's data.
func (b *Bot) dispatch(r req, data string) {
	p := parts(data)
	switch p[0] {
	case "h":
		b.home(r)
	case "b":
		b.onBuy(r, p)
	case "y":
		b.onPay(r, p)
	case "m":
		b.onMine(r, p)
	case "w":
		b.onWallet(r, p)
	case "pa":
		b.onDecision(r, p)
	case "s":
		b.support(r)
	case "f":
		b.faq(r)
	case "rp":
		b.onProofAnswer(r, p)
	case "cb":
		b.ownMessage(r, data)
	default:
		b.onOther(r, p)
	}
}

// onOther routes the offers; anything unknown goes home.
func (b *Bot) onOther(r req, p []string) {
	switch p[0] {
	case "cu":
		b.askCustomGB(r, int(num(p, 1)))
	case "tr":
		b.giveTrial(r)
	case "rf":
		b.referral(r)
	case "n": // a button that does nothing (a label)
	case "lg":
		if len(p) > 1 {
			b.chooseLanguage(r, p[1])
			return
		}
		b.languageScreen(r)
	default:
		b.home(r)
	}
}

func (b *Bot) home(r req) {
	cfg := b.cfgValues(r.ctx)
	btn := func(key, data string) bottext.Slot { return b.btn(r.ctx, key, data) }
	kb := kbOf("home", styled(btn("menu.buy", "b:l"), botkit.StylePrimary), b.webAppSlot(r.ctx))
	kb.Row(btn("menu.services", "m:l:0"), btn("menu.wallet", "w:h"))
	kb.Row(b.offers(r.ctx, cfg)...)
	kb.Row(btn("menu.support", "s"), btn("menu.faq", "f"))
	if b.speaker().Offers(r.ctx) {
		kb.Row(btn("menu.language", "lg"))
	}
	parts := []part{say("welcome")}
	if ann := cfg.Announcement.Shown(b.now()); ann != "" {
		parts = []part{say("home.announcement", "announcement", ann), say("welcome")}
	}
	if _, err := b.post(r.ctx, r.chat, r.msg, kb, "\n\n", parts...); err != nil {
		b.log.Info("send failed", "chat", r.chat, "err", err)
	}
}

func (b *Bot) support(r req) { b.show(r, b.homeKb(r.ctx, "support"), say("support")) }

func (b *Bot) faq(r req) { b.show(r, b.homeKb(r.ctx, "faq"), say("faq")) }

// gone is shown for an id that is not the user's.
func (b *Bot) gone(r req) { b.show(r, b.homeKb(r.ctx, ""), say("error.gone")) }

func isErr(err error, targets ...error) bool {
	for _, t := range targets {
		if errors.Is(err, t) {
			return true
		}
	}
	return false
}
