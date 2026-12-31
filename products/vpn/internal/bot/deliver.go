package bot

import (
	"context"
	"fmt"
	"time"

	"github.com/mrjvadi/platform-sdk-go/botkit"
	"rsc.io/qr"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/delivery"
	"github.com/mrjvadi/products/vpn/internal/hostline"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// doneText is what a delivery of each kind of order opens with.
func doneText(kind string) string {
	switch kind {
	case store.KindBuy:
		return "done.buy"
	case store.KindRenew:
		return "done.renew"
	case store.KindExtraVolume:
		return "done.volume"
	case store.KindExtraDays:
		return "done.days"
	case store.KindMove:
		return "done.move"
	case sales.KindTrial:
		return "done.trial"
	}
	return ""
}

// Delivered hands over what was bought.
func (n *Notifier) Delivered(ctx context.Context, o sales.Outcome) {
	if n.b == nil {
		return
	}
	b := n.b
	chat := o.Service.UserID
	if chat == 0 {
		chat = o.Order.UserID
	}
	ctx = b.about(ctx, chat)
	intro := doneText(o.Order.Kind)
	if o.Order.Kind == store.KindBuy || o.Order.Kind == store.KindMove || o.Order.Kind == sales.KindTrial {
		b.deliver(ctx, chat, o, intro)
		return
	}
	parts, long := b.cardWithLink(ctx, o.Service)
	if intro != "" {
		parts = append([]part{{key: intro, v: botcopy.ServiceValues(ctx, o.Service, b.now())}}, parts...)
	}
	kb := kbOf("renewed", b.btn(ctx, "svc.connect", fmt.Sprintf("m:k:%d", o.Service.ID)), b.btn(ctx, "menu.services", "m:l:0"))
	if _, err := b.post(ctx, chat, 0, kb, "\n\n", parts...); err != nil {
		b.log.Info("delivery not sent", "user", chat, "err", err)
	}
	b.sendLinks(ctx, chat, long)
}

// deliver sends what the customer connects with (see package delivery): the
// service's summary with a link, or the configs. intro is the key of the
// opening line, "" when the customer is only asking again.
func (b *Bot) deliver(ctx context.Context, chat int64, o sales.Outcome, intro string) {
	v := o.Service
	// An unreadable panel record fails closed: the panel's lines are never
	// handed over raw (LAW-BOT-VPN-10).
	p, err := b.st.Panel(ctx, v.PanelID)
	var res delivery.Result
	if err != nil {
		b.log.Warn("delivery: panel unreadable", "panel", v.PanelID, "err", err)
	} else {
		res = b.links.For(ctx, v, p, &panel.User{SubURL: o.SubURL, Links: o.Links})
	}
	if res.Kind == delivery.Nothing && intro != "" { // a delivery, not a customer asking again
		b.alertNoLink(ctx, v)
	}
	if res.Kind == delivery.Nothing {
		b.noConfigs.Store(v.ID, true)
	} else {
		b.noConfigs.Delete(v.ID)
	}
	line, long := connectPart(ctx, res)
	parts := []part{b.card(ctx, v), line}
	if intro != "" {
		parts = append([]part{{key: intro, v: botcopy.ServiceValues(ctx, v, b.now())}}, parts...)
	}
	kb := b.mineKb(ctx, "connect")
	first := res.URL
	for _, c := range res.Configs {
		if !hostline.IsInfo(c) { // a display line is never the QR (LAW-BOT-VPN-09)
			first = c
			break
		}
	}
	caption := parts
	if line.key == "connect.config_one" { // only said when the QR goes with it
		caption = append(append([]part{}, parts...), say("connect.qr_hint"))
	}
	if !b.sendQR(ctx, chat, first, b.compose(ctx, chat, "\n\n", caption), kb) {
		if _, err := b.post(ctx, chat, 0, kb, "\n\n", parts...); err != nil {
			b.log.Info("delivery not sent", "user", chat, "err", err)
		}
	}
	b.sendLinks(ctx, chat, long)
	switch res.Kind {
	case delivery.Configs:
		b.sendConfigs(ctx, chat, res.Configs)
	case delivery.Subscription: // the single links beside it, when the panel gave them
		b.sendHeaded(ctx, chat, "links.extra", b.links.Extra(res, p, o.Links))
	}
}

// connectPart is what the summary says about connecting.
func connectPart(ctx context.Context, res delivery.Result) (part, []string) {
	switch res.Kind {
	case delivery.Page, delivery.Subscription:
		if res.LastResort {
			return linkPart("connect.last_resort", res.URL)
		}
		return linkPart("connect.link", res.URL)
	case delivery.Configs:
		real := 0
		for _, c := range res.Configs {
			if !hostline.IsInfo(c) {
				real++
			}
		}
		if real == 1 {
			return say("connect.config_one"), nil
		}
		return say("connect.configs", "count", lang.Printer(ctx).Int(int64(real))), nil
	}
	return say("connect.none"), nil
}

// qrEach is the most configs that each get a QR code of their own.
const qrEach = 3

// sendConfigs sends every config as copyable text, and the QR of the others
// when there are few (the first one's QR went with the summary).
func (b *Bot) sendConfigs(ctx context.Context, chat int64, configs []string) {
	b.sendLinks(ctx, chat, configs)
	real := 0
	for _, c := range configs {
		if !hostline.IsInfo(c) {
			real++
		}
	}
	if real > qrEach {
		return
	}
	shown := 0
	for _, c := range configs {
		if hostline.IsInfo(c) {
			continue
		}
		shown++
		if shown == 1 {
			continue // its QR went with the summary
		}
		number := bottext.Values{"number": lang.Printer(ctx).Int(int64(shown))}
		png, err := qrPNG(c)
		if err != nil {
			continue
		}
		err = b.words.Send(ctx, "qr.config", b.words.Values(ctx, chat, number), func(caption string) error {
			_, err := b.tg.SendPhoto(ctx, chat, "qr.png", png, caption, nil)
			return err
		})
		if err != nil {
			b.log.Info("qr not sent", "user", chat, "err", err)
		}
	}
}

// messageRoom is how much of a message the links may take.
const messageRoom = 3800

// sendLinks sends links as copyable text, never cutting one in two unless it
// is longer than a whole message.
func (b *Bot) sendLinks(ctx context.Context, chat int64, links []string) {
	b.sendHeaded(ctx, chat, "links.header", links)
}

// sendHeaded is sendLinks under the heading of key; a refused heading falls
// back to the default.
func (b *Bot) sendHeaded(ctx context.Context, chat int64, key string, links []string) {
	if len(links) == 0 {
		return
	}
	err := b.words.Send(ctx, key, b.words.Values(ctx, chat, nil), func(header string) error {
		for i, piece := range linkMessages(header, links) {
			if _, err := b.tg.SendMessage(ctx, chat, piece, nil); err != nil {
				if i == 0 {
					return err
				}
				b.log.Info("links not sent", "user", chat, "err", err)
				return nil
			}
		}
		return nil
	})
	if err != nil {
		b.log.Info("links not sent", "user", chat, "err", err)
	}
}

func linkMessages(header string, links []string) []string {
	var out []string
	cur, used := header+"\n", 0
	for _, l := range links {
		n := len([]rune(l))
		if used > 0 && used+n > messageRoom {
			out, cur, used = append(out, cur), "", 0
		}
		if n > messageRoom {
			for _, piece := range botkit.Split(l, messageRoom) {
				out = append(out, texts.Esc(piece))
			}
			continue
		}
		cur, used = cur+"\n<code>"+texts.Esc(l)+"</code>\n", used+n+1
	}
	if used > 0 {
		out = append(out, cur)
	}
	return out
}

// noLinkEvery is how often the admins hear about one panel selling without links.
const noLinkEvery = time.Hour

// alertNoLink tells the admins who manage panels which panel delivered an
// account with no link, and what to set.
func (b *Bot) alertNoLink(ctx context.Context, v store.Service) {
	now := b.now()
	if last, ok := b.noLink.Load(v.PanelID); ok && now.Sub(last.(time.Time)) < noLinkEvery {
		return
	}
	b.noLink.Store(v.PanelID, now)
	name, kind := fmt.Sprintf("#%d", v.PanelID), ""
	if p, err := b.st.Panel(ctx, v.PanelID); err == nil {
		name, kind = p.Name, p.Kind
	}
	all, err := b.st.Admins(ctx)
	if err != nil {
		b.log.Warn("admins unreadable", "err", err)
		return
	}
	for _, a := range all {
		if !a.Can(admin.Panels) {
			continue
		}
		text := texts.NoLinkAlert(b.speaking(ctx, a.TelegramID), name, kind, v.Username)
		if _, err := b.tg.SendMessage(ctx, a.TelegramID, text, nil); err != nil {
			b.log.Info("admin not notified", "admin", a.TelegramID, "err", err)
		}
	}
}

// sendQR sends the QR of link with the caption; false means it could not (no
// link, a caption too long for a photo, or Telegram refused) and the caller
// sends the text instead.
func (b *Bot) sendQR(ctx context.Context, chat int64, link, caption string, kb *bottext.Keyboard) bool {
	if link == "" || len([]rune(caption)) > 1000 {
		return false
	}
	png, err := qrPNG(link)
	if err != nil {
		return false
	}
	if _, err := b.tg.SendPhoto(ctx, chat, "qr.png", png, caption, b.words.Markup(ctx, kb)); err != nil {
		b.log.Info("qr not sent", "user", chat, "err", err)
		return false
	}
	return true
}

// qrPNG draws text as a QR code (pure Go, no cgo).
func qrPNG(text string) ([]byte, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return nil, err
	}
	code.Scale = 8
	return code.PNG(), nil
}
