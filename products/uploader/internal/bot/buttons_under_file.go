package bot

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/botcopy"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// Lane D: the buttons under a delivered file (like, dislike, send again,
// report), the real download count, the request throttle, and the report
// fan-out to admins.
//
// The buttons ride on a separate message after the files: an album cannot
// carry a reply_markup (BOTAPI_FACTS), and a separate message is correct
// whatever the sender of the files does. It is added to the delivery's Sent
// list, so auto-delete removes it with the files.
//
// Every number shown is real: likes and dislikes are one row per person, and
// the download count is the delivery log. All of it is off by default.

const (
	msgReportDone = "این گزارش قبلاً بررسی شده است."
	msgNoPerm     = "برای این کار دسترسی ندارید."
	msgReportText = "⚠️ <b>گزارش رسانه</b>\n\nکد: <code>%s</code>\nگزارش‌دهنده: <code>%d</code>\nشمارهٔ گزارش: %d"
)

func init() {
	RegisterDeliveryStep(DeliveryStep{Name: "spam", Stage: StageBefore, Order: 0, Run: stepSpam})
	RegisterDeliveryStep(DeliveryStep{Name: "buttons", Stage: StageAfter, Order: 200, Run: stepUnderFile})
	RegisterCallback("vu:", Callback{Run: voteCallback(1)})
	RegisterCallback("vd:", Callback{Run: voteCallback(-1)})
	RegisterCallback("rs:", Callback{Run: resendCallback})
	RegisterCallback("rp:", Callback{Run: reportCallback})
	RegisterCallback("ra:", Callback{Perm: admin.ManageCodes, Run: reportActionCallback})
}

// ── throttle ───────────────────────────────────────────────────────────────

func stepSpam(ctx context.Context, b *Bot, d *Delivery) {
	delay, _ := strconv.Atoi(b.value(ctx, texts.KeySpamDelay))
	if delay <= 0 {
		return
	}
	if _, err := b.store.Admin(ctx, d.User); err == nil {
		return // admins are never throttled
	}
	ok, err := b.throttle().Allow(ctx, "spam:"+strconv.FormatInt(d.User, 10), time.Duration(delay)*time.Second)
	if err != nil {
		b.log.Warn("throttle", "err", err)
		return // a throttle that cannot answer must not lock people out
	}
	if !ok {
		b.sayKey(ctx, d.Chat, 0, texts.KeyThrottled, nil)
		d.Skip = true
	}
}

// ── the buttons ────────────────────────────────────────────────────────────

type underCfg struct{ like, report, resend, count bool }

func (b *Bot) underConfig(ctx context.Context) underCfg {
	m := b.settingsMap(ctx, []string{texts.KeyLike, texts.KeyReport, texts.KeyResend, texts.KeyShowCount})
	on := func(k string) bool {
		if v := m[k]; v != "" {
			return v == "1"
		}
		return texts.Default(k) == "1"
	}
	return underCfg{like: on(texts.KeyLike), report: on(texts.KeyReport), resend: on(texts.KeyResend), count: on(texts.KeyShowCount)}
}

func (c underCfg) any() bool { return c.like || c.report || c.resend || c.count }

// underFile picks the text, its values and the keyboard. downloads and votes
// are real counts.
func (b *Bot) underFile(ctx context.Context, cfg underCfg, slug, entry code.Slug, downloads int, votes store.VoteCounts) (string, bottext.Values, *tg.InlineKeyboardMarkup) {
	key, vals := texts.KeyUnderFile, bottext.Values{}
	if cfg.count {
		key, vals = "file.count", bottext.Values{"count": strconv.Itoa(downloads)}
	}
	fits := func(prefix string) bool { return len(prefix+string(slug)) <= 64 }
	var kb tg.InlineKeyboardMarkup
	if cfg.like && fits("vu:") {
		kb.InlineKeyboard = append(kb.InlineKeyboard, []tg.InlineKeyboardButton{
			{Text: fmt.Sprintf("👍 %d", votes.Likes), CallbackData: "vu:" + string(slug)},
			{Text: fmt.Sprintf("👎 %d", votes.Dislikes), CallbackData: "vd:" + string(slug)},
		})
	}
	var row []tg.InlineKeyboardButton
	if cfg.resend && len("rs:"+string(entry)) <= 64 {
		row = append(row, tg.InlineKeyboardButton{Text: b.label(ctx, "btn.resend"), CallbackData: "rs:" + string(entry)})
	}
	if cfg.report && fits("rp:") {
		row = append(row, tg.InlineKeyboardButton{Text: b.label(ctx, "btn.report"), CallbackData: "rp:" + string(slug)})
	}
	if len(row) > 0 {
		kb.InlineKeyboard = append(kb.InlineKeyboard, row)
	}
	if len(kb.InlineKeyboard) == 0 {
		return key, vals, nil
	}
	return key, vals, &kb
}

func stepUnderFile(ctx context.Context, b *Bot, d *Delivery) {
	cfg := b.underConfig(ctx)
	if !cfg.any() {
		return
	}
	downloads, votes := 0, store.VoteCounts{}
	if ds, ok := b.disc(); ok {
		if cfg.count {
			if n, err := ds.DeliveryCount(ctx, d.Code.ID); err == nil {
				downloads = n + 1 // this delivery is recorded by the step that follows
			}
		}
		if cfg.like {
			votes, _ = ds.VoteCountsFor(ctx, d.Code.ID)
		}
	}
	key, vals, kb := b.underFile(ctx, cfg, d.Code.Slug, entryOf(ctx, d.Code), downloads, votes)
	if kb == nil && !cfg.count {
		return // nothing to put under the file
	}
	// Set before sending: if the message fails, the notice after the files are
	// deleted still gives the user a way to ask again.
	d.ResendOn = cfg.resend && len("rs:"+string(entryOf(ctx, d.Code))) <= 64
	if id := b.say(ctx, d.Chat, 0, key, vals, kb, ""); id != 0 {
		d.Carriers = append(d.Carriers, id)
	}
}

// receivedCode resolves the slug of a pressed button to a code the person was
// actually handed. Unknown slug and not-received answer identically, so a
// crafted button cannot probe for codes.
func (b *Bot) receivedCode(ctx context.Context, c CallbackCtx) (code.Code, discStore, bool) {
	ds, ok := b.disc()
	if !ok {
		return code.Code{}, nil, false
	}
	cd, err := b.codeByEntry(ctx, code.Slug(c.Arg))
	if err != nil {
		return code.Code{}, nil, false
	}
	got, err := ds.Received(ctx, cd.ID, c.User)
	if err != nil || !got {
		return code.Code{}, nil, false
	}
	return cd, ds, true
}

func voteCallback(value int) func(context.Context, *Bot, CallbackCtx) CallbackAnswer {
	return func(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
		cfg := b.underConfig(ctx)
		if !cfg.like {
			return CallbackAnswer{}
		}
		cd, ds, ok := b.receivedCode(ctx, c)
		if !ok {
			return b.toast(ctx, "toast.not_received")
		}
		now, counts, err := ds.Vote(ctx, cd.ID, c.User, value)
		if err != nil {
			b.log.Warn("vote", "err", err)
			return b.toast(ctx, "toast.try_later")
		}
		downloads := 0
		if cfg.count {
			downloads, _ = ds.DeliveryCount(ctx, cd.ID)
		}
		key, vals, kb := b.underFile(ctx, cfg, cd.Slug, resendEntry(c.Query.Message, cd.Slug), downloads, counts)
		kb = botcopy.Arranged(ctx, b.words, key, kb)
		_ = b.words.Say(ctx, c.Chat, key, vals, func(html string) error {
			return b.tg.EditMessageText(ctx, c.Chat, c.MessageID, html, kb)
		})
		switch now {
		case 1:
			return CallbackAnswer{Text: b.word(ctx, "toast.liked")}
		case -1:
			return CallbackAnswer{Text: b.word(ctx, "toast.disliked")}
		}
		return CallbackAnswer{Text: b.word(ctx, "toast.vote_cleared")}
	}
}

// resendCallback sends the files again through the normal path, so the gate,
// the limits and the throttle apply exactly as if the code had been typed.
func resendCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	if !b.underConfig(ctx).resend {
		return CallbackAnswer{}
	}
	if _, _, ok := b.receivedCode(ctx, c); !ok {
		return b.toast(ctx, "toast.not_received")
	}
	b.redeem(ctx, c.Chat, c.User, c.Arg, 0)
	return CallbackAnswer{}
}

// ── reports ────────────────────────────────────────────────────────────────

func reportCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	if !b.underConfig(ctx).report {
		return CallbackAnswer{}
	}
	cd, ds, ok := b.receivedCode(ctx, c)
	if !ok {
		return b.toast(ctx, "toast.not_received")
	}
	r, created, err := ds.AddReport(ctx, cd, c.User)
	if err != nil {
		b.log.Warn("report", "err", err)
		return b.toast(ctx, "toast.try_later")
	}
	if !created {
		return b.toast(ctx, "toast.reported_again")
	}
	b.notifyReport(ctx, r)
	return b.toast(ctx, "toast.reported")
}

// notifyReport tells every admin who may act on it. Reports are about codes, so
// the admins who hold manage_codes; the ban button appears only for those who
// also hold manage_users, and is checked again when pressed.
func (b *Bot) notifyReport(ctx context.Context, r store.Report) {
	admins, err := b.store.Admins(ctx)
	if err != nil {
		b.log.Warn("report: list admins", "err", err)
		return
	}
	id := strconv.FormatInt(r.ID, 10)
	for _, a := range admins {
		if !a.Can(admin.ManageCodes) {
			continue
		}
		kb := &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{
			{{Text: "👁 مشاهده", CallbackData: "ra:v:" + id}, {Text: "✅ بررسی شد", CallbackData: "ra:o:" + id}},
			{{Text: "🗑 حذف رسانه", CallbackData: "ra:d:" + id}},
		}}
		if a.Can(admin.ManageUsers) {
			kb.InlineKeyboard = append(kb.InlineKeyboard, []tg.InlineKeyboardButton{{Text: "🚫 بلاک گزارش‌دهنده", CallbackData: "ra:b:" + id}})
		}
		_, _ = b.tg.SendMessage(ctx, a.TelegramID, fmt.Sprintf(msgReportText, html.EscapeString(r.CodeSlug), r.Reporter, r.ID), kb)
	}
}

func reportActionCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	ds, ok := b.disc()
	if !ok {
		return CallbackAnswer{}
	}
	act, rawID, _ := strings.Cut(c.Arg, ":")
	id, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil {
		return CallbackAnswer{}
	}
	r, err := ds.Report(ctx, id)
	if err != nil {
		return CallbackAnswer{Text: msgReportDone, Alert: true}
	}
	if act == "v" {
		b.redeem(ctx, c.Chat, c.User, r.CodeSlug, 0)
		return CallbackAnswer{}
	}
	action := map[string]string{"o": store.ReportDismiss, "d": store.ReportDeleteCode, "b": store.ReportBan}[act]
	if action == "" {
		return CallbackAnswer{}
	}
	if action == store.ReportBan && !c.Admin.Can(admin.ManageUsers) {
		return CallbackAnswer{Text: msgNoPerm, Alert: true}
	}
	if _, err := ds.HandleReport(ctx, id, c.User, action); err != nil {
		if errors.Is(err, store.ErrAlreadyHandled) || errors.Is(err, store.ErrNotFound) {
			return CallbackAnswer{Text: msgReportDone, Alert: true}
		}
		b.log.Warn("handle report", "err", err)
		return CallbackAnswer{Text: msgTryLater, Alert: true}
	}
	result := "✅ بررسی شد."
	switch action {
	case store.ReportDeleteCode:
		result = "🗑 رسانه حذف شد."
	case store.ReportBan:
		if err := b.store.BanUser(ctx, r.Reporter, c.User, "report"); err != nil {
			b.log.Warn("report: ban", "err", err)
			result = "گزارش بسته شد ولی بلاک انجام نشد؛ دستی بلاک کنید."
		} else {
			result = "🚫 گزارش‌دهنده بلاک شد."
		}
	}
	_ = b.tg.EditMessageText(ctx, c.Chat, c.MessageID,
		fmt.Sprintf(msgReportText, html.EscapeString(r.CodeSlug), r.Reporter, r.ID)+"\n\n"+result, nil)
	return CallbackAnswer{Text: result}
}
