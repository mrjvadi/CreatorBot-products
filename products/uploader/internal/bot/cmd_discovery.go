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
	"github.com/mrjvadi/products/uploader/internal/bulk"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// Lane D's admin commands. Each does what the panel page does, through the same
// store methods and the same validation (internal/texts, internal/bulk).
//
//	/text [key [value] | reset key]   edit the bot's texts, menu and switches
//	/bulk protect on|off              forward lock on every code
//	/bulk autodel <seconds>|off      auto-delete on every code
//	/bulk delete-all                  delete every code
//	/resetdl <user> [code]            give one person their downloads back
//	/resetdl all                      give everybody their downloads back
//	/reports [all]                    reports from users
//	/audit [n]                        the audit log
//
// Anything destructive in bulk asks for a typed phrase that carries the number
// of rows it will touch.

const (
	msgBulkUsage = "<b>ابزارهای انبوه</b>\n/bulk protect on|off\n/bulk autodel &lt;ثانیه&gt;|off\n/bulk delete-all\n/resetdl all"
	msgBulkAsk   = "این کار روی <b>%d</b> مورد اعمال می‌شود: %s\nبرای تأیید دقیقاً این عبارت را بفرستید (برای لغو /cancel):\n<code>%s</code>"
	msgBulkNo    = "عبارت تأیید درست نبود؛ چیزی انجام نشد. همان عبارتِ بالا را دقیقاً بفرستید، یا /cancel برای لغو. (اگر تعداد موردها عوض شده، /cancel بزنید و دوباره شروع کنید.)"
	msgBulkDone  = "انجام شد: %d مورد."
)

const legacyBulkPendingName = "bulk_confirm"

var (
	pendingBulkLegacy = RegisterPending(legacyBulkPendingName, bulkPending)
	pendingBulk       = RegisterPending("bulk_confirm_seconds", bulkPending)
)

func init() {
	RegisterCommand("text", Command{Perm: admin.ManageSettings, Run: cmdText})
	RegisterCommand("bulk", Command{Perm: admin.ManageCodes, Run: cmdBulk})
	RegisterCommand("resetdl", Command{Perm: admin.ManageUsers, Run: cmdResetDL})
	RegisterCommand("reports", Command{Perm: admin.ManageCodes, Run: cmdReports})
	RegisterCommand("audit", Command{Perm: admin.ManageAdmins, Run: cmdAudit})
}

// ── /text ──────────────────────────────────────────────────────────────────

func cmdText(ctx context.Context, b *Bot, c CmdContext) string {
	ds, ok := b.disc()
	if !ok {
		return msgTryLater
	}
	if len(c.Args) == 0 {
		b.openTexts(ctx, c.Chat) // no arguments: the editor, not a list of keys
		return ""
	}
	if c.Args[0] == "reset" {
		if len(c.Args) != 2 {
			return "/text reset &lt;کلید&gt;"
		}
		if _, known := texts.Lookup(c.Args[1]); !known {
			return "این کلید وجود ندارد."
		}
		if err := ds.DeleteSettings(ctx, []string{c.Args[1]}); err != nil {
			return msgTryLater
		}
		b.words.Forget()
		return "به پیش‌فرض برگشت."
	}
	key := c.Args[0]
	it, known := texts.Lookup(key)
	if !known {
		return "این کلید وجود ندارد."
	}
	rest := strings.TrimSpace(strings.TrimPrefix(c.Rest, key))
	if rest == "" {
		cur := b.settingsMap(ctx, []string{key})[key]
		if cur == "" {
			cur = "(پیش‌فرض)"
		}
		if b.panelOwned(ctx, key) {
			cur = "(از پنل وب تنظیم شده)"
		}
		return fmt.Sprintf("<code>%s</code>\nفعلی: %s\nپیش‌فرض: %s", key, html.EscapeString(cur), html.EscapeString(it.Default))
	}
	out, err := texts.ValidateChange(map[string]string{key: rest}, func(k string) string { return b.settingsMap(ctx, []string{k})[k] })
	if err != nil {
		return "نشد: " + html.EscapeString(textError(err))
	}
	if err := ds.SetSettings(ctx, out); err != nil {
		return msgTryLater
	}
	b.words.Forget()
	return "ذخیره شد."
}

func textError(err error) string {
	switch {
	case errors.Is(err, texts.ErrEmpty):
		return "متن خالی است؛ برای برگشت به پیش‌فرض از reset استفاده کنید"
	case errors.Is(err, texts.ErrTooLong):
		return "متن بلند است"
	case errors.Is(err, texts.ErrLabel):
		return "برچسب دکمه یک خط 1 تا 32 نویسه است و با / شروع نمی‌شود"
	case errors.Is(err, texts.ErrToggle):
		return "on یا off بنویسید"
	case errors.Is(err, texts.ErrNumber):
		return "یک عدد صحیح در بازهٔ مجاز بنویسید"
	case errors.Is(err, texts.ErrLines):
		return "هر خط باید «برچسب|https://لینک» باشد (حداکثر 8 خط)"
	case errors.Is(err, texts.ErrDuplicate):
		return "دو دکمه نمی‌توانند برچسب یکسان داشته باشند"
	}
	return "مقدار معتبر نیست"
}

// ── bulk ───────────────────────────────────────────────────────────────────

func cmdBulk(ctx context.Context, b *Bot, c CmdContext) string {
	if len(c.Args) == 0 {
		return msgBulkUsage
	}
	switch strings.ToLower(c.Args[0]) {
	case "protect":
		if len(c.Args) != 2 {
			return msgBulkUsage
		}
		switch strings.ToLower(c.Args[1]) {
		case "on":
			return b.startBulk(ctx, c, bulk.Protect, 1, "قفل فوروارد روشن")
		case "off":
			return b.startBulk(ctx, c, bulk.Protect, 0, "قفل فوروارد خاموش")
		}
	case "autodel":
		if len(c.Args) != 2 {
			return msgBulkUsage
		}
		if strings.EqualFold(c.Args[1], "off") {
			return b.startBulk(ctx, c, bulk.AutoDelete, 0, "حذف خودکار خاموش")
		}
		n, err := strconv.Atoi(c.Args[1])
		if err != nil || n < 1 || n > code.MaxAutoDeleteSeconds {
			return "ثانیه باید بین 1 و 172800 باشد."
		}
		return b.startBulk(ctx, c, bulk.AutoDelete, n, fmt.Sprintf("حذف خودکار بعد از %d ثانیه", n))
	case "delete-all":
		return b.startBulk(ctx, c, bulk.DeleteAll, 0, "حذف همهٔ کدها برای همیشه")
	}
	return msgBulkUsage
}

func (b *Bot) bulkCount(ctx context.Context, ds discStore, a bulk.Action) (int, error) {
	if a == bulk.ResetDownload {
		return ds.CountedDeliveries(ctx)
	}
	return ds.CountCodes(ctx)
}

func (b *Bot) startBulk(ctx context.Context, c CmdContext, a bulk.Action, arg int, what string) string {
	ds, ok := b.disc()
	if !ok {
		return msgTryLater
	}
	n, err := b.bulkCount(ctx, ds, a)
	if err != nil {
		return msgTryLater
	}
	if n == 0 {
		return "چیزی برای تغییر نیست."
	}
	b.setPending(ctx, c.User, pendingState{kind: pendingBulk}.With("action", string(a)).With("arg", strconv.Itoa(arg)))
	return fmt.Sprintf(msgBulkAsk, n, html.EscapeString(what), html.EscapeString(bulk.Phrase(a, n)))
}

func bulkPending(ctx context.Context, b *Bot, m *tg.Message, st pendingState) bool {
	text := strings.TrimSpace(m.Text)
	if text == "" {
		return false
	}
	chat := m.Chat.ID
	actStr, _ := st.Get("action")
	argStr, _ := st.Get("arg")
	a, arg := bulk.Action(actStr), 0
	arg, _ = strconv.Atoi(argStr)
	if a == bulk.AutoDelete && pendingKindName(st.kind) == legacyBulkPendingName {
		arg *= 60
	}
	// The permission is checked again: the admin may have lost it meanwhile.
	need := admin.ManageCodes
	if a == bulk.ResetDownload {
		need = admin.ManageUsers
	}
	ad, err := b.store.Admin(ctx, m.From.ID)
	if err != nil || !ad.Can(need) {
		b.clearPending(ctx, m.From.ID)
		b.reply(ctx, chat, 0, msgUnknownCommand, nil)
		return true
	}
	ds, ok := b.disc()
	if !ok {
		b.clearPending(ctx, m.From.ID)
		b.reply(ctx, chat, 0, msgTryLater, nil)
		return true
	}
	ctx = store.WithActor(ctx, m.From.ID, "bulk confirm")
	n, err := ds.RunBulk(ctx, m.From.ID, a, arg, text)
	if errors.Is(err, store.ErrNotConfirmed) {
		// A typo must not lose the question: the pending state stays, so the
		// next message is read as another try, not as a code to redeem.
		b.reply(ctx, chat, 0, msgBulkNo, nil)
		return true
	}
	b.clearPending(ctx, m.From.ID)
	switch {
	case err != nil:
		b.log.Warn("bulk", "action", a, "err", err)
		b.reply(ctx, chat, 0, msgTryLater, nil)
	default:
		b.reply(ctx, chat, 0, fmt.Sprintf(msgBulkDone, n), nil)
	}
	return true
}

// ── /resetdl ───────────────────────────────────────────────────────────────

func cmdResetDL(ctx context.Context, b *Bot, c CmdContext) string {
	ds, ok := b.disc()
	if !ok {
		return msgTryLater
	}
	if len(c.Args) == 0 || len(c.Args) > 2 {
		return "/resetdl &lt;شناسه کاربر&gt; [کد]\n/resetdl all"
	}
	if strings.EqualFold(c.Args[0], "all") && len(c.Args) == 1 {
		return b.startBulk(ctx, c, bulk.ResetDownload, 0, "دریافت‌های همهٔ کاربران صفر شود")
	}
	id, err := strconv.ParseInt(c.Args[0], 10, 64)
	if err != nil || id <= 0 {
		return "شناسهٔ کاربر عدد است."
	}
	slug := ""
	if len(c.Args) == 2 {
		s, err := code.ParseSlug(c.Args[1])
		if err != nil {
			return msgBadCode
		}
		slug = string(s)
	}
	n, err := ds.ResetUserDownloads(ctx, c.User, id, slug)
	if err != nil {
		return msgTryLater
	}
	return fmt.Sprintf("دریافت‌های این کاربر صفر شد (%d مورد).", n)
}

// ── /reports and /audit ────────────────────────────────────────────────────

func cmdReports(ctx context.Context, b *Bot, c CmdContext) string {
	ds, ok := b.disc()
	if !ok {
		return msgTryLater
	}
	all := len(c.Args) == 1 && c.Args[0] == "all"
	rs, err := ds.Reports(ctx, !all, 20)
	if err != nil {
		return msgTryLater
	}
	if len(rs) == 0 {
		return "گزارشی نیست."
	}
	var sb strings.Builder
	for _, r := range rs {
		state := "باز"
		if !r.Open() {
			state = r.Action
		}
		fmt.Fprintf(&sb, "#%d <code>%s</code> از <code>%d</code> — %s\n", r.ID, html.EscapeString(r.CodeSlug), r.Reporter, state)
	}
	return sb.String()
}

func cmdAudit(ctx context.Context, b *Bot, c CmdContext) string {
	ds, ok := b.disc()
	if !ok {
		return msgTryLater
	}
	n := 15
	if len(c.Args) == 1 {
		if v, err := strconv.Atoi(c.Args[0]); err == nil && v > 0 && v <= 50 {
			n = v
		}
	}
	rows, err := ds.AuditLog(ctx, n, 0)
	if err != nil {
		return msgTryLater
	}
	if len(rows) == 0 {
		return "هنوز چیزی ثبت نشده."
	}
	var sb strings.Builder
	for _, a := range rows {
		fmt.Fprintf(&sb, "%s <code>%d</code> %s %s\n", a.At.Format("01-02 15:04"), a.Actor, html.EscapeString(a.Action), html.EscapeString(a.Target))
	}
	return sb.String()
}
