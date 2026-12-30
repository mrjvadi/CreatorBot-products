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

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/gate"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Code commands, split from admin.go (UX redesign step 0): a pure move.

// ── codes ──────────────────────────────────────────────────────────────────

func (b *Bot) loadCode(ctx context.Context, raw string) (code.Code, string) {
	slug, err := code.ParseSlug(raw)
	if err != nil {
		return code.Code{}, msgBadCode
	}
	c, err := b.store.CodeBySlug(ctx, slug)
	if errors.Is(err, store.ErrNotFound) {
		return code.Code{}, msgNoSuchCode
	}
	if err != nil {
		return code.Code{}, msgTryLater
	}
	return c, ""
}

func (b *Bot) save(ctx context.Context, c code.Code, okText string) string {
	if err := b.store.SaveCode(ctx, c); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return "این کد قبلاً وجود دارد."
		}
		if errors.Is(err, store.ErrNotFound) {
			return "پوشه یا ارجاعی که دادید وجود ندارد."
		}
		b.log.Error("save code", "slug", c.Slug, "err", err)
		return msgTryLater
	}
	return okText
}

func (b *Bot) cmdNewCode(ctx context.Context, user int64, args []string) string {
	return b.newCode(ctx, user, args)
}

func (b *Bot) cmdAttach(ctx context.Context, user int64, args []string) string {
	if len(args) != 1 {
		b.Render(ctx, user, 0, b.codeListScreen(ctx, user, "all", 0))
		return ""
	}
	c, msg := b.loadCode(ctx, args[0])
	if msg != "" {
		return msg
	}
	b.startAddFiles(ctx, user, user, 0, c, "افزودن فایل")
	return ""
}

// attach adds a media message to the code being built. Reached from the
// message handler, not a command: the admin just sends the file. In a new
// upload the code does not exist before its first file: this makes it.
func (b *Bot) attach(ctx context.Context, chatID, user int64, st pendingState, kind string, ref tg.FileRef, caption string, m *tg.Message) {
	b.attachItem(ctx, chatID, user, st, m, func(ctx context.Context) (code.Item, string) {
		return b.itemFor(ctx, m, kind, ref, caption), ""
	})
}

// attachLink adds a link item: an admin pasted an https address while adding
// items. A bad address is answered, and the conversation stays open.
func (b *Bot) attachLink(ctx context.Context, chatID, user int64, st pendingState, m *tg.Message, rawURL string) {
	b.attachItem(ctx, chatID, user, st, m, func(context.Context) (code.Item, string) {
		it, err := code.NewLinkItem(rawURL, "", "")
		if err != nil {
			return code.Item{}, err.Error()
		}
		return it, ""
	})
}

// attachItem is the common part of attach and attachLink: re-check the admin,
// find (or draft) the code, build the item, store it. build returns a reply
// instead of an item when the message cannot become one.
func (b *Bot) attachItem(ctx context.Context, chatID, user int64, st pendingState, m *tg.Message, build func(context.Context) (code.Item, string)) {
	var c code.Code
	// A conversation outlives the check that started it: an admin demoted
	// meanwhile must not finish it.
	if a, err := b.store.Admin(ctx, user); err != nil || !a.Can(admin.ManageCodes) {
		b.clearPending(ctx, user)
		b.reply(ctx, chatID, 0, msgUnknownCommand, nil)
		return
	}
	ctx = store.WithActor(ctx, user, "upload") // the draft and its files are the admin's changes
	item, msg := build(ctx)
	if msg != "" {
		b.reply(ctx, chatID, 0, msg, nil)
		return
	}
	if st.codeID == "" {
		draft, msg := b.newDraft(ctx, user)
		if msg != "" {
			b.reply(ctx, chatID, 0, msg, nil)
			return
		}
		c = draft
		st.codeID, st.slug = draft.ID, draft.Slug
		b.setPending(ctx, user, st) // the next file goes into the same draft, whatever happens to this one
	} else {
		var err error
		c, err = b.store.Code(ctx, st.codeID)
		if err != nil {
			b.clearPending(ctx, user)
			b.reply(ctx, chatID, 0, msgNoSuchCode, nil)
			return
		}
	}
	b.addAttached(ctx, chatID, user, st, c, item, m)
}

func (b *Bot) cmdLock(ctx context.Context, args []string) string {
	if len(args) != 2 {
		return "استفاده: /lock «کد» «chat_id»"
	}
	c, msg := b.loadCode(ctx, args[0])
	if msg != "" {
		return msg
	}
	chat, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil || chat == 0 {
		return "chat_id باید عدد باشد (برای کانال با -100 شروع می‌شود)."
	}
	for _, have := range c.Gates.RequireMembership {
		if have == chat {
			return "این کانال قبلاً روی این کد قفل است."
		}
	}
	if msg := b.lockRefusal(ctx, chat); msg != "" {
		return msg
	}
	c.Gates.RequireMembership = append(c.Gates.RequireMembership, chat)
	warn := ""
	if _, url := b.lockDisplay(ctx, chat); url == "" {
		warn = "\n⚠️ برای این کانال لینک تنظیم نشده: /setlock " + args[1] + " «لینک» «عنوان»"
	}
	return b.saveShow(ctx, c, "قفل عضویت اضافه شد."+warn)
}

func (b *Bot) cmdUnlock(ctx context.Context, args []string) string {
	if len(args) != 2 {
		return "استفاده: /unlock «کد» «chat_id»"
	}
	c, msg := b.loadCode(ctx, args[0])
	if msg != "" {
		return msg
	}
	chat, _ := strconv.ParseInt(args[1], 10, 64)
	kept := c.Gates.RequireMembership[:0:0]
	for _, have := range c.Gates.RequireMembership {
		if have != chat {
			kept = append(kept, have)
		}
	}
	c.Gates.RequireMembership = kept
	return b.saveShow(ctx, c, "قفل برداشته شد.")
}

func (b *Bot) cmdSetLock(ctx context.Context, args []string) string {
	if len(args) < 3 {
		return "استفاده: /setlock «chat_id» «لینک» «عنوان»"
	}
	chat, err := strconv.ParseInt(args[0], 10, 64)
	if err != nil || chat == 0 {
		return "chat_id باید عدد باشد."
	}
	url := args[1]
	if !strings.HasPrefix(url, "https://t.me/") && !strings.HasPrefix(url, "tg://") {
		return "لینک باید با https://t.me/ شروع شود."
	}
	title := strings.Join(args[2:], " ")
	if err := b.store.SetSetting(ctx, lockKey(chat), title+"\n"+url); err != nil {
		b.log.Error("set lock", "chat", chat, "err", err)
		return msgTryLater
	}
	return "لینک و عنوان کانال ذخیره شد."
}

func (b *Bot) cmdPassword(ctx context.Context, args []string) string {
	if len(args) != 2 {
		return "استفاده: /password «کد» «رمز»  یا  /password «کد» off"
	}
	c, msg := b.loadCode(ctx, args[0])
	if msg != "" {
		return msg
	}
	if args[1] == "off" {
		c.Gates.PasswordHash = nil
		return b.saveShow(ctx, c, "رمز برداشته شد.")
	}
	h, err := gate.HashPassword(args[1])
	if err != nil {
		return err.Error()
	}
	c.Gates.PasswordHash = h
	return b.saveShow(ctx, c, "رمز تنظیم شد. (رمز جایی ذخیره نمی‌شود؛ فقط hash آن.)")
}

func (b *Bot) cmdLimit(ctx context.Context, args []string) string {
	if len(args) != 2 {
		return "استفاده: /limit «کد» «تعداد»  (0 = نامحدود)"
	}
	c, msg := b.loadCode(ctx, args[0])
	if msg != "" {
		return msg
	}
	n, err := strconv.Atoi(args[1])
	if err != nil || n < 0 {
		return "تعداد باید عدد غیرمنفی باشد."
	}
	c.Gates.MaxDownloadsPerUser = n
	return b.saveShow(ctx, c, "محدودیت دانلود تنظیم شد.")
}

func (b *Bot) cmdExpire(ctx context.Context, args []string) string {
	if len(args) != 2 {
		return "استفاده: /expire «کد» «ساعت»  (0 = بدون انقضا)"
	}
	c, msg := b.loadCode(ctx, args[0])
	if msg != "" {
		return msg
	}
	h, err := strconv.Atoi(args[1])
	if err != nil || h < 0 {
		return "ساعت باید عدد غیرمنفی باشد."
	}
	if h == 0 {
		c.Gates.ExpiresAt = time.Time{}
	} else {
		c.Gates.ExpiresAt = b.now().Add(time.Duration(h) * time.Hour)
	}
	return b.saveShow(ctx, c, "انقضا تنظیم شد.")
}

func (b *Bot) cmdAutoDelete(ctx context.Context, args []string) string {
	if len(args) != 2 {
		return "استفاده: /autodel «کد» «ثانیه»  (0 = پاک نشود، حداکثر 172800)"
	}
	c, msg := b.loadCode(ctx, args[0])
	if msg != "" {
		return msg
	}
	m, err := strconv.Atoi(args[1])
	if err != nil || m < 0 {
		return "ثانیه باید عدد غیرمنفی باشد."
	}
	if m > code.MaxAutoDeleteSeconds {
		return "بیشتر از 48 ساعت ممکن نیست: تلگرام اجازهٔ حذف پیام‌های قدیمی‌تر را نمی‌دهد."
	}
	c.Gates.AutoDeleteAfter = time.Duration(m) * time.Second
	return b.saveShow(ctx, c, "حذف خودکار تنظیم شد.")
}

func (b *Bot) cmdEnable(ctx context.Context, args []string, on bool) string {
	if len(args) != 1 {
		return "استفاده: /enable «کد»  یا  /disable «کد»"
	}
	c, msg := b.loadCode(ctx, args[0])
	if msg != "" {
		return msg
	}
	c.Enabled = on
	if on {
		return b.saveShow(ctx, c, "کد فعال شد.")
	}
	return b.saveShow(ctx, c, "کد غیرفعال شد.")
}

// cmdDelete asks before it deletes: a code, its files and its stats are gone
// for good. The question is the code page's own (menu_code_page.go), which
// also asks for the name to be typed when the code has been received a lot.
func (b *Bot) cmdDelete(ctx context.Context, chat int64, args []string) string {
	if len(args) != 1 {
		return "استفاده: /delete «کد»"
	}
	c, msg := b.loadCode(ctx, args[0])
	if msg != "" {
		return msg
	}
	b.cmenuAskDelete(ctx, chat, 0, chat, c)
	return ""
}

func init() {
	RegisterCallback("dc:", Callback{Perm: admin.ManageCodes, Run: dcCallback})
}

// dcCallback keeps the older delete buttons (dc:y:<slug>, dc:n) working.
func dcCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	slug, yes := strings.CutPrefix(c.Arg, "y:")
	if !yes {
		b.Render(ctx, c.Chat, c.MessageID, cancelledScreen())
		return CallbackAnswer{}
	}
	cd, msg := b.loadCode(ctx, slug)
	if msg != "" {
		b.Render(ctx, c.Chat, c.MessageID, codeGone())
		return CallbackAnswer{}
	}
	return b.cmenuDelete(ctx, c.Chat, c.MessageID, c.User, cd)
}

func (b *Bot) cmdInfo(ctx context.Context, args []string) string {
	if len(args) != 1 {
		return "استفاده: /info «کد»"
	}
	c, msg := b.loadCode(ctx, args[0])
	if msg != "" {
		return msg
	}
	if user, ok := store.ActorID(ctx); ok { // the code's page is the answer (S06)
		adm, _ := b.store.Admin(ctx, user)
		b.Render(ctx, user, 0, b.codePageScreen(ctx, c, adm))
		return ""
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>%s</b> — %s\n", c.Slug, html.EscapeString(c.Title))
	fmt.Fprintf(&sb, "فایل‌ها: %d · فعال: %v\n", len(c.Items), c.Enabled)
	if len(c.Gates.RequireMembership) > 0 {
		fmt.Fprintf(&sb, "قفل عضویت: %v\n", c.Gates.RequireMembership)
	}
	if c.Gates.HasPassword() {
		sb.WriteString("رمز: دارد\n")
	}
	if c.Gates.MaxDownloadsPerUser > 0 {
		fmt.Fprintf(&sb, "سقف دانلود هر کاربر: %d\n", c.Gates.MaxDownloadsPerUser)
	}
	if !c.Gates.ExpiresAt.IsZero() {
		fmt.Fprintf(&sb, "انقضا: %s\n", c.Gates.ExpiresAt.Format("2006-01-02 15:04"))
	}
	if c.Gates.AutoDeleteAfter > 0 {
		fmt.Fprintf(&sb, "حذف خودکار: %s بعد از ارسال\n", humanWait(c.Gates.AutoDeleteAfter))
	}
	if err := c.DeliverableWith(b.fingerprint); err != nil {
		sb.WriteString("⚠️ بعضی فایل‌ها با توکن دیگری آپلود شده‌اند و قابل ارسال نیستند؛ دوباره آپلود کنید.\n")
	}
	return sb.String()
}

// newID mints a code id. Time-based with a random tail: unique enough within
// one instance, and never shown to a user.
func newID(now time.Time) string {
	return fmt.Sprintf("c%d%04d", now.UnixMilli(), now.Nanosecond()%10000)
}
