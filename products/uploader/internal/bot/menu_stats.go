package bot

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Package A: statistics (S24) and the reports from users (S05b's data, opened
// from here and from /reports). Spec: docs/bot-ux-spec.md section 3.9.

type topCodesStore interface {
	TopCodes(ctx context.Context, days, limit int) ([]store.CodeCount, error)
}

func init() {
	RegisterCallback("st:", Callback{Perm: admin.ViewStats, Run: stCallback})
	RegisterShortcut("stats", Shortcut{Perm: admin.ViewStats, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen {
		return b.statsScreen(ctx, c.Admin)
	}})
	RegisterShortcut("reports", Shortcut{Perm: admin.ManageCodes, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen {
		return b.reportsScreen(ctx)
	}})
}

func stCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	parts := strings.Split(c.Arg, ":")
	switch parts[0] {
	case "h":
		b.Render(ctx, c.Chat, c.MessageID, b.statsScreen(ctx, c.Admin))
	case "top":
		b.Render(ctx, c.Chat, c.MessageID, b.topScreen(ctx))
	case "rp", "r", "rc":
		if !c.Admin.Can(admin.ManageCodes) {
			return CallbackAnswer{}
		}
		switch parts[0] {
		case "rp":
			b.Render(ctx, c.Chat, c.MessageID, b.reportsScreen(ctx))
		case "r":
			if len(parts) == 2 {
				b.Render(ctx, c.Chat, c.MessageID, b.reportScreen(ctx, c.Admin, parts[1]))
			}
		case "rc":
			if len(parts) == 3 {
				b.Render(ctx, c.Chat, c.MessageID, b.reportConfirm(ctx, parts[1], parts[2]))
			}
		}
	}
	return CallbackAnswer{}
}

// statsScreen is S24.
func (b *Bot) statsScreen(ctx context.Context, a admin.Admin) ui.Screen {
	u, err := b.store.UserStats(ctx)
	if err != nil {
		return failScreen("st:h")
	}
	d, _ := b.store.DeliveryStats(ctx)
	cs, _ := b.store.CodeStats(ctx)
	p := ui.NewPage("📊", "آمار").Blank()
	p.Text(fmt.Sprintf("کاربران: %s (امروز %s جدید)", ui.Int(int64(u.Total)), ui.Int(int64(u.NewToday))))
	p.Text(fmt.Sprintf("فعال: 7 روز %s · 30 روز %s", ui.Int(int64(u.Active7d)), ui.Int(int64(u.Active30d))))
	p.Text(fmt.Sprintf("دریافت: امروز %s · 7 روز %s · کل %s", ui.Int(int64(d.Today)), ui.Int(int64(d.D7)), ui.Int(int64(d.Total))))
	p.Text(fmt.Sprintf("کدها: %s فعال · %s غیرفعال", ui.Int(int64(cs.Enabled)), ui.Int(int64(cs.Total-cs.Enabled))))
	if ts, ok := storeAs[topCodesStore](b); ok {
		if top, err := ts.TopCodes(ctx, 7, 1); err == nil && len(top) > 0 {
			p.Blank().Line("پرطرفدارترین: " + ui.Code(top[0].Slug) + " (" + ui.Int(int64(top[0].Count)) + ")")
		}
	}
	s := ui.Screen{Text: p.String()}
	row := []ui.Btn{ui.Cb("📈 کدهای پرطرفدار", "st:top")}
	if a.Can(admin.ManageCodes) {
		row = append(row, ui.Cb("⚠️ گزارش‌ها ("+ui.Int(int64(b.openReportCount(ctx)))+")", "st:rp"))
	}
	s.Add(row...)
	row = []ui.Btn{ui.Cb("🔄 تازه‌سازی", "st:h")}
	if b.panelURL != "" {
		row = append(row, ui.Link("🌐 آمار کامل در پنل", b.panelURL))
	}
	s.Add(row...)
	s.Add(ui.Nav("a:h")...)
	return s
}

// topScreen lists the most delivered codes of the last seven days.
func (b *Bot) topScreen(ctx context.Context) ui.Screen {
	p := ui.NewPage("📈", "کدهای پرطرفدار").Blank()
	ts, ok := storeAs[topCodesStore](b)
	var top []store.CodeCount
	if ok {
		top, _ = ts.TopCodes(ctx, 7, 8)
	}
	if len(top) == 0 {
		p.Text("در 7 روز گذشته چیزی دریافت نشده.")
	} else {
		p.Text("بیشترین دریافت در 7 روز گذشته:")
		for i, t := range top {
			line := fmt.Sprintf("%s. %s · %s دریافت", strconv.Itoa(i+1), ui.Code(t.Slug), ui.Int(int64(t.Count)))
			p.Line(line)
		}
	}
	return p.Screen(ui.Nav("st:h"))
}

// reportsScreen lists the open reports from users with a chip per report.
func (b *Bot) reportsScreen(ctx context.Context) ui.Screen {
	ds, ok := b.disc()
	if !ok {
		return failScreen("a:h")
	}
	rs, err := ds.Reports(ctx, true, 8)
	if err != nil {
		return failScreen("a:h")
	}
	p := ui.NewPage("⚠️", "گزارش‌ها").Blank()
	if len(rs) == 0 {
		p.Text("گزارشِ بازی نیست.")
		return p.Screen(ui.Nav("a:h"))
	}
	p.Text("گزارش‌های بررسی‌نشده:")
	now := b.now()
	for i, r := range rs {
		p.Line(fmt.Sprintf("%s. %s · %s", strconv.Itoa(i+1), ui.Code(r.CodeSlug), ui.Relative(r.CreatedAt, now)))
	}
	p.Hint("شمارهٔ گزارش را بزنید.")
	s := ui.Screen{Text: p.String()}
	s.AddRows(ui.NumberChips(len(rs), func(i int) string { return ui.D("st", "r", strconv.FormatInt(rs[i].ID, 10)) })...)
	s.Add(ui.Nav("a:h")...)
	return s
}

// reportScreen is one report with the four things an admin can do with it.
func (b *Bot) reportScreen(ctx context.Context, a admin.Admin, rawID string) ui.Screen {
	id, err := strconv.ParseInt(rawID, 10, 64)
	ds, ok := b.disc()
	if err != nil || !ok {
		return failScreen("st:rp")
	}
	r, err := ds.Report(ctx, id)
	if err != nil {
		p := ui.NewPage("⚠️", "گزارش").Blank().Text("این گزارش دیگر وجود ندارد یا بررسی شده.")
		return p.Screen(ui.Nav("st:rp"))
	}
	p := ui.NewPage("⚠️", "گزارش").Blank().
		Field("کد", ui.Code(r.CodeSlug)).
		Field("گزارش‌دهنده", ui.Code(strconv.FormatInt(r.Reporter, 10))).
		Field("زمان", ui.Relative(r.CreatedAt, b.now()))
	if !r.Open() {
		p.Text("این گزارش بررسی شده است.")
		return p.Screen(ui.Nav("st:rp"))
	}
	s := ui.Screen{Text: p.String()}
	id64 := strconv.FormatInt(r.ID, 10)
	s.Add(ui.Cb("👁 دیدن رسانه", ui.D("ra", "v", id64)), ui.Cb("✅ بررسی شد", ui.D("ra", "o", id64)))
	row := []ui.Btn{ui.Cb("🗑 حذف رسانه", ui.D("st", "rc", "d", id64))}
	if a.Can(admin.ManageUsers) {
		row = append(row, ui.Cb("🚫 مسدود گزارش‌دهنده", ui.D("st", "rc", "b", id64)))
	}
	s.Add(row...)
	s.Add(ui.Nav("st:rp")...)
	return s
}

// reportConfirm asks before the two destructive report actions; its yes
// button is the existing "ra:" route.
func (b *Bot) reportConfirm(ctx context.Context, act, id string) ui.Screen {
	back := ui.D("st", "r", id)
	switch act {
	case "d":
		return ui.ConfirmDanger("🗑", "حذف رسانه", "رسانهٔ گزارش‌شده از کد پاک می‌شود.", "این کار برگشت‌پذیر نیست.", "🗑 بله، حذف شود", ui.D("ra", "d", id), back)
	case "b":
		return ui.ConfirmDanger("🚫", "مسدود کردن", "گزارش‌دهنده دیگر نمی‌تواند از ربات استفاده کند.", "بعداً از «👥 کاربران» آزاد می‌شود.", "🚫 بله، مسدود شود", ui.D("ra", "b", id), back)
	}
	return failScreen("st:rp")
}

// failScreen is the guide's internal-error page (E15): what happened, what to
// do, and a way out.
func failScreen(back string) ui.Screen {
	return ui.NewPage("⚠️", "مشکلی پیش آمد").Blank().
		Text("کاری انجام نشد. کمی بعد دوباره امتحان کنید.").
		Screen(ui.Nav(back))
}
