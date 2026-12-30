package bot

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Package B (UX redesign): codes, files, new upload, folders, library locks
// and the admins' side of the users' upload queue. This file holds what those
// screens share. Spec: docs/bot-ux-spec.md sections 3.2 to 3.6 and 4.

// ── small helpers ──────────────────────────────────────────────────────────

// latinDigits turns Persian and Arabic-Indic digits into ASCII ones, so an
// admin who types «50» is understood.
func latinDigits(s string) string {
	var sb strings.Builder
	for _, r := range s {
		switch {
		case r >= '۰' && r <= '۹':
			sb.WriteRune('0' + (r - '۰'))
		case r >= '٠' && r <= '٩':
			sb.WriteRune('0' + (r - '٠'))
		case r == '٬' || r == ',' || r == '،':
			// thousands separators are dropped
		default:
			sb.WriteRune(r)
		}
	}
	return strings.TrimSpace(sb.String())
}

// parseCount reads a non-negative whole number an admin typed.
func parseCount(s string) (int, bool) {
	n, err := strconv.Atoi(latinDigits(s))
	if err != nil || n < 0 || n > 1_000_000_000 {
		return 0, false
	}
	return n, true
}

const msgNotANumber = "مقدار را با عدد بنویسید؛ مثلاً 50."

// settingCtx is a short-lived context for the few best-effort settings the
// menus keep (a search text): it carries no admin, so these writes are not
// audit entries.
func settingCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 5*time.Second)
}

func (b *Bot) rememberText(key string, user int64, v string) {
	ctx, cancel := settingCtx()
	defer cancel()
	if err := b.store.SetSetting(ctx, "ux."+key+"."+strconv.FormatInt(user, 10), v); err != nil {
		b.log.Warn("remember text", "key", key, "err", err)
	}
}

func (b *Bot) recallText(key string, user int64) string {
	ctx, cancel := settingCtx()
	defer cancel()
	v, _ := b.store.Setting(ctx, "ux."+key+"."+strconv.FormatInt(user, 10))
	return v
}

// openRoute runs another package's callback route as if its button had been
// pressed, for a slash shortcut (no message to answer). editMsg 0 sends a new
// message. It reports false when nothing is registered under that prefix, and
// the caller then falls back to its older answer.
func (b *Bot) openRoute(ctx context.Context, chat, user, editMsg int64, data string) bool {
	i := strings.IndexByte(data, ':')
	if i <= 0 {
		return false
	}
	cb, ok := callbackRoutes[data[:i+1]]
	if !ok {
		return false
	}
	cc := CallbackCtx{
		Query:     &tg.CallbackQuery{From: tg.User{ID: user}, Data: data, Message: &tg.Message{MessageID: editMsg, Chat: tg.Chat{ID: chat}}},
		Chat:      chat,
		MessageID: editMsg,
		User:      user,
		Arg:       data[i+1:],
	}
	if a, err := b.store.Admin(ctx, user); err == nil {
		cc.Admin, cc.IsAdmin = a, true
	}
	if cb.Perm != "" && (!cc.IsAdmin || !cc.Admin.Can(cb.Perm)) {
		return false
	}
	cb.Run(ctx, b, cc)
	return true
}

// noteScreen is a short page with a message and the way on: an error, a
// result. rows come before the home row.
func noteScreen(icon, title, line string, rows ...[]ui.Btn) ui.Screen {
	p := ui.NewPage(icon, title).Blank().Line(line)
	s := p.Screen(rows...)
	s.Add(ui.Nav("")...)
	return s
}

// codeGone is E11: the code was deleted while the admin looked at its page.
func codeGone() ui.Screen {
	return noteScreen("⚠️", "کد پیدا نشد", "این کد دیگر وجود ندارد؛ شاید حذف شده.",
		[]ui.Btn{ui.Cb("🗂 کدها", "c:l:all:0")})
}

// expiredScreen is E16: an old confirmation.
func expiredScreen() ui.Screen {
	return noteScreen("⚠️", "درخواست منقضی شد", "این درخواست منقضی شده. از اول شروع کنید.")
}

// unavailableScreen is for a store that lacks a capability (a fake in tests).
func unavailableScreen() ui.Screen {
	return noteScreen("⚠️", "در دسترس نیست", "این امکان الان در دسترس نیست.")
}

// internalErr is E15 for a screen: something went wrong that is not the
// admin's doing.
func internalErr(retry string) ui.Screen {
	return noteScreen("⚠️", "مشکلی پیش آمد", "کاری انجام نشد. کمی بعد دوباره امتحان کنید.",
		[]ui.Btn{ui.Cb("🔄 دوباره امتحان", retry)})
}

// loadCodeByID reads a code for a button. ok is false when it is gone.
func (b *Bot) loadCodeByID(ctx context.Context, id string) (code.Code, bool) {
	if !ui.ValidArg(id) {
		return code.Code{}, false
	}
	c, err := b.store.Code(ctx, code.ID(id))
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			b.log.Warn("read code", "id", id, "err", err)
		}
		return code.Code{}, false
	}
	return c, true
}

// isUntitled reports whether a code still has the title it was born with (its
// own slug).
func isUntitled(c code.Code) bool { return c.Title == "" || c.Title == string(c.Slug) }

// titleOrNone is the code's title for a line of text.
func titleOrNone(c code.Code) string {
	if isUntitled(c) {
		return "ندارد"
	}
	return c.Title
}

// shareURL is the t.me link that opens the "forward to a chat" sheet.
func shareURL(link string) string { return "https://t.me/share/url?url=" + url.QueryEscape(link) }

// kindName is a file kind in Persian.
func kindName(k code.Kind) string {
	switch k {
	case code.KindPhoto:
		return "عکس"
	case code.KindVideo:
		return "ویدیو"
	case code.KindDocument:
		return "سند"
	case code.KindAudio:
		return "آهنگ"
	case code.KindVoice:
		return "پیام صوتی"
	case code.KindAnimation:
		return "گیف"
	case code.KindVideoNote:
		return "ویدیوی گرد"
	case code.KindSticker:
		return "استیکر"
	case code.KindLink:
		return "لینک"
	}
	return "فایل"
}

// kindIcon is the small picture that leads a file line.
func kindIcon(k code.Kind) string {
	switch k {
	case code.KindPhoto:
		return "🖼"
	case code.KindVideo:
		return "🎬"
	case code.KindDocument:
		return "📄"
	case code.KindAudio:
		return "🎵"
	case code.KindVoice:
		return "🎤"
	case code.KindAnimation:
		return "🎞"
	case code.KindVideoNote:
		return "⏺"
	case code.KindSticker:
		return "🙂"
	case code.KindLink:
		return "🔗"
	}
	return "📄"
}

// shorten cuts s to at most n characters, with an ellipsis.
func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// countFa writes a count with its noun: «3 فایل».
func countFa(n int, noun string) string { return ui.Int(int64(n)) + " " + noun }

// stateDot is the status line of a code.
func stateLine(c code.Code, now time.Time) string {
	switch {
	case !c.Enabled:
		return ui.Status(ui.DotStopped, "غیرفعال")
	case c.IsExpired(now):
		return ui.Status(ui.DotStopped, "منقضی")
	}
	return ui.Status(ui.DotActive, "فعال")
}

// pickAdmin re-checks, inside a handler, that the admin still holds perm.
func hasPerm(c CallbackCtx, p admin.Permission) bool { return c.IsAdmin && c.Admin.Can(p) }

// fmtWait is a countdown or age for a line: «3 روز دیگر».
func (b *Bot) rel(t time.Time) string { return ui.Relative(t, b.now()) }

func errText(err error) string { return fmt.Sprint(err) }

// cancelledScreen is what an old «انصراف» button answers: nothing changed.
func cancelledScreen() ui.Screen {
	return noteScreen("✅", "انصراف داده شد", "چیزی تغییر نکرد.")
}

// saveShow saves a code changed by a slash command and answers with the result
// and a button to the code's page (spec section 5: every shortcut's answer
// carries one). When it cannot tell whom to answer it returns the text, and the
// command replies as before.
func (b *Bot) saveShow(ctx context.Context, c code.Code, okText string) string {
	out := b.save(ctx, c, okText)
	if out != okText {
		return out // a refusal: plain words
	}
	return b.withPageButton(ctx, c, out)
}

// withPageButton sends text with «🗂 صفحهٔ کد» under it; "" means it did.
func (b *Bot) withPageButton(ctx context.Context, c code.Code, text string) string {
	user, ok := store.ActorID(ctx)
	if !ok {
		return text
	}
	s := ui.Screen{Text: text}
	s.Add(ui.Cb("🗂 صفحهٔ کد", ui.D("c", "o", string(c.ID))))
	b.Render(ctx, user, 0, s)
	return ""
}
