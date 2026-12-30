package bot

import (
	"context"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/runreport"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/lang"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

// The reports of the locks in the bot: «جزئیات» on a lock's screen, and the
// shared report link.

// reportsShown is whether the bot may show reports.
func (b *Bot) reportsShown(ctx context.Context) bool {
	return b.reports != nil && b.switchedOn(ctx, switches.ReportView)
}

func (b *Bot) switchedOn(ctx context.Context, key string) bool {
	r, ok := storeAs[switches.Reader](b)
	return !ok || switches.On(ctx, r, b.log, key)
}

// reportText is the report of id as a message; ok is false when there is none
// this person may read.
func (b *Bot) reportText(ctx context.Context, id string, isAdmin bool) (string, bool) {
	settings, ok := storeAs[runreport.Settings](b)
	if !ok || b.reports == nil {
		return "", false
	}
	text, ok, err := b.reports.Runs.ReadText(ctx, id, runreport.Reading{Admin: isAdmin,
		SharingOn: b.switchedOn(ctx, switches.ReportShare), Settings: settings})
	if err != nil {
		b.log.Warn("report", "err", err)
	}
	return text, ok
}

// glReportScreen is the newest report of one lock.
func (b *Bot) glReportScreen(ctx context.Context, l forcejoin.Lock) ui.Screen {
	text := lang.Own.FA("bot.report.none")
	if b.reportsShown(ctx) {
		runs, _, err := b.reports.Runs.List(ctx, forcejoin.Subject(l.ID), 1, 0)
		if err != nil {
			b.log.Warn("report", "lock", l.ID, "err", err)
		}
		if len(runs) > 0 {
			if got, ok := b.reportText(ctx, runs[0].ID, true); ok {
				text = got
			}
		}
	}
	s := ui.Screen{Text: text}
	s.Add(ui.Nav(ui.D("gl", "o", strconv.FormatInt(l.ID, 10)))...)
	return s
}

// sharedReport answers the /start of a shared report link; false when raw is
// not one, or names no report this person may read, so it is treated as a code.
func (b *Bot) sharedReport(ctx context.Context, chat, user int64, raw string) bool {
	id, ok := strings.CutPrefix(raw, runreport.SharePrefix)
	if _, valid := runreport.ParseCode(id); !ok || !valid || b.reports == nil {
		return false
	}
	a, err := b.store.Admin(ctx, user)
	text, ok := b.reportText(ctx, id, err == nil && a.Can(admin.ManageSettings) && b.reportsShown(ctx))
	if !ok {
		return false
	}
	b.reply(ctx, chat, 0, text, nil)
	return true
}
