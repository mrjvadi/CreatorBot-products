package bot

import (
	"context"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/runreport"
	"github.com/mrjvadi/products/kit/updateloop"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// Reports reads the reports with an ID; *reports.Reports implements it.
type Reports interface {
	Read(ctx context.Context, code string, isAdmin, sharingOn bool) (string, bool, error)
	Recent(ctx context.Context, limit int) ([]runreport.Run, error)
}

const (
	cbReports = "rl"
	cbReport  = "rp:" // + report id
)

// reportButtons is how many of the newest reports the list offers.
const reportButtons = 10

// lookupsPerMinute bounds how often one person can try report ids.
const lookupsPerMinute = 30

// reportCode is the report id a message asks for: "/report ID", a shared
// report's link or a bare id.
func reportCode(text string) (code string, asked bool) {
	text = strings.TrimSpace(text)
	cmd, arg := updateloop.Command(text), ""
	if _, rest, ok := strings.Cut(text, " "); ok {
		arg = strings.TrimSpace(rest)
	}
	switch {
	case cmd == "report" && arg != "":
		return arg, true
	case cmd == "start" && strings.HasPrefix(arg, runreport.SharePrefix):
		return strings.TrimPrefix(arg, runreport.SharePrefix), true
	case cmd == "":
		_, ok := runreport.ParseCode(text)
		return text, ok
	}
	return "", false
}

// report is the report of code for this person, or ok false: admins who see
// statistics read every one, others only a shared one while sharing is on.
func (b *Bot) report(ctx context.Context, user int64, code string) (string, bool) {
	if b.cfg.Reports == nil || !b.on(ctx, texts.FeatureReportView) || !b.lookups.Allow(user) {
		return "", false
	}
	a, err := b.st.Admin(ctx, user)
	text, ok, err := b.cfg.Reports.Read(ctx, code, err == nil && a.Can(admin.Stats), b.on(ctx, texts.FeatureReportShare))
	if err != nil {
		b.log.Warn("report", "err", err)
	}
	return text, ok
}

// reportMessage answers a message that asks for a report; false: it asks for
// none this person may read, and is handled like any other message.
func (b *Bot) reportMessage(ctx context.Context, m *tg.Message) bool {
	code, asked := reportCode(m.Text)
	if !asked {
		return false
	}
	text, ok := b.report(ctx, m.From.ID, code)
	if ok {
		b.show(ctx, m.Chat.ID, 0, screen{text: text})
	}
	return ok
}

// reportList offers the newest reports as buttons.
func (b *Bot) reportList(ctx context.Context) screen {
	if b.cfg.Reports == nil || !b.on(ctx, texts.FeatureReportView) {
		return b.say(ctx, texts.FeatureOff, "")
	}
	runs, err := b.cfg.Reports.Recent(ctx, reportButtons)
	if err != nil {
		b.log.Warn("list reports", "err", err)
		return b.say(ctx, texts.Busy, "")
	}
	p := b.words(ctx)
	msg := p.T(texts.ReportsTitle)
	if len(runs) == 0 {
		msg = p.T(texts.NoReports)
	}
	rows := make([][]tg.InlineKeyboardButton, 0, len(runs)+1)
	for _, r := range runs {
		rows = append(rows, row(btn(p.T(texts.BtnReport, kitlang.V{"label": clipTitle(r.Label)}), cbReport+r.ID)))
	}
	return screen{msg, keyboard(append(rows, navRow(p, ""))...)}
}

// routeReports handles the report buttons of an admin.
func (b *Bot) routeReports(ctx context.Context, a admin.Admin, data string) (string, *screen) {
	if !a.Can(admin.Stats) {
		return b.words(ctx).T(texts.NoPermission), nil
	}
	if data == cbReports {
		s := b.reportList(ctx)
		return "", &s
	}
	text, ok := b.report(ctx, a.TelegramID, strings.TrimPrefix(data, cbReport))
	if !ok {
		return b.words(ctx).T(texts.FeatureOff), nil
	}
	return "", &screen{text, keyboard(navRow(b.words(ctx), cbReports))}
}
