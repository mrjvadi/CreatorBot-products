package bot

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
)

// Package A: admins and permissions (S31) and the admin history. Spec:
// docs/bot-ux-spec.md 3.11.
//
//	ad:a                 the list
//	ad:add               typed input: who (an id, or the user picker)
//	ad:o:<id>            the permissions page of one admin (or a new one)
//	ad:ap:<id>:<mask>    flip nothing: show the page with that permission mask
//	ad:as:<id>:<mask>    save the mask
//	ad:rm:<id>           ask, then ad:ry:<id> (remove)
//	ad:log               the history, newest first; ad:lg:<before> the next page
//
// The permission mask is a number so the page can be rebuilt from a button:
// 1 codes, 2 settings, 4 admins, 8 users, 16 broadcast, 32 stats.

type permBit struct {
	bit   int
	label string
	perm  admin.Permission
}

var permBits = []permBit{
	{1, "کدها", admin.ManageCodes},
	{2, "تنظیمات", admin.ManageSettings},
	{4, "ادمین‌ها", admin.ManageAdmins},
	{8, "کاربران", admin.ManageUsers},
	{16, "پیام همگانی", admin.Broadcast},
	{32, "آمار", admin.ViewStats},
}

func maskOf(p admin.Perms) int {
	m := 0
	for _, pb := range permBits {
		if (admin.Admin{Perms: p}).Can(pb.perm) {
			m |= pb.bit
		}
	}
	return m
}

func permsOf(mask int) admin.Perms {
	return admin.Perms{
		ManageCodes: mask&1 != 0, ManageSettings: mask&2 != 0, ManageAdmins: mask&4 != 0,
		ManageUsers: mask&8 != 0, Broadcast: mask&16 != 0, ViewStats: mask&32 != 0,
	}
}

func init() {
	open := func(ctx context.Context, b *Bot, c CmdContext) ui.Screen { return b.adminsScreen(ctx, c.Admin) }
	RegisterShortcut("admin", Shortcut{Perm: admin.ManageAdmins, Open: open})
	RegisterShortcut("admins", Shortcut{Perm: admin.ManageAdmins, Open: open})
	RegisterShortcut("audit", Shortcut{Perm: admin.ManageAdmins, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen {
		return b.auditScreen(ctx, 0)
	}})
}

var inAdminPick = RegisterInput("admin_pick", InputSpec{
	Perm: admin.ManageAdmins,
	Prompt: func(map[string]string) ui.Screen {
		return ui.PromptIcon("🛡", "افزودن ادمین", "شناسهٔ عددیِ کاربر را بفرستید، یا او را از دکمهٔ انتخاب کاربر بفرستید.", "12345678", ui.InputCancel)
	},
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		id, ok := pickedID(in.Msg, in.Text)
		if !ok {
			return InputResult{Err: "شناسه را با عدد بنویسید؛ مثلاً " + "12345678" + "."}
		}
		s := b.adminEditor(ctx, in.Admin, id, -1)
		return InputResult{Done: &s}
	},
})

func (b *Bot) adminsCallback(ctx context.Context, c CallbackCtx, p []string) CallbackAnswer {
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	arg := func(i int) string {
		if i < len(p) {
			return p[i]
		}
		return ""
	}
	switch p[0] {
	case "a":
		show(b.adminsScreen(ctx, c.Admin))
	case "add":
		b.AskInput(ctx, inAdminPick, c.Chat, c.User, c.MessageID, "ad:a", nil)
		b.sendPicker(ctx, c.Chat, pickAdminRequest, "👤 یا کاربر را از دکمهٔ زیر انتخاب کنید.")
	case "o":
		id, ok := parseUserID(arg(1))
		if !ok {
			return CallbackAnswer{}
		}
		show(b.adminEditor(ctx, c.Admin, id, -1))
	case "ap":
		id, ok := parseUserID(arg(1))
		mask, err := strconv.Atoi(arg(2))
		if !ok || err != nil || mask < 0 || mask > 63 {
			return CallbackAnswer{}
		}
		show(b.adminEditor(ctx, c.Admin, id, mask))
	case "as":
		return b.saveAdmin(ctx, c, arg(1), arg(2))
	case "rm":
		id, ok := parseUserID(arg(1))
		if !ok {
			return CallbackAnswer{}
		}
		if a, err := b.store.Admin(ctx, id); err != nil || a.IsOwner {
			return CallbackAnswer{Text: "مالک را نمی‌شود حذف کرد.", Alert: true}
		}
		show(ui.ConfirmDanger("🗑", "حذف ادمین", "ادمین "+ui.Code(arg(1))+" دیگر به بخش مدیریت دسترسی ندارد.",
			"هر وقت خواستید دوباره اضافه‌اش کنید.", "🗑 بله، حذف شود", ui.D("ad", "ry", arg(1)), ui.D("ad", "o", arg(1))))
	case "ry":
		id, ok := parseUserID(arg(1))
		if !ok {
			return CallbackAnswer{}
		}
		if err := b.store.RemoveAdmin(ctx, id); err != nil {
			return CallbackAnswer{Text: "چنین ادمینی نیست (مالک را نمی‌شود حذف کرد).", Alert: true}
		}
		b.dropAdminCommands(ctx, id)
		show(b.adminsScreen(ctx, c.Admin))
		return CallbackAnswer{Text: "🗑 ادمین حذف شد."}
	case "log":
		show(b.auditScreen(ctx, 0))
	case "lg":
		before, _ := strconv.ParseInt(arg(1), 10, 64)
		show(b.auditScreen(ctx, before))
	}
	return CallbackAnswer{}
}

// permNames lists an admin's permissions in words.
func permNames(p admin.Perms) string {
	var out []string
	m := maskOf(p)
	for _, pb := range permBits {
		if m&pb.bit != 0 {
			out = append(out, pb.label)
		}
	}
	if len(out) == 0 {
		return "بدون دسترسی"
	}
	return strings.Join(out, "، ")
}

// adminsScreen is S31.
func (b *Bot) adminsScreen(ctx context.Context, viewer admin.Admin) ui.Screen {
	all, err := b.store.Admins(ctx)
	if err != nil {
		return failScreen("a:h")
	}
	p := ui.NewPage("🛡", "ادمین‌ها").Blank()
	var others []admin.Admin
	for _, a := range all {
		if a.IsOwner {
			who := ui.Code(strconv.FormatInt(a.TelegramID, 10))
			if a.TelegramID == viewer.TelegramID {
				who = "شما"
			}
			p.Line("مالک: " + who)
			continue
		}
		others = append(others, a)
	}
	if len(others) > 9 {
		others = others[:9]
	}
	if len(others) == 0 {
		p.Text("ادمین دیگری ندارید.")
	}
	for i, a := range others {
		p.Line(fmt.Sprintf("%s. %s · %s", strconv.Itoa(i+1), ui.Code(strconv.FormatInt(a.TelegramID, 10)), ui.Esc(permNames(a.Perms))))
	}
	s := ui.Screen{Text: p.String()}
	s.Add(ui.Primary("➕ افزودن ادمین", "ad:add"), ui.Cb("📜 تاریخچهٔ ادمین‌ها", "ad:log"))
	s.AddRows(ui.NumberChips(len(others), func(i int) string { return ui.D("ad", "o", strconv.FormatInt(others[i].TelegramID, 10)) })...)
	s.Add(ui.Nav("a:h")...)
	return s
}

// adminEditor is the permissions page. mask < 0 means "start from what the
// person has now" (nothing for a new admin except the statistics).
func (b *Bot) adminEditor(ctx context.Context, granter admin.Admin, id int64, mask int) ui.Screen {
	idArg := strconv.FormatInt(id, 10)
	cur, err := b.store.Admin(ctx, id)
	exists := err == nil
	if exists && cur.IsOwner {
		return ui.NewPage("⚠️", "مالک ربات").Blank().
			Text("دسترسی‌های مالک را نمی‌شود تغییر داد.").Screen(ui.Nav("ad:a"))
	}
	if mask < 0 {
		mask = 32
		if exists {
			mask = maskOf(cur.Perms)
		}
	}
	title := "افزودن ادمین"
	if exists {
		title = "دسترسی‌های ادمین"
	}
	p := ui.NewPage("🛡", title).Blank().
		Field("کاربر", ui.Code(idArg)).
		Text("دسترسی‌ها را انتخاب کنید و «ذخیره» را بزنید.")
	s := ui.Screen{Text: p.String()}
	var chips []ui.Btn
	for _, pb := range permBits {
		if !granter.Can(pb.perm) {
			continue // nobody can hand out what they do not have
		}
		chips = append(chips, ui.Chip(pb.label, mask&pb.bit != 0, ui.D("ad", "ap", idArg, strconv.Itoa(mask^pb.bit))))
	}
	s.AddRows(ui.ChipRows(3, chips...)...)
	s.Add(ui.Success("✅ ذخیره", ui.D("ad", "as", idArg, strconv.Itoa(mask))))
	if exists {
		s.Add(ui.Cb("🗑 حذف ادمین", ui.D("ad", "rm", idArg)))
	}
	s.Add(ui.Nav("ad:a")...)
	return s
}

func (b *Bot) saveAdmin(ctx context.Context, c CallbackCtx, rawID, rawMask string) CallbackAnswer {
	id, ok := parseUserID(rawID)
	mask, err := strconv.Atoi(rawMask)
	if !ok || err != nil || mask < 0 || mask > 63 {
		return CallbackAnswer{}
	}
	if cur, err := b.store.Admin(ctx, id); err == nil && cur.IsOwner {
		return CallbackAnswer{Text: "دسترسی‌های مالک را نمی‌شود تغییر داد.", Alert: true}
	}
	perms := permsOf(mask)
	if !admin.MayGrant(c.Admin, perms) {
		return CallbackAnswer{Text: "نمی‌توانید دسترسی‌ای بدهید که خودتان ندارید.", Alert: true}
	}
	if err := b.store.SaveAdmin(ctx, admin.Admin{TelegramID: id, Perms: perms}, c.User); err != nil {
		b.log.Warn("save admin", "err", err)
		return CallbackAnswer{Text: "کاری انجام نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
	}
	b.syncAdminCommands(ctx, admin.Admin{TelegramID: id, Perms: perms})
	b.Render(ctx, c.Chat, c.MessageID, b.adminsScreen(ctx, c.Admin))
	return CallbackAnswer{Text: "✅ ذخیره شد."}
}

const auditPerPage = 8

// auditScreen is the history of what admins did, newest first. before is the
// id of the last row of the previous page (0 for the first).
func (b *Bot) auditScreen(ctx context.Context, before int64) ui.Screen {
	ds, ok := b.disc()
	if !ok {
		return failScreen("ad:a")
	}
	rows, err := ds.AuditLog(ctx, auditPerPage, before)
	if err != nil {
		return failScreen("ad:a")
	}
	p := ui.NewPage("📜", "تاریخچهٔ ادمین‌ها").Blank()
	if len(rows) == 0 {
		p.Text("هنوز چیزی ثبت نشده.")
		return p.Screen(ui.Nav("ad:a"))
	}
	now := b.now()
	for _, r := range rows {
		p.Line(fmt.Sprintf("%s · %s · %s", ui.Relative(r.At, now), ui.Code(strconv.FormatInt(r.Actor, 10)), ui.Code(r.Action)))
	}
	s := ui.Screen{Text: p.String()}
	if len(rows) == auditPerPage {
		s.Add(ui.Cb("بعدی ▶", ui.D("ad", "lg", strconv.FormatInt(rows[len(rows)-1].ID, 10))))
	}
	s.Add(ui.Nav("ad:a")...)
	return s
}
