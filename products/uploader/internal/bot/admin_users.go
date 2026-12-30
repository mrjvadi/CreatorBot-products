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
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Admin-management and user commands, split from admin.go (UX redesign step 0).

// ── admins ─────────────────────────────────────────────────────────────────

func (b *Bot) cmdAdmin(ctx context.Context, granter admin.Admin, args []string) string {
	if len(args) < 2 {
		return "استفاده: /admin add «telegram_id» [codes settings admins users broadcast stats]  یا  /admin del «telegram_id»"
	}
	id, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil || id == 0 {
		return "telegram_id باید عدد باشد."
	}
	switch args[0] {
	case "add":
		perms := admin.Perms{ViewStats: true}
		for _, p := range args[2:] {
			switch p {
			case "codes":
				perms.ManageCodes = true
			case "settings":
				perms.ManageSettings = true
			case "admins":
				perms.ManageAdmins = true
			case "broadcast":
				perms.Broadcast = true
			case "users":
				perms.ManageUsers = true
			case "stats":
				perms.ViewStats = true
			default:
				return "مجوز ناشناخته: " + p
			}
		}
		if !admin.MayGrant(granter, perms) {
			return "نمی‌توانید مجوزی بدهید که خودتان ندارید."
		}
		if err := b.store.SaveAdmin(ctx, admin.Admin{TelegramID: id, Perms: perms}, granter.TelegramID); err != nil {
			return msgTryLater
		}
		b.syncAdminCommands(ctx, admin.Admin{TelegramID: id, Perms: perms}) // their own command menu
		return "ادمین اضافه شد."
	case "del":
		if err := b.store.RemoveAdmin(ctx, id); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return "چنین ادمینی نیست (مالک را نمی‌شود حذف کرد)."
			}
			return msgTryLater
		}
		b.dropAdminCommands(ctx, id)
		return "ادمین حذف شد."
	}
	return "استفاده: /admin add ... یا /admin del ..."
}

func (b *Bot) cmdAdmins(ctx context.Context) string {
	all, err := b.store.Admins(ctx)
	if err != nil {
		return msgTryLater
	}
	var sb strings.Builder
	for _, a := range all {
		role := "ادمین"
		if a.IsOwner {
			role = "مالک"
		}
		fmt.Fprintf(&sb, "• %d — %s\n", a.TelegramID, role)
	}
	return sb.String()
}

// ── users ──────────────────────────────────────────────────────────────────

func parseUserID(s string) (int64, bool) {
	id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return id, err == nil && id != 0
}

func (b *Bot) cmdBan(ctx context.Context, by int64, args []string) string {
	if len(args) < 1 {
		return msgUsageBan
	}
	id, ok := parseUserID(args[0])
	if !ok {
		return msgUsageBan
	}
	_, seen := b.store.User(ctx, id)
	if err := b.store.BanUser(ctx, id, by, strings.Join(args[1:], " ")); err != nil {
		if errors.Is(err, store.ErrInvalid) {
			return "این شخص ادمین است؛ اول او را از ادمینی حذف کنید."
		}
		return "انجام نشد."
	}
	b.clearPending(ctx, id)
	if seen != nil { // never opened the bot: banned ahead, same as the button
		return fmt.Sprintf("کاربر %d مسدود شد؛ هنوز از ربات استفاده نکرده بود.", id)
	}
	return fmt.Sprintf("کاربر %d مسدود شد.", id)
}

func (b *Bot) cmdUnban(ctx context.Context, args []string) string {
	if len(args) != 1 {
		return msgUsageUnban
	}
	id, ok := parseUserID(args[0])
	if !ok {
		return msgUsageUnban
	}
	if err := b.store.UnbanUser(ctx, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return "این کاربر مسدود نبود."
		}
		return "انجام نشد."
	}
	return fmt.Sprintf("کاربر %d آزاد شد.", id)
}

// cmdMsg sends one message to one user, as the bot.
func (b *Bot) cmdMsg(ctx context.Context, args []string) string {
	if len(args) < 2 {
		return msgUsageMsg
	}
	id, ok := parseUserID(args[0])
	if !ok {
		return msgUsageMsg
	}
	if _, err := b.tg.SendMessage(ctx, id, html.EscapeString(strings.Join(args[1:], " ")), nil); err != nil {
		var apiErr *tg.APIError
		if errors.As(err, &apiErr) && apiErr.IsBlocked() {
			_ = b.store.MarkBlocked(ctx, id)
			return "این کاربر ربات را مسدود کرده؛ پیام نمی‌رسد."
		}
		b.noteError(err)
		return "ارسال نشد: " + err.Error()
	}
	return "فرستاده شد."
}
