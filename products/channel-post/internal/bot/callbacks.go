package bot

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/app"
	"github.com/mrjvadi/products/channel-post/internal/domain"
	"github.com/mrjvadi/products/channel-post/internal/i18n"
)

// onCallback answers immediately, then routes. Every action re-checks
// admin+permission and object ownership inside the service; callback data
// alone is never authority. Unknown/forged data gets the stale-menu reply.
func (b *Bot) onCallback(ctx context.Context, cb *Callback) {
	_ = b.Svc.EnsureOwner(b.InstanceID, b.OwnerID)
	l := b.lang(cb.FromID)
	// Stop the spinner first, before any work (UX standard §3).
	_ = b.Svc.TG.AnswerCallback(ctx, cb.ID, "")

	data := cb.Data
	// Channel post counter buttons: anyone may tap, counted with dedupe.
	if strings.HasPrefix(data, "clk:") {
		parts := strings.SplitN(data, ":", 3)
		if len(parts) == 3 {
			b.Svc.RecordClick(b.InstanceID, parts[1], parts[2], cb.FromID)
		}
		return
	}
	// Cancel is for everyone: the anonymous-inbox sender is not an admin,
	// and the cancel button the bot itself gave them must work (jury P0).
	if data == "cancel" {
		s := b.sess(cb.FromID)
		s.step, s.inboxCode, s.confirmID = "", "", ""
		if _, err := b.Svc.Actor(b.InstanceID, cb.FromID, ""); err == nil {
			b.edit(ctx, cb, i18n.T(s.lang, "cancelled"), [][]domain.Button{navRow(s.lang, "")})
		} else {
			b.edit(ctx, cb, i18n.T(s.lang, "cancelled"), nil)
		}
		return
	}
	if _, err := b.Svc.Actor(b.InstanceID, cb.FromID, ""); err != nil {
		b.edit(ctx, cb, i18n.T(l, "err.forbidden"), nil)
		return
	}
	s := b.sess(cb.FromID)
	l = s.lang

	switch {
	case data == "home":
		s.step = ""
		b.edit(ctx, cb, i18n.T(l, "home.title")+"\n"+i18n.T(l, "home.body"), b.homeButtons(l))
	case data == "compose":
		s.step = "compose_text"
		b.edit(ctx, cb, i18n.T(l, "compose.ask"), [][]domain.Button{navRow(l, "home")})
	case strings.HasPrefix(data, "pick:"):
		if s.step != "compose_pick" {
			b.stale(ctx, cb, l)
			return
		}
		id := strings.TrimPrefix(data, "pick:")
		if _, err := b.Svc.Store.Channel(b.InstanceID, id); err != nil {
			b.stale(ctx, cb, l)
			return
		}
		s.picked[id] = !s.picked[id]
		b.edit(ctx, cb, i18n.T(l, "compose.pick"), b.pickButtons(l, s))
	case data == "preview":
		if s.step != "compose_pick" || s.contentID == "" {
			b.stale(ctx, cb, l)
			return
		}
		// Preview is a real message to the admin; the menu stays editable.
		if err := b.Svc.Preview(ctx, b.InstanceID, cb.FromID, s.contentID); err != nil {
			b.edit(ctx, cb, b.errText(l, err), b.pickButtons(l, s))
			return
		}
		b.edit(ctx, cb, i18n.T(l, "compose.preview_sent"), b.pickButtons(l, s))
	case data == "sendnow":
		b.confirmSend(ctx, cb, s, l)
	case data == "sendconfirm":
		b.sendNow(ctx, cb, s, l)
	case data == "schedule":
		b.askSchedule(ctx, cb, s, l)
	case strings.HasPrefix(data, "sched:"):
		b.confirmSchedule(ctx, cb, s, l, strings.TrimPrefix(data, "sched:"))
	case strings.HasPrefix(data, "schedok:"):
		b.scheduleNow(ctx, cb, s, l, strings.TrimPrefix(data, "schedok:"))
	case data == "pickback":
		if s.contentID == "" {
			b.stale(ctx, cb, l)
			return
		}
		s.step = "compose_pick"
		b.edit(ctx, cb, i18n.T(l, "compose.pick"), b.pickButtons(l, s))
	case data == "savetpl":
		if s.step != "compose_pick" || s.contentID == "" {
			b.stale(ctx, cb, l)
			return
		}
		name := time.Now().Format("2006-01-02 15:04")
		if _, err := b.Svc.SaveTemplate(ctx, b.InstanceID, cb.FromID, name, s.contentID); err != nil {
			b.edit(ctx, cb, b.errText(l, err), b.pickButtons(l, s))
			return
		}
		b.edit(ctx, cb, i18n.T(l, "templates.saved"), b.pickButtons(l, s))
	case strings.HasPrefix(data, "channels:"):
		page, ok := parsePage(data, "channels:")
		if !ok {
			b.stale(ctx, cb, l)
			return
		}
		b.showChannels(ctx, cb, l, page)
	case strings.HasPrefix(data, "queue:"):
		page, ok := parsePage(data, "queue:")
		if !ok {
			b.stale(ctx, cb, l)
			return
		}
		b.showQueue(ctx, cb, l, page)
	case strings.HasPrefix(data, "pickpage:"):
		if s.step != "compose_pick" {
			b.stale(ctx, cb, l)
			return
		}
		page, ok := parsePage(data, "pickpage:")
		if !ok {
			b.stale(ctx, cb, l)
			return
		}
		s.pickPage = page
		b.edit(ctx, cb, i18n.T(l, "compose.pick"), b.pickButtons(l, s))
	case strings.HasPrefix(data, "usetpl:"):
		// Template reuse: ownership re-checked against this instance;
		// a foreign/deleted template id is a stale menu, never a post.
		tpl, err := b.Svc.Store.Template(b.InstanceID, strings.TrimPrefix(data, "usetpl:"))
		if err != nil {
			b.stale(ctx, cb, l)
			return
		}
		s.contentID, s.step, s.pickPage = tpl.ContentID, "compose_pick", 0
		s.picked = map[string]bool{}
		b.edit(ctx, cb, i18n.T(l, "templates.use", tpl.Name), b.pickButtons(l, s))
	case strings.HasPrefix(data, "templates:"):
		page, ok := parsePage(data, "templates:")
		if !ok {
			b.stale(ctx, cb, l)
			return
		}
		b.showTemplates(ctx, cb, l, page)
	case strings.HasPrefix(data, "inbox:"):
		page, ok := parsePage(data, "inbox:")
		if !ok {
			b.stale(ctx, cb, l)
			return
		}
		b.showInbox(ctx, cb, l, page)
	case strings.HasPrefix(data, "ib:"):
		b.showInboxItem(ctx, cb, l, strings.TrimPrefix(data, "ib:"))
	case strings.HasPrefix(data, "ibreply:"):
		s.step, s.inboxID = "inbox_reply", strings.TrimPrefix(data, "ibreply:")
		b.edit(ctx, cb, i18n.T(l, "inbox.reply_ask"), [][]domain.Button{navRow(l, "inbox:0")})
	case strings.HasPrefix(data, "ibblockok:"):
		id := strings.TrimPrefix(data, "ibblockok:")
		if s.confirmID != "block:"+id {
			b.stale(ctx, cb, l)
			return
		}
		s.confirmID = ""
		if err := b.Svc.BlockInboxSender(b.InstanceID, cb.FromID, id); err != nil {
			b.edit(ctx, cb, b.errText(l, err), [][]domain.Button{navRow(l, "inbox:0")})
			return
		}
		b.edit(ctx, cb, i18n.T(l, "inbox.blocked"), [][]domain.Button{navRow(l, "inbox:0")})
	case strings.HasPrefix(data, "ibblock:"):
		id := strings.TrimPrefix(data, "ibblock:")
		s.confirmID = "block:" + id
		b.edit(ctx, cb, i18n.T(l, "inbox.confirm_block"), [][]domain.Button{
			{btn(i18n.T(l, "btn.block_yes"), "ibblockok:"+id)},
			{btn(i18n.T(l, "btn.back"), "ib:"+id)},
		})
	case strings.HasPrefix(data, "ibpubok:"):
		id := strings.TrimPrefix(data, "ibpubok:")
		if s.confirmID != "pub:"+id {
			b.stale(ctx, cb, l)
			return
		}
		s.confirmID = ""
		b.publishInbox(ctx, cb, l, id)
	case strings.HasPrefix(data, "ibpub:"):
		// Sensitive: confirm first (edit), result as new message. The
		// confirmation is locked server-side; a forged ibpubok is stale.
		id := strings.TrimPrefix(data, "ibpub:")
		s.confirmID = "pub:" + id
		channelTitle := ""
		if channels := b.Svc.Store.Channels(b.InstanceID); len(channels) > 0 {
			channelTitle = channels[0].Title
		}
		b.edit(ctx, cb, i18n.T(l, "inbox.confirm_publish", channelTitle), [][]domain.Button{
			{btn(i18n.T(l, "btn.publish"), "ibpubok:"+id)},
			{btn(i18n.T(l, "btn.back"), "ib:"+id)},
		})
	case data == "ads":
		b.showAds(ctx, cb, l)
	case strings.HasPrefix(data, "adok:"):
		b.decideAd(ctx, cb, l, strings.TrimPrefix(data, "adok:"), true)
	case strings.HasPrefix(data, "adno:"):
		b.decideAd(ctx, cb, l, strings.TrimPrefix(data, "adno:"), false)
	case data == "stats":
		st := b.Svc.StatsSince(b.InstanceID, time.Now().AddDate(0, 0, -7))
		b.edit(ctx, cb, i18n.T(l, "stats.title")+"\n"+i18n.T(l, "stats.body", st.Sent, st.Failed, st.Clicks),
			[][]domain.Button{navRow(l, "home")})
	case data == "settings":
		b.showSettings(ctx, cb, l)
	case data == "setlang:fa" || data == "setlang:en":
		lang := strings.TrimPrefix(data, "setlang:")
		if a, err := b.Svc.Store.Admin(b.InstanceID, cb.FromID); err == nil {
			a.Lang = lang
			_ = b.Svc.Store.PutAdmin(a)
		}
		s.lang = i18n.Normalise(lang)
		b.showSettings(ctx, cb, s.lang)
	case data == "setinbox":
		_, err := b.Svc.UpdateSettings(b.InstanceID, cb.FromID, func(st *domain.Settings) {
			st.InboxEnabled = !st.InboxEnabled
		})
		if err != nil {
			b.edit(ctx, cb, b.errText(l, err), [][]domain.Button{navRow(l, "settings")})
			return
		}
		b.showSettings(ctx, cb, l)
	default:
		b.stale(ctx, cb, l)
	}
}

func (b *Bot) stale(ctx context.Context, cb *Callback, l i18n.Lang) {
	b.edit(ctx, cb, i18n.T(l, "err.stale"), [][]domain.Button{navRow(l, "")})
}

// confirmSend is the mandatory destination confirmation before any public
// post: channel names + count, and the confirm button repeats the count.
func (b *Bot) confirmSend(ctx context.Context, cb *Callback, s *session, l i18n.Lang) {
	if s.step != "compose_pick" || s.contentID == "" {
		b.stale(ctx, cb, l)
		return
	}
	channels := b.pickedChannels(s)
	if len(b.Svc.Store.Channels(b.InstanceID)) == 0 {
		b.edit(ctx, cb, i18n.T(l, "compose.pick_empty"), b.pickButtons(l, s))
		return
	}
	if len(channels) == 0 {
		b.edit(ctx, cb, i18n.T(l, "compose.pick_none"), b.pickButtons(l, s))
		return
	}
	s.step = "compose_confirm"
	b.edit(ctx, cb, i18n.T(l, "compose.confirm_send", len(channels), channelNames(channels)), [][]domain.Button{
		{btn(i18n.T(l, "btn.send_confirm", len(channels)), "sendconfirm")},
		{btn(i18n.T(l, "btn.back"), "pickback")},
	})
}

func (b *Bot) askSchedule(ctx context.Context, cb *Callback, s *session, l i18n.Lang) {
	if s.step != "compose_pick" || s.contentID == "" {
		b.stale(ctx, cb, l)
		return
	}
	channels := b.pickedChannels(s)
	if len(b.Svc.Store.Channels(b.InstanceID)) == 0 {
		b.edit(ctx, cb, i18n.T(l, "compose.pick_empty"), b.pickButtons(l, s))
		return
	}
	if len(channels) == 0 {
		b.edit(ctx, cb, i18n.T(l, "compose.pick_none"), b.pickButtons(l, s))
		return
	}
	s.step = "compose_sched"
	b.edit(ctx, cb, i18n.T(l, "compose.schedule_ask", len(channels), channelNames(channels)), [][]domain.Button{
		{btn(i18n.T(l, "btn.sched_1h"), "sched:60"), btn(i18n.T(l, "btn.sched_3h"), "sched:180")},
		{btn(i18n.T(l, "btn.sched_24h"), "sched:1440")},
		{btn(i18n.T(l, "btn.back"), "pickback")},
	})
}

func schedDelay(v string) (time.Duration, bool) {
	switch v {
	case "60":
		return time.Hour, true
	case "180":
		return 3 * time.Hour, true
	case "1440":
		return 24 * time.Hour, true
	}
	return 0, false
}

func (b *Bot) confirmSchedule(ctx context.Context, cb *Callback, s *session, l i18n.Lang, v string) {
	delay, ok := schedDelay(v)
	if !ok || s.step != "compose_sched" || s.contentID == "" {
		b.stale(ctx, cb, l)
		return
	}
	channels := b.pickedChannels(s)
	if len(channels) == 0 {
		s.step = "compose_pick"
		b.edit(ctx, cb, i18n.T(l, "compose.pick_none"), b.pickButtons(l, s))
		return
	}
	when := time.Now().Add(delay).UTC().Format("2006-01-02 15:04")
	b.edit(ctx, cb, i18n.T(l, "compose.confirm_sched", when, len(channels), channelNames(channels)), [][]domain.Button{
		{btn(i18n.T(l, "btn.sched_confirm", len(channels)), "schedok:"+v)},
		{btn(i18n.T(l, "btn.back"), "pickback")},
	})
}

func (b *Bot) scheduleNow(ctx context.Context, cb *Callback, s *session, l i18n.Lang, v string) {
	delay, ok := schedDelay(v)
	if !ok || s.step != "compose_sched" || s.contentID == "" {
		b.stale(ctx, cb, l)
		return
	}
	channels := b.pickedChannels(s)
	var ids []string
	for _, ch := range channels {
		ids = append(ids, ch.ID)
	}
	if len(ids) == 0 {
		s.step = "compose_pick"
		b.edit(ctx, cb, i18n.T(l, "compose.pick_none"), b.pickButtons(l, s))
		return
	}
	when := time.Now().Add(delay).UTC()
	if _, err := b.Svc.Publish(ctx, b.InstanceID, cb.FromID, app.PublishRequest{
		ContentID: s.contentID, ChannelIDs: ids, ScheduledAt: &when,
		IdempotencyKey: fmt.Sprintf("bot-sched:%d:%s:%s", cb.FromID, s.contentID, v)}); err != nil {
		s.step = "compose_pick"
		b.edit(ctx, cb, b.errText(l, err), b.pickButtons(l, s))
		return
	}
	s.step = ""
	b.edit(ctx, cb, i18n.T(l, "working"), nil)
	b.sendNew(ctx, cb.ChatID, i18n.T(l, "compose.scheduled", when.Format("2006-01-02 15:04"), channelNames(channels)),
		[][]domain.Button{navRow(l, "")})
}

// sendNow publishes only after confirmSend (step lock). The delivery
// report is a durable result: NEW message; the wizard menu is neutralised.
func (b *Bot) sendNow(ctx context.Context, cb *Callback, s *session, l i18n.Lang) {
	if s.step != "compose_confirm" || s.contentID == "" {
		b.stale(ctx, cb, l)
		return
	}
	channels := b.pickedChannels(s)
	var channelIDs []string
	for _, ch := range channels {
		channelIDs = append(channelIDs, ch.ID)
	}
	if len(channelIDs) == 0 {
		s.step = "compose_pick"
		b.edit(ctx, cb, i18n.T(l, "compose.pick_none"), b.pickButtons(l, s))
		return
	}
	pub, err := b.Svc.Publish(ctx, b.InstanceID, cb.FromID, app.PublishRequest{
		ContentID: s.contentID, ChannelIDs: channelIDs,
		IdempotencyKey: fmt.Sprintf("bot:%d:%s", cb.FromID, s.contentID)})
	if err != nil {
		s.step = "compose_pick"
		b.edit(ctx, cb, b.errText(l, err), b.pickButtons(l, s))
		return
	}
	s.step = ""
	b.Svc.DeliverPending(ctx, b.InstanceID)
	b.edit(ctx, cb, i18n.T(l, "working"), nil)
	lines, allOK := b.deliveryReport(l, pub.ID)
	key := "compose.done"
	if !allOK {
		key = "compose.partial"
	}
	b.sendNew(ctx, cb.ChatID, i18n.T(l, key, lines), [][]domain.Button{navRow(l, "")})
}

func (b *Bot) deliveryReport(l i18n.Lang, pubID string) (string, bool) {
	var lines []string
	allOK := true
	for _, d := range b.Svc.Store.DeliveriesOf(b.InstanceID, pubID) {
		ch, _ := b.Svc.Store.Channel(b.InstanceID, d.ChannelID)
		if d.State == domain.DeliverySent {
			lines = append(lines, "✅ "+ch.Title)
		} else {
			allOK = false
			lines = append(lines, "⚠️ "+ch.Title+" — "+d.LastErrorKind)
		}
	}
	return strings.Join(lines, "\n"), allOK
}

func (b *Bot) showChannels(ctx context.Context, cb *Callback, l i18n.Lang, page int) {
	channels := b.Svc.Store.Channels(b.InstanceID)
	if len(channels) == 0 {
		b.edit(ctx, cb, i18n.T(l, "channels.title")+"\n"+i18n.T(l, "channels.empty"),
			[][]domain.Button{navRow(l, "home")})
		return
	}
	items, nav := paginate(channels, page, l, "channels:", "home")
	var lines []string
	for _, ch := range items {
		state := i18n.T(l, "channels.ok")
		if ch.State != domain.ChannelOK {
			state = i18n.T(l, "channels.lost")
		}
		lines = append(lines, fmt.Sprintf("• %s — %s", ch.Title, state))
	}
	b.edit(ctx, cb, i18n.T(l, "channels.title")+"\n"+strings.Join(lines, "\n"), nav)
}

func (b *Bot) showQueue(ctx context.Context, cb *Callback, l i18n.Lang, page int) {
	var queued []domain.Publication
	for _, p := range b.Svc.Store.Publications(b.InstanceID) {
		if p.State == domain.PubQueued || p.State == domain.PubSending {
			queued = append(queued, p)
		}
	}
	if len(queued) == 0 {
		b.edit(ctx, cb, i18n.T(l, "queue.title")+"\n"+i18n.T(l, "queue.empty"),
			[][]domain.Button{navRow(l, "home")})
		return
	}
	items, nav := paginate(queued, page, l, "queue:", "home")
	var lines []string
	for _, p := range items {
		when := "—"
		if p.ScheduledAt != nil {
			when = p.ScheduledAt.Format("2006-01-02 15:04 UTC")
		}
		label := p.ID
		if c, err := b.Svc.Store.Content(b.InstanceID, p.ContentID); err == nil && c.Text != "" {
			label = c.Text
			if r := []rune(label); len(r) > 40 {
				label = string(r[:40]) + "…"
			}
		}
		lines = append(lines, fmt.Sprintf("• %s — %s", label, when))
	}
	b.edit(ctx, cb, i18n.T(l, "queue.title")+"\n"+i18n.T(l, "queue.tz")+"\n"+strings.Join(lines, "\n"), nav)
}

func (b *Bot) showTemplates(ctx context.Context, cb *Callback, l i18n.Lang, page int) {
	templates := b.Svc.Store.Templates(b.InstanceID)
	if len(templates) == 0 {
		b.edit(ctx, cb, i18n.T(l, "templates.title")+"\n"+i18n.T(l, "templates.empty"),
			[][]domain.Button{navRow(l, "home")})
		return
	}
	items, nav := paginate(templates, page, l, "templates:", "home")
	rows := [][]domain.Button{}
	for _, t := range items {
		name := t.Name
		if r := []rune(name); len(r) > 40 {
			name = string(r[:40]) + "…"
		}
		rows = append(rows, []domain.Button{btn(i18n.T(l, "btn.use_template", name), "usetpl:"+t.ID)})
	}
	rows = append(rows, nav...)
	b.edit(ctx, cb, i18n.T(l, "templates.title")+"\n"+i18n.T(l, "templates.hint"), rows)
}

func (b *Bot) showInbox(ctx context.Context, cb *Callback, l i18n.Lang, page int) {
	msgs, err := b.Svc.InboxList(b.InstanceID, cb.FromID)
	if err != nil {
		b.edit(ctx, cb, b.errText(l, err), [][]domain.Button{navRow(l, "home")})
		return
	}
	st, _ := b.Svc.Store.Settings(b.InstanceID)
	link := fmt.Sprintf("https://t.me/%s?start=inbox_%s", b.BotName, st.InboxCode)
	if len(msgs) == 0 {
		b.edit(ctx, cb, i18n.T(l, "inbox.title")+"\n"+i18n.T(l, "inbox.empty")+"\n\n"+i18n.T(l, "inbox.link", link),
			[][]domain.Button{navRow(l, "home")})
		return
	}
	items, nav := paginate(msgs, page, l, "inbox:", "home")
	rows := [][]domain.Button{}
	for _, m := range items {
		preview := m.Text
		if len([]rune(preview)) > 30 {
			preview = string([]rune(preview)[:30]) + "…"
		}
		rows = append(rows, []domain.Button{btn("💌 "+preview, "ib:"+m.ID)})
	}
	rows = append(rows, nav...)
	b.edit(ctx, cb, i18n.T(l, "inbox.title")+"\n"+i18n.T(l, "inbox.link", link), rows)
}

func (b *Bot) showInboxItem(ctx context.Context, cb *Callback, l i18n.Lang, id string) {
	msg, err := b.Svc.Store.InboxMessage(b.InstanceID, id)
	if err != nil {
		b.stale(ctx, cb, l)
		return
	}
	b.edit(ctx, cb, i18n.T(l, "inbox.title")+"\n\n"+msg.Text, [][]domain.Button{
		{btn(i18n.T(l, "btn.reply"), "ibreply:"+id), btn(i18n.T(l, "btn.publish"), "ibpub:"+id)},
		{btn(i18n.T(l, "btn.block"), "ibblock:"+id)},
		navRow(l, "inbox:0"),
	})
}

func (b *Bot) publishInbox(ctx context.Context, cb *Callback, l i18n.Lang, id string) {
	channels := b.Svc.Store.Channels(b.InstanceID)
	if len(channels) == 0 {
		b.edit(ctx, cb, i18n.T(l, "channels.empty"), [][]domain.Button{navRow(l, "inbox:0")})
		return
	}
	pub, err := b.Svc.PublishInbox(ctx, b.InstanceID, cb.FromID, id, []string{channels[0].ID})
	if err != nil {
		b.edit(ctx, cb, b.errText(l, err), [][]domain.Button{navRow(l, "inbox:0")})
		return
	}
	b.Svc.DeliverPending(ctx, b.InstanceID)
	b.edit(ctx, cb, i18n.T(l, "working"), nil)
	lines, allOK := b.deliveryReport(l, pub.ID)
	key := "compose.done"
	if !allOK {
		key = "compose.partial"
	}
	b.sendNew(ctx, cb.ChatID, i18n.T(l, key, lines), [][]domain.Button{navRow(l, "")})
}

func (b *Bot) showAds(ctx context.Context, cb *Callback, l i18n.Lang) {
	// Free plan: no approval queue and no mandatory-ads label/control —
	// just how it works. Paid: proposals awaiting decision.
	if b.Svc.Plan(ctx, b.InstanceID) == domain.PlanFree {
		b.edit(ctx, cb, i18n.T(l, "ads.title")+"\n"+i18n.T(l, "ads.none"),
			[][]domain.Button{navRow(l, "home")})
		return
	}
	var rows [][]domain.Button
	var lines []string
	for _, a := range b.Svc.Store.AdPlacements(b.InstanceID) {
		if a.State != "proposed" {
			continue
		}
		channelTitle := a.ChannelID
		if ch, err := b.Svc.Store.Channel(b.InstanceID, a.ChannelID); err == nil {
			channelTitle = ch.Title
		}
		lines = append(lines, i18n.T(l, "ads.line", a.ButtonText, channelTitle, a.Kind))
		rows = append(rows, []domain.Button{
			btn(i18n.T(l, "btn.approve"), "adok:"+a.ID),
			btn(i18n.T(l, "btn.reject"), "adno:"+a.ID)})
	}
	if len(lines) == 0 {
		b.edit(ctx, cb, i18n.T(l, "ads.title")+"\n"+i18n.T(l, "ads.how")+"\n"+i18n.T(l, "ads.none"),
			[][]domain.Button{navRow(l, "home")})
		return
	}
	rows = append(rows, navRow(l, "home"))
	b.edit(ctx, cb, i18n.T(l, "ads.title")+"\n"+i18n.T(l, "ads.pending")+"\n"+strings.Join(lines, "\n"), rows)
}

func (b *Bot) decideAd(ctx context.Context, cb *Callback, l i18n.Lang, id string, approve bool) {
	if _, err := b.Svc.DecideAd(ctx, b.InstanceID, cb.FromID, id, approve); err != nil {
		b.edit(ctx, cb, b.errText(l, err), [][]domain.Button{navRow(l, "ads")})
		return
	}
	key := "ads.rejected"
	if approve {
		key = "ads.approved"
	}
	b.edit(ctx, cb, i18n.T(l, key), [][]domain.Button{navRow(l, "ads")})
}

func (b *Bot) showSettings(ctx context.Context, cb *Callback, l i18n.Lang) {
	st, _ := b.Svc.Store.Settings(b.InstanceID)
	inbox := i18n.T(l, "settings.off")
	if st.InboxEnabled {
		inbox = i18n.T(l, "settings.on")
	}
	text := fmt.Sprintf("%s\n\n%s: %s\n%s: %s\n%s",
		i18n.T(l, "settings.title"), i18n.T(l, "settings.lang"), string(l),
		i18n.T(l, "settings.inbox"), inbox,
		i18n.T(l, "plan."+string(b.Svc.Plan(ctx, b.InstanceID))))
	b.edit(ctx, cb, text, [][]domain.Button{
		{btn(i18n.T(l, "btn.lang_fa"), "setlang:fa"), btn(i18n.T(l, "btn.lang_en"), "setlang:en")},
		{btn(i18n.T(l, map[bool]string{true: "settings.inbox_turn_off", false: "settings.inbox_turn_on"}[st.InboxEnabled]), "setinbox")},
		navRow(l, "home"),
	})
}
