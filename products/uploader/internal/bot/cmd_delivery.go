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
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/sendplan"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Delivery commands (Lane B). Every option here is also settable from the
// panel; both go through the same store calls and the same validation.
//
//	per code     /protect /cap /capabove /cover /delivery        (manage_codes)
//	instance     /signature /removelinks /defaults /warn          (manage_settings)
//	previews     /preview ls|send (manage_codes), add|rm (manage_settings)

func init() {
	RegisterCommand("protect", Command{Perm: admin.ManageCodes, Run: cmdProtect})
	RegisterCommand("cap", Command{Perm: admin.ManageCodes, Run: cmdCap})
	RegisterCommand("capabove", Command{Perm: admin.ManageCodes, Run: cmdCapAbove})
	RegisterCommand("cover", Command{Perm: admin.ManageCodes, Run: cmdCover})
	RegisterCommand("delivery", Command{Perm: admin.ManageCodes, Run: cmdDeliveryInfo})
	RegisterCommand("preview", Command{Perm: admin.ManageCodes, Run: cmdPreview})
	RegisterCommand("signature", Command{Perm: admin.ManageSettings, Run: cmdSignature})
	RegisterCommand("removelinks", Command{Perm: admin.ManageSettings, Run: cmdRemoveLinks})
	RegisterCommand("defaults", Command{Perm: admin.ManageSettings, Run: cmdDefaults})
	RegisterCommand("warn", Command{Perm: admin.ManageSettings, Run: cmdWarn})
}

// onOff parses "on"/"off" (and the Persian words).
func onOff(s string) (v, ok bool) {
	switch strings.ToLower(s) {
	case "on", "1", "true", "روشن":
		return true, true
	case "off", "0", "false", "خاموش":
		return false, true
	}
	return false, false
}

func yesNo(v bool) string {
	if v {
		return "روشن"
	}
	return "خاموش"
}

// ── per code ───────────────────────────────────────────────────────────────

func cmdProtect(ctx context.Context, b *Bot, c CmdContext) string {
	const usage = "استفاده: /protect «کد» on|off  (قفل فوروارد و ذخیره)"
	if len(c.Args) != 2 {
		return usage
	}
	v, ok := onOff(c.Args[1])
	if !ok {
		return usage
	}
	cd, msg := b.loadCode(ctx, c.Args[0])
	if msg != "" {
		return msg
	}
	cd.ProtectContent = v
	return b.saveShow(ctx, cd, "قفل فوروارد "+yesNo(v)+" شد.")
}

func cmdCap(ctx context.Context, b *Bot, c CmdContext) string {
	const usage = "استفاده: /cap «کد» «تعداد»  (سقف کل دریافت‌ها؛ 0 = نامحدود)"
	if len(c.Args) != 2 {
		return usage
	}
	n, err := strconv.Atoi(c.Args[1])
	if err != nil || n < 0 {
		return usage
	}
	cd, msg := b.loadCode(ctx, c.Args[0])
	if msg != "" {
		return msg
	}
	cd.Gates.MaxTotalDeliveries = n
	if n == 0 {
		return b.saveShow(ctx, cd, "سقف کل برداشته شد.")
	}
	return b.saveShow(ctx, cd, fmt.Sprintf("بعد از %d دریافت، این کد بسته می‌شود.", n))
}

func cmdCapAbove(ctx context.Context, b *Bot, c CmdContext) string {
	const usage = "استفاده: /capabove «کد» «شماره|all» on|off  (کپشن بالای رسانه؛ فقط عکس، ویدیو و گیف)"
	if len(c.Args) != 3 {
		return usage
	}
	v, ok := onOff(c.Args[2])
	if !ok || !validPos(c.Args[1]) {
		return usage
	}
	cd, msg := b.loadCode(ctx, c.Args[0])
	if msg != "" {
		return msg
	}
	n := 0
	for i := range cd.Items {
		if matchesPos(c.Args[1], i) && code.SupportsCaptionAbove(cd.Items[i].Kind) {
			cd.Items[i].CaptionAbove = v
			n++
		}
	}
	if n == 0 {
		return "تلگرام کپشن بالا را فقط برای عکس، ویدیو و گیف می‌پذیرد؛ فایلی با این مشخصات پیدا نشد."
	}
	return b.saveShow(ctx, cd, fmt.Sprintf("کپشن بالا برای %d فایل %s شد.", n, yesNo(v)))
}

func validPos(s string) bool {
	if s == "all" {
		return true
	}
	n, err := strconv.Atoi(s)
	return err == nil && n >= 1
}

func cmdCover(ctx context.Context, b *Bot, c CmdContext) string {
	const usage = "استفاده: /cover «کد» «شماره|all»  سپس عکس را بفرستید.\nبرای برداشتن: /cover «کد» «شماره|all» off"
	if len(c.Args) < 1 || len(c.Args) > 3 {
		return usage
	}
	pos := "all"
	if len(c.Args) >= 2 {
		pos = c.Args[1]
	}
	if !validPos(pos) {
		return usage
	}
	cd, msg := b.loadCode(ctx, c.Args[0])
	if msg != "" {
		return msg
	}
	if len(c.Args) == 3 {
		if v, ok := onOff(c.Args[2]); !ok || v {
			return usage
		}
		n := 0
		for i := range cd.Items {
			if matchesPos(pos, i) && cd.Items[i].Cover.IsSet() {
				cd.Items[i].Cover = code.Cover{}
				n++
			}
		}
		if n == 0 {
			return "کاوری برای برداشتن نبود."
		}
		return b.save(ctx, cd, fmt.Sprintf("کاور %d ویدیو برداشته شد.", n))
	}
	videos := 0
	for i := range cd.Items {
		if cd.Items[i].Kind == code.KindVideo && matchesPos(pos, i) {
			videos++
		}
	}
	if videos == 0 {
		return "فایلِ ویدیویی‌ای که کاور بگیرد پیدا نشد."
	}
	b.setPending(ctx, c.User, pendingState{kind: pendingCover, codeID: cd.ID, slug: cd.Slug}.With("pos", pos))
	return "عکس کاور را بفرستید (برای انصراف /cancel)."
}

func cmdDeliveryInfo(ctx context.Context, b *Bot, c CmdContext) string {
	if len(c.Args) != 1 {
		return "استفاده: /delivery «کد»"
	}
	cd, msg := b.loadCode(ctx, c.Args[0])
	if msg != "" {
		return msg
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>%s</b> — تنظیمات ارسال\n", cd.Slug)
	fmt.Fprintf(&sb, "قفل فوروارد: %s\n", yesNo(cd.ProtectContent))
	if cd.Gates.MaxTotalDeliveries > 0 {
		used := "?"
		if cs, ok := storeAs[capStore](b); ok {
			if n, err := cs.CodeDeliveries(ctx, cd.ID); err == nil {
				used = strconv.Itoa(n)
			}
		}
		fmt.Fprintf(&sb, "سقف کل: %s از %d\n", used, cd.Gates.MaxTotalDeliveries)
	} else {
		sb.WriteString("سقف کل: ندارد\n")
	}
	for i, it := range cd.Items {
		extra := ""
		if len(it.CaptionEntities) > 0 {
			extra += " · قالب‌بندی کپشن"
		}
		if it.CaptionAbove {
			extra += " · کپشن بالا"
		}
		if it.Cover.IsSet() {
			extra += " · کاور"
		}
		fmt.Fprintf(&sb, "%d. %s%s\n", i+1, it.Kind, extra)
	}
	return sb.String()
}

// ── instance settings ──────────────────────────────────────────────────────

// updateDelivery reads the settings, applies f, validates and saves.
func (b *Bot) updateDelivery(ctx context.Context, f func(*code.DeliverySettings), okText string) string {
	ss, ok := storeAs[deliverySettingsStore](b)
	if !ok {
		return msgUnknownCommand
	}
	s, err := ss.DeliverySettings(ctx)
	if err != nil {
		return msgTryLater
	}
	f(&s)
	if err := ss.SaveDeliverySettings(ctx, s); err != nil {
		if errors.Is(err, store.ErrInvalid) {
			return html.EscapeString(strings.TrimSuffix(err.Error(), ": "+store.ErrInvalid.Error()))
		}
		b.log.Error("save delivery settings", "err", err)
		return msgTryLater
	}
	b.words.Forget() // the warn notice's words live in these settings too
	return okText
}

func cmdSignature(ctx context.Context, b *Bot, c CmdContext) string {
	if len(c.Args) == 0 {
		s, ok := b.deliverySettings(ctx)
		if !ok {
			return msgTryLater
		}
		text := html.EscapeString(s.Signature)
		if text == "" {
			text = "—"
		}
		return fmt.Sprintf("امضا: %s\nمتن: %s\n\nتنظیم: /signature «متن»  ·  /signature on|off  ·  /signature clear\nجاگذاری‌ها: {code} {count} {downloads}", yesNo(s.SignatureOn), text)
	}
	if len(c.Args) == 1 {
		if v, ok := onOff(c.Args[0]); ok {
			return b.updateDelivery(ctx, func(s *code.DeliverySettings) { s.SignatureOn = v }, "امضا "+yesNo(v)+" شد.")
		}
		if c.Args[0] == "clear" {
			return b.updateDelivery(ctx, func(s *code.DeliverySettings) { s.Signature, s.SignatureOn = "", false }, "امضا پاک شد.")
		}
	}
	return b.updateDelivery(ctx, func(s *code.DeliverySettings) { s.Signature, s.SignatureOn = c.Rest, true }, "امضا ذخیره و روشن شد.")
}

func cmdRemoveLinks(ctx context.Context, b *Bot, c CmdContext) string {
	if len(c.Args) != 1 {
		s, _ := b.deliverySettings(ctx)
		return "حذف لینک از کپشن هنگام آپلود: " + yesNo(s.RemoveLinks) + "\nتنظیم: /removelinks on|off"
	}
	v, ok := onOff(c.Args[0])
	if !ok {
		return "استفاده: /removelinks on|off"
	}
	return b.updateDelivery(ctx, func(s *code.DeliverySettings) { s.RemoveLinks = v }, "حذف لینک "+yesNo(v)+" شد؛ فقط برای فایل‌هایی که از این به بعد آپلود می‌شوند.")
}

func cmdDefaults(ctx context.Context, b *Bot, c CmdContext) string {
	const usage = "استفاده: /defaults protect on|off  ·  /defaults autodel «ثانیه»"
	if len(c.Args) == 0 {
		s, ok := b.deliverySettings(ctx)
		if !ok {
			return msgTryLater
		}
		return fmt.Sprintf("پیش‌فرض کدهای تازه:\nقفل فوروارد: %s\nحذف خودکار: %d ثانیه (0 = خاموش)\n\n%s\nروی کدهای موجود اثری ندارد.", yesNo(s.DefaultProtect), s.DefaultAutoDeleteSeconds, usage)
	}
	if len(c.Args) != 2 {
		return usage
	}
	switch c.Args[0] {
	case "protect":
		v, ok := onOff(c.Args[1])
		if !ok {
			return usage
		}
		return b.updateDelivery(ctx, func(s *code.DeliverySettings) { s.DefaultProtect = v }, "پیش‌فرض قفل فوروارد "+yesNo(v)+" شد.")
	case "autodel":
		n, err := strconv.Atoi(c.Args[1])
		if err != nil || n < 0 {
			return usage
		}
		return b.updateDelivery(ctx, func(s *code.DeliverySettings) { s.DefaultAutoDeleteSeconds = n }, "پیش‌فرض حذف خودکار تنظیم شد.")
	}
	return usage
}

func cmdWarn(ctx context.Context, b *Bot, c CmdContext) string {
	const usage = "/warn on|off  ·  /warn keep on|off  ·  /warn text «متن»  ·  /warn reset\nجاگذاری‌ها: {time} {sec} {min}"
	if len(c.Args) == 0 {
		s, ok := b.deliverySettings(ctx)
		if !ok {
			return msgTryLater
		}
		text := s.WarnText
		if text == "" {
			text = code.DefaultWarnText + " (پیش‌فرض)"
		}
		return fmt.Sprintf("پیام هشدار حذف خودکار: %s\nنگه‌داشتن پیام هشدار: %s\nمتن: %s\n\n%s",
			yesNo(!s.WarnOff), yesNo(s.WarnKeep), html.EscapeString(text), usage)
	}
	switch c.Args[0] {
	case "reset":
		// Same as "text reset"; the docs say /warn reset, the first code said /warn text reset.
		if len(c.Args) == 1 {
			return b.updateDelivery(ctx, func(s *code.DeliverySettings) { s.WarnText = "" }, "متن پیش‌فرض برگشت.")
		}
	case "on", "off":
		v := c.Args[0] == "on"
		return b.updateDelivery(ctx, func(s *code.DeliverySettings) { s.WarnOff = !v }, "پیام هشدار "+yesNo(v)+" شد.")
	case "keep":
		if len(c.Args) == 2 {
			if v, ok := onOff(c.Args[1]); ok {
				return b.updateDelivery(ctx, func(s *code.DeliverySettings) { s.WarnKeep = v }, "نگه‌داشتن پیام هشدار "+yesNo(v)+" شد.")
			}
		}
	case "text":
		if len(c.Args) == 2 && c.Args[1] == "reset" {
			return b.updateDelivery(ctx, func(s *code.DeliverySettings) { s.WarnText = "" }, "متن پیش‌فرض برگشت.")
		}
		if len(c.Args) >= 2 {
			text := strings.TrimSpace(strings.TrimPrefix(c.Rest, "text"))
			return b.updateDelivery(ctx, func(s *code.DeliverySettings) { s.WarnText = text }, "متن هشدار ذخیره شد.")
		}
	}
	return "استفاده:\n" + usage
}

// ── preview chats ──────────────────────────────────────────────────────────

func cmdPreview(ctx context.Context, b *Bot, c CmdContext) string {
	const usage = "استفاده: /preview ls  ·  /preview send «کد»  ·  /preview add «chat_id» [عنوان]  ·  /preview rm «chat_id»"
	ps, ok := storeAs[previewStore](b)
	if !ok || len(c.Args) == 0 {
		if !ok {
			return msgUnknownCommand
		}
		return usage
	}
	switch c.Args[0] {
	case "ls":
		chats, err := ps.PreviewChats(ctx)
		if err != nil {
			return msgTryLater
		}
		if len(chats) == 0 {
			return "چت پیش‌نمایشی ثبت نشده. /preview add «chat_id»"
		}
		var sb strings.Builder
		for _, p := range chats {
			fmt.Fprintf(&sb, "• %d — %s\n", p.ChatID, html.EscapeString(p.Title))
		}
		return sb.String()
	case "add", "rm":
		if !c.Admin.Can(admin.ManageSettings) {
			return msgUnknownCommand
		}
		if len(c.Args) < 2 {
			return usage
		}
		chat, err := strconv.ParseInt(c.Args[1], 10, 64)
		if err != nil || chat == 0 {
			return "chat_id باید عدد باشد (برای کانال با -100 شروع می‌شود)."
		}
		if c.Args[0] == "rm" {
			if err := ps.RemovePreviewChat(ctx, chat); err != nil {
				if errors.Is(err, store.ErrNotFound) {
					return "این چت در فهرست نبود."
				}
				return msgTryLater
			}
			return "چت پیش‌نمایش حذف شد."
		}
		title := strings.Join(c.Args[2:], " ")
		if title == "" {
			if cl, ok := b.chatLooker(); ok {
				if ch, err := cl.GetChat(ctx, c.Args[1]); err == nil {
					title = ch.Title
				}
			}
		}
		if err := ps.AddPreviewChat(ctx, chat, title); err != nil {
			if errors.Is(err, store.ErrInvalid) {
				return html.EscapeString(strings.TrimSuffix(err.Error(), ": "+store.ErrInvalid.Error()))
			}
			return msgTryLater
		}
		return "چت پیش‌نمایش اضافه شد. ربات باید در آن ادمین باشد و اجازهٔ ارسال داشته باشد."
	case "send":
		if len(c.Args) != 2 {
			return usage
		}
		cd, msg := b.loadCode(ctx, c.Args[1])
		if msg != "" {
			return msg
		}
		return b.sendPreview(ctx, ps, cd)
	}
	return usage
}

func (b *Bot) sendPreview(ctx context.Context, ps previewStore, cd code.Code) string {
	if cd.FromSharedArchive() && !b.sharedArchiveEnabled(ctx) {
		return "آرشیو مشترک خاموش است؛ پیش‌نمایش کدهای آن ممکن نیست."
	}
	if allRefs(cd) {
		return "پیش‌نمایش برای فایل‌های آرشیو مشترک پشتیبانی نمی‌شود."
	}
	t, ok := b.optSender()
	if !ok {
		return msgUnknownCommand
	}
	chats, err := ps.PreviewChats(ctx)
	if err != nil {
		return msgTryLater
	}
	if len(chats) == 0 {
		return "چت پیش‌نمایشی ثبت نشده. /preview add «chat_id»"
	}
	if cd.IsEmpty() {
		return "این کد فایلی ندارد."
	}
	ids := make([]int64, len(chats))
	for i, p := range chats {
		ids[i] = p.ChatID
	}
	set, _ := b.deliverySettings(ctx)
	var sb strings.Builder
	okN := 0
	for _, r := range sendplan.Preview(ctx, t, ids, cd, set, b.fingerprint) {
		if r.Err == nil {
			okN++
			continue
		}
		fmt.Fprintf(&sb, "• %d: %s\n", r.Chat, html.EscapeString(shortError(r.Err)))
	}
	out := fmt.Sprintf("در %d از %d چت ارسال شد.", okN, len(chats))
	if sb.Len() > 0 {
		out += "\n" + sb.String()
	}
	return out
}

// shortError is an error fit to show an admin: Telegram's own description, or
// a generic word. It never contains the bot token (tg.APIError does not).
func shortError(err error) string {
	var api *tg.APIError
	if errors.As(err, &api) && api.Description != "" {
		return api.Description
	}
	return "خطا"
}
