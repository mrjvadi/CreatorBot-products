package bot

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Package A: users (S29) and the user page. Spec: docs/bot-ux-spec.md 3.11.
// The admins half of the "ad:" domain is in menu_admins.go.
//
//	ad:u                 users home
//	ad:ls:<f>:<page>     list; f = a (recent), b (banned) or q<digits> (id prefix)
//	ad:ur:<id>           one user
//	ad:ban:<id>          ask, then ad:bny:<id>  (ban)
//	ad:unb:<id>          lift a ban
//	ad:rd:<id>           ask, then ad:rdy:<id>  (give the downloads back)
//	ad:pick              typed input: find a user
//	ad:msg:<id>          typed input: a message to this user (T13)

const (
	userPerPage = 6

	// request ids of the reply-keyboard user pickers
	pickUserRequest  = 1
	pickAdminRequest = 2
)

type usersListStore interface {
	Users(ctx context.Context, query string, filter store.UserFilter, limit, offset int) ([]store.User, int, error)
}

func init() {
	RegisterCallback("ad:", Callback{Run: adCallback})
	open := func(ctx context.Context, b *Bot, c CmdContext) ui.Screen { return b.usersHome(ctx) }
	for _, n := range []string{"ban", "unban", "msg", "resetdl"} {
		RegisterShortcut(n, Shortcut{Perm: admin.ManageUsers, Open: open})
	}
}

var (
	inUserFind = RegisterInput("user_find", InputSpec{
		Perm: admin.ManageUsers,
		Prompt: func(map[string]string) ui.Screen {
			return ui.PromptIcon("👤", "انتخاب کاربر", "شناسهٔ عددیِ کاربر را بفرستید. چند رقمِ اولش هم کافی است.", "12345678", ui.InputCancel)
		},
		Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult { return b.findUser(ctx, in) },
	})
	inUserMsg = RegisterInput("user_msg", InputSpec{
		Perm: admin.ManageUsers,
		Prompt: func(d map[string]string) ui.Screen {
			return ui.PromptIcon("✉️", "پیام به کاربر", "متن را بنویسید؛ همان‌طور که هست به کاربر می‌رسد.", "", ui.InputCancel)
		},
		Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult { return b.sendUserMessage(ctx, in) },
	})
)

// ── callbacks ──────────────────────────────────────────────────────────────

func adCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	if !c.IsAdmin {
		return CallbackAnswer{}
	}
	parts := strings.Split(c.Arg, ":")
	switch parts[0] {
	case "u", "ls", "ur", "ban", "bny", "unb", "rd", "rdy", "pick", "msg":
		if !c.Admin.Can(admin.ManageUsers) {
			return CallbackAnswer{}
		}
		return b.usersCallback(ctx, c, parts)
	case "a", "add", "o", "ap", "as", "rm", "ry", "log", "lg":
		if !c.Admin.Can(admin.ManageAdmins) {
			return CallbackAnswer{}
		}
		return b.adminsCallback(ctx, c, parts)
	}
	return CallbackAnswer{}
}

func (b *Bot) usersCallback(ctx context.Context, c CallbackCtx, p []string) CallbackAnswer {
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	arg := func(i int) string {
		if i < len(p) {
			return p[i]
		}
		return ""
	}
	switch p[0] {
	case "u":
		show(b.usersHome(ctx))
	case "ls":
		page, _ := strconv.Atoi(arg(2))
		show(b.usersList(ctx, arg(1), page))
	case "ur":
		show(b.userPage(ctx, arg(1), ""))
	case "pick":
		b.AskInput(ctx, inUserFind, c.Chat, c.User, c.MessageID, "ad:u", nil)
		b.sendPicker(ctx, c.Chat, pickUserRequest, "👤 یا کاربر را از دکمهٔ زیر انتخاب کنید.")
	case "msg":
		if _, ok := parseUserID(arg(1)); ok {
			b.AskInput(ctx, inUserMsg, c.Chat, c.User, c.MessageID, "ad:ur:"+arg(1), map[string]string{"id": arg(1)})
		}
	case "ban":
		show(b.banConfirm(ctx, arg(1)))
	case "bny":
		id, ok := parseUserID(arg(1))
		if !ok {
			return CallbackAnswer{}
		}
		if err := b.store.BanUser(ctx, id, c.User, ""); err != nil {
			if errors.Is(err, store.ErrInvalid) {
				return CallbackAnswer{Text: "این شخص ادمین است؛ اول او را از ادمینی حذف کنید.", Alert: true}
			}
			b.log.Warn("ban", "err", err)
			return CallbackAnswer{Text: "کاری انجام نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
		}
		b.clearPending(ctx, id)
		show(b.userPage(ctx, arg(1), ""))
		return CallbackAnswer{Text: "🚫 مسدود شد."}
	case "unb":
		id, ok := parseUserID(arg(1))
		if !ok {
			return CallbackAnswer{}
		}
		if err := b.store.UnbanUser(ctx, id); err != nil && !errors.Is(err, store.ErrNotFound) {
			b.log.Warn("unban", "err", err)
			return CallbackAnswer{Text: "کاری انجام نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
		}
		show(b.userPage(ctx, arg(1), ""))
		return CallbackAnswer{Text: "✅ آزاد شد."}
	case "rd":
		show(ui.ConfirmDanger("🔄", "صفر کردن دریافت‌ها",
			"دریافت‌های کاربر "+ui.Code(arg(1))+" از همهٔ کدها صفر می‌شود؛ می‌تواند دوباره بگیرد.",
			"این کار برگشت‌پذیر نیست.", "🔄 بله، صفر شود", ui.D("ad", "rdy", arg(1)), ui.D("ad", "ur", arg(1))))
	case "rdy":
		id, ok := parseUserID(arg(1))
		ds, have := b.disc()
		if !ok || !have {
			return CallbackAnswer{}
		}
		n, err := ds.ResetUserDownloads(ctx, c.User, id, "")
		if err != nil {
			b.log.Warn("resetdl", "err", err)
			return CallbackAnswer{Text: "کاری انجام نشد. کمی بعد دوباره امتحان کنید.", Alert: true}
		}
		show(b.userPage(ctx, arg(1), ""))
		return CallbackAnswer{Text: "🔄 دریافت‌ها صفر شد (" + ui.Int(int64(n)) + ")."}
	}
	return CallbackAnswer{}
}

// ── screens ────────────────────────────────────────────────────────────────

// usersHome is S29.
func (b *Bot) usersHome(ctx context.Context) ui.Screen {
	u, _ := b.store.UserStats(ctx)
	p := ui.NewPage("👥", "کاربران").Blank().
		Text("شناسهٔ عددیِ کاربر را بفرستید تا صفحه‌اش باز شود.").
		Text(fmt.Sprintf("کل: %s · مسدودشده‌ها: %s", ui.Int(int64(u.Total)), ui.Int(int64(u.Banned))))
	s := ui.Screen{Text: p.String()}
	s.Add(ui.Cb("👤 انتخاب کاربر", "ad:pick"), ui.Cb("🚫 مسدودشده‌ها", "ad:ls:b:0"))
	s.Add(ui.Cb("🕘 آخرین کاربران", "ad:ls:a:0"))
	s.Add(ui.Nav("a:h")...)
	return s
}

// usersList is a page of users: recent, banned, or those whose id starts with
// the digits the admin typed.
func (b *Bot) usersList(ctx context.Context, filter string, page int) ui.Screen {
	ls, ok := storeAs[usersListStore](b)
	if !ok {
		return failScreen("ad:u")
	}
	title, query, f := "آخرین کاربران", "", store.UsersAll
	switch {
	case filter == "b":
		title, f = "مسدودشده‌ها", store.UsersBanned
	case strings.HasPrefix(filter, "q") && len(filter) > 1:
		query = filter[1:]
		title = "نتیجهٔ جستجو"
	}
	if page < 0 {
		page = 0
	}
	list, total, err := ls.Users(ctx, query, f, userPerPage, page*userPerPage)
	if err != nil {
		return failScreen("ad:u")
	}
	pages := ui.Pages(total, userPerPage)
	page = ui.Clamp(page, pages)
	p := ui.NewPage("👥", title).Blank()
	if len(list) == 0 {
		p.Text("کاربری پیدا نشد.")
		return p.Screen(ui.Nav("ad:u"))
	}
	p.Text(ui.PageOf(page, pages) + " · " + ui.Int(int64(total)) + " نفر")
	now := b.now()
	for i, u := range list {
		mark := ""
		if u.Banned() {
			mark = " 🔴"
		}
		p.Line(fmt.Sprintf("%s. %s · %s%s", strconv.Itoa(i+1), ui.Code(strconv.FormatInt(u.TelegramID, 10)), ui.Relative(u.LastSeenAt, now), mark))
	}
	p.Hint("شمارهٔ کاربر را بزنید.")
	s := ui.Screen{Text: p.String()}
	s.AddRows(ui.NumberChips(len(list), func(i int) string { return ui.D("ad", "ur", strconv.FormatInt(list[i].TelegramID, 10)) })...)
	s.Add(ui.Pager(page, pages, "ad:ls:"+filter+":")...)
	s.Add(ui.Nav("ad:u")...)
	return s
}

// userPage is the page of one user. note, when set, is a «✅ …» line under the
// title (the result of what the admin just did).
func (b *Bot) userPage(ctx context.Context, rawID, okLine string) ui.Screen {
	id, ok := parseUserID(rawID)
	if !ok {
		return failScreen("ad:u")
	}
	u, err := b.store.User(ctx, id)
	if err != nil {
		p := ui.NewPage("👤", "کاربر").Blank().
			Field("شناسه", ui.Code(strconv.FormatInt(id, 10))).
			Text("این شخص هنوز از ربات استفاده نکرده است.").
			Hint("می‌توانید از همین حالا مسدودش کنید.")
		return p.Screen([]ui.Btn{ui.Danger("🚫 مسدود", ui.D("ad", "ban", strconv.FormatInt(id, 10)))}, ui.Nav("ad:u"))
	}
	status := ui.Status(ui.DotActive, "فعال")
	switch {
	case u.Banned():
		status = ui.Status(ui.DotStopped, "مسدود")
	case u.Blocked():
		status = ui.Status(ui.DotGrace, "ربات را بلاک کرده")
	}
	now := b.now()
	p := ui.NewPage("👤", "کاربر").Blank()
	if okLine != "" {
		p.Text("✅ " + okLine).Blank()
	}
	p.Field("شناسه", ui.Code(strconv.FormatInt(u.TelegramID, 10))).
		Line("وضعیت: " + status).
		Text("اولین بار: " + ui.Jalali(u.FirstSeenAt) + " · آخرین بار: " + ui.Relative(u.LastSeenAt, now)).
		Text("دریافت‌ها: " + ui.Int(int64(u.Downloads)))
	if u.Banned() && u.BanReason != "" {
		p.FieldText("دلیل", u.BanReason)
	}
	s := ui.Screen{Text: p.String()}
	idArg := strconv.FormatInt(id, 10)
	first := ui.Danger("🚫 مسدود", ui.D("ad", "ban", idArg))
	if u.Banned() {
		first = ui.Success("✅ آزاد کردن", ui.D("ad", "unb", idArg))
	}
	if _, ok := b.pays(); ok {
		s.Add(first, ui.Cb("💳 اشتراک", ui.D("pl", "gu", idArg))) // package C's grant flow
	} else {
		s.Add(first)
	}
	s.Add(ui.Cb("✉️ پیام به کاربر", ui.D("ad", "msg", idArg)), ui.Cb("🔄 صفر کردن دریافت‌ها", ui.D("ad", "rd", idArg)))
	s.Add(ui.Nav("ad:u")...)
	return s
}

// banConfirm asks before a ban. A person who has never used the bot can be
// banned too (the owner's decision, same as /ban); the confirm says so.
func (b *Bot) banConfirm(ctx context.Context, rawID string) ui.Screen {
	body, hint := "کاربر "+ui.Code(rawID)+" دیگر نمی‌تواند از ربات استفاده کند.", "هر وقت خواستید آزادش کنید."
	if id, ok := parseUserID(rawID); ok {
		if _, err := b.store.User(ctx, id); err != nil {
			body = "کاربر " + ui.Code(rawID) + " هنوز از ربات استفاده نکرده است. اگر مسدود شود، از اولین ورودش نمی‌تواند از ربات استفاده کند."
		}
	}
	return ui.ConfirmDanger("🚫", "مسدود کردن", body, hint, "🚫 بله، مسدود شود", ui.D("ad", "bny", rawID), ui.D("ad", "ur", rawID))
}

// ── typed inputs ───────────────────────────────────────────────────────────

// pickedID reads the user id out of a message that is either typed digits or
// the answer of a request_users button.
func pickedID(m *tg.Message, text string) (int64, bool) {
	if m != nil && m.UsersShared != nil && len(m.UsersShared.Users) > 0 {
		return m.UsersShared.Users[0].UserID, true
	}
	return parseUserID(text)
}

func (b *Bot) findUser(ctx context.Context, in InputCtx) InputResult {
	if in.Msg != nil && in.Msg.UsersShared == nil && !allDigits(in.Text) {
		return InputResult{Err: "شناسه را با عدد بنویسید؛ مثلاً " + "12345678" + "."}
	}
	if id, ok := pickedID(in.Msg, in.Text); ok {
		if _, err := b.store.User(ctx, id); err == nil {
			s := b.userPage(ctx, strconv.FormatInt(id, 10), "")
			return InputResult{Done: &s}
		}
	}
	// Not an exact user: try the digits as the start of an id.
	if ls, ok := storeAs[usersListStore](b); ok {
		if list, _, err := ls.Users(ctx, in.Text, store.UsersAll, 1, 0); err == nil && len(list) > 0 {
			s := b.usersList(ctx, "q"+in.Text, 0)
			return InputResult{Done: &s}
		}
	}
	if id, ok := pickedID(in.Msg, in.Text); ok && (in.Msg != nil && in.Msg.UsersShared != nil || len(in.Text) >= 5) {
		// Never seen by the bot: the page is a ban confirm (same as /ban).
		if _, err := b.store.User(ctx, id); err != nil {
			s := b.banConfirm(ctx, strconv.FormatInt(id, 10))
			return InputResult{Done: &s}
		}
	}
	return InputResult{Err: "کاربری با این شناسه پیدا نشد. شناسهٔ کامل را بنویسید."}
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return len(s) <= 20
}

// sendUserMessage is T13: the admin's text goes to the user as the bot.
func (b *Bot) sendUserMessage(ctx context.Context, in InputCtx) InputResult {
	id, ok := parseUserID(in.Data["id"])
	if !ok {
		return InputResult{Err: "کاربر مشخص نیست."}
	}
	if in.Text == "" {
		return InputResult{Err: "متن نمی‌تواند خالی باشد."}
	}
	back := strconv.FormatInt(id, 10)
	if _, err := b.tg.SendMessage(ctx, id, html.EscapeString(in.Text), nil); err != nil {
		var apiErr *tg.APIError
		if errors.As(err, &apiErr) && apiErr.IsBlocked() {
			_ = b.store.MarkBlocked(ctx, id)
			s := b.userPage(ctx, back, "").WithNote("کاربر ربات را بلاک کرده؛ پیام نرسید.")
			return InputResult{Done: &s}
		}
		b.noteError(err)
		s := b.userPage(ctx, back, "").WithNote("پیام ارسال نشد. کمی بعد دوباره امتحان کنید.")
		return InputResult{Done: &s}
	}
	s := b.userPage(ctx, back, "پیام فرستاده شد.")
	return InputResult{Done: &s}
}

// sendPicker sends a one-time reply keyboard with a «choose a user» button
// (request_users); the answer arrives as a message with UsersShared, which the
// input above reads. Without a Telegram that can send one, nothing is sent and
// typing the id still works.
func (b *Bot) sendPicker(ctx context.Context, chat int64, requestID int, text string) {
	os, ok := b.optSender()
	if !ok {
		return
	}
	no := false
	kb := &tg.ReplyKeyboardMarkup{
		Keyboard: [][]tg.KeyboardButton{{{
			Text:         "👤 انتخاب کاربر",
			RequestUsers: &tg.KeyboardButtonRequestUsers{RequestID: requestID, UserIsBot: &no, MaxQuantity: 1},
		}}},
		ResizeKeyboard: true, OneTimeKeyboard: true,
	}
	if _, err := os.SendMessageOpts(ctx, chat, text, tg.SendOpts{Markup: kb}); err != nil {
		b.log.Info("user picker not sent", "err", err)
	}
}
