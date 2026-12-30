package bot

import (
	"context"
	"strconv"
	"time"

	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/codelink"
)

func linkStateFa(l codelink.Link, st codelink.Stats, now time.Time) string {
	switch l.StateFor(now, st.Taken, false) {
	case codelink.Off:
		return "🔴 خاموش"
	case codelink.Expired:
		return "⌛️ منقضی"
	case codelink.Full:
		return "👥 پر شده"
	case codelink.OK:
	}
	return "🟢 روشن"
}

func (b *Bot) linkListScreen(ctx context.Context, ls linkAdminStore, c code.Code) ui.Screen {
	id := string(c.ID)
	links, err := ls.CodeLinks(ctx, c.ID)
	if err != nil {
		b.log.Error("list links", "err", err)
		return internalErr(ui.D("ln", "l", id))
	}
	stats, err := ls.LinkStats(ctx, c.ID)
	if err != nil {
		b.log.Warn("link stats", "err", err)
	}
	only, err := ls.NamedLinksOnly(ctx, c.ID)
	if err != nil {
		return internalErr(ui.D("ln", "l", id))
	}
	p := ui.NewPage("🔗", "لینک‌های نام‌دار").Blank().Field("کد", ui.Code(string(c.Slug)))
	if len(links) == 0 {
		p.Blank().Text("هنوز لینکی ندارید. با لینک نام‌دار می‌فهمید هر کانال چند نفر آورده است.")
	}
	for i, l := range links {
		st := stats[l.ID]
		p.Line(ui.Int(int64(i+1)) + ". " + ui.Esc(l.Name) + " · " + linkStateFa(l, st, b.now()) +
			" · " + ui.Int(int64(st.Received)) + " نفر دریافت")
	}
	if only {
		p.Blank().Line(ui.Warn(msgOwnLinkClosed))
	} else if len(links) > 0 {
		p.Hint(msgOwnLinkStays)
	}
	s := ui.Screen{Text: p.String()}
	s.AddRows(ui.NumberChips(len(links), func(i int) string { return ui.D("ln", "o", id, strconv.FormatInt(links[i].ID, 10)) })...)
	s.Add(ui.Primary("➕ لینک تازه", ui.D("ln", "a", id)))
	s.Add(ui.Toggle("🔒", "فقط با لینک نام‌دار", only, ui.D("ln", "n", id)))
	s.Add(ui.Nav(ui.D("c", "o", id))...)
	return s
}

func (b *Bot) linkScreen(ctx context.Context, ls linkAdminStore, c code.Code, l codelink.Link) ui.Screen {
	id, lid := string(c.ID), strconv.FormatInt(l.ID, 10)
	stats, err := ls.LinkStats(ctx, c.ID)
	if err != nil {
		b.log.Warn("link stats", "err", err)
	}
	st := stats[l.ID]
	p := ui.NewPage("🔗", "لینک").Blank().FieldText("نام", l.Name)
	p.Line(linkStateFa(l, st, b.now()))
	link := b.deepLink(code.Slug(l.Payload))
	if link != "" {
		p.Line(ui.Code(link))
	}
	p.Blank().Line("باز کردند: " + ui.Int(int64(st.Opened)) + " نفر")
	p.Line("دریافت کردند: " + ui.Int(int64(st.Received)) + " نفر")
	p.Line("دریافت‌ها: " + countFa(st.Downloads, "بار"))
	expiry, limit := "ندارد", "بدون سقف"
	if !l.ExpiresAt.IsZero() {
		expiry = ui.Jalali(l.ExpiresAt)
	}
	if l.MaxPeople > 0 {
		limit = ui.Int(int64(l.MaxPeople)) + " نفر"
	}
	s := ui.Screen{Text: p.String()}
	if link != "" {
		s.Add(ui.CopyBtn("📋 کپی لینک", link).Styled(ui.StylePrimary), ui.Link("📤 اشتراک‌گذاری", shareURL(link)))
	}
	toggle := ui.Cb("⏸ خاموش‌کردن", ui.D("ln", "t", id, lid))
	if !l.Active {
		toggle = ui.Cb("▶️ روشن‌کردن", ui.D("ln", "t", id, lid))
	}
	s.Add(toggle)
	s.Add(ui.Value("📅", "انقضا", expiry, ui.D("ln", "e", id, lid)), ui.Value("👥", "سقف", limit, ui.D("ln", "c", id, lid)))
	s.Add(ui.Danger("🗑 حذف لینک", ui.D("ln", "d", id, lid)))
	s.Add(ui.Nav(ui.D("ln", "l", id))...)
	return s
}

func linkPicker(c code.ID, l codelink.Link, verb, title string, chips []ui.Btn) ui.Screen {
	back := ui.D("ln", "o", string(c), strconv.FormatInt(l.ID, 10))
	s := ui.NewPage("🔗", title).Blank().FieldText("لینک", l.Name).Screen()
	s.AddRows(ui.ChipRows(3, chips...)...)
	if verb == "c" {
		s.Add(ui.Cb("✏️ عدد دلخواه", ui.D("ln", "k", string(c), strconv.FormatInt(l.ID, 10))))
	}
	s.Add(ui.Nav(back)...)
	return s
}

func (b *Bot) expiryChips(id code.ID, l codelink.Link) []ui.Btn {
	d := func(n string) string { return ui.D("ln", "e", string(id), strconv.FormatInt(l.ID, 10), n) }
	return []ui.Btn{ui.Chip("ندارد", l.ExpiresAt.IsZero(), d("0")), ui.Chip("1 روز", false, d("1")),
		ui.Chip("7 روز", false, d("7")), ui.Chip("30 روز", false, d("30"))}
}

func limitChips(id code.ID, l codelink.Link) []ui.Btn {
	chip := func(label string, n int) ui.Btn {
		return ui.Chip(label, l.MaxPeople == n, ui.D("ln", "c", string(id), strconv.FormatInt(l.ID, 10), strconv.Itoa(n)))
	}
	return []ui.Btn{chip("بدون سقف", 0), chip("10", 10), chip("100", 100), chip("1,000", 1000)}
}
