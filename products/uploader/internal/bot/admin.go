package bot

import (
	"context"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// Admin commands. Text commands rather than an inline-keyboard panel, for the
// first version: every one is a single line, testable, and does exactly one
// thing. The panel can come later on top of the same calls.
//
// Every command checks a permission first, and a user without it gets the
// same answer as a user who is not an admin at all — a command that says
// "you lack permission X" tells a stranger which commands exist.

func (b *Bot) handleCommand(ctx context.Context, m *tg.Message, text string) {
	user := m.From.ID
	chat := m.Chat.ID
	fields := strings.Fields(text)
	cmd := strings.ToLower(strings.TrimPrefix(fields[0], "/"))
	if i := strings.IndexByte(cmd, '@'); i >= 0 {
		cmd = cmd[:i] // /start@botname
	}
	args := fields[1:]
	ctx = withCmd(ctx, cmd)

	// Commands registered by the lanes (RegisterCommand) first; the switches
	// below are the core's own and never overlap with the table.
	if b.runTableCommand(ctx, m, cmd, args, text) {
		return
	}

	switch cmd {
	case "start":
		// /start <code> is how a deep link arrives.
		if len(args) == 1 {
			if _, invited := b.invitationOf(ctx, args[0]); invited {
				b.openHome(ctx, chat, user)
				return
			}
			b.redeem(ctx, chat, user, args[0], 0)
			return
		}
		// Only reached with extra words ("/start" alone is openShortcut's):
		// the same home as the shell shows.
		b.openHome(ctx, chat, user)
		return
	case "help":
		// "/help x": the same help as the shell shows (S02 for an admin, S30b else).
		if a, err := b.store.Admin(ctx, user); err == nil {
			b.Render(ctx, chat, 0, adminHelp(a))
		} else {
			b.sayHelp(ctx, chat, 0)
		}
		return
	case "cancel":
		// An admin's upload in progress: /cancel is the «↩️ لغو» button (with
		// files in a new upload it asks, then deletes the draft).
		if st, ok := b.pendingFor(ctx, user); ok && st.kind == pendingAttach && st.codeID != "" {
			if a, err := b.store.Admin(ctx, user); err == nil {
				b.uploadCancel(store.WithActor(ctx, user, "/cancel"), CallbackCtx{Chat: chat, User: user, Admin: a, IsAdmin: true}, "")
				return
			}
		}
		b.clearPending(ctx, user)
		b.sayKey(ctx, chat, 0, "text.cancelled", nil)
		return
	}

	// Everything below is for admins.
	a, err := b.store.Admin(ctx, user)
	if err != nil {
		b.sayKey(ctx, chat, 0, "text.unknown_command", nil)
		return
	}
	ctx = store.WithActor(ctx, user, "/"+cmd)
	need := permissionFor(cmd)
	if need == "" {
		b.reply(ctx, chat, 0, msgUnknownCommand, nil)
		return
	}
	if !a.Can(need) {
		b.reply(ctx, chat, 0, msgUnknownCommand, nil)
		return
	}

	var out string
	switch cmd {
	case "newcode":
		out = b.cmdNewCode(ctx, user, args)
	case "attach":
		out = b.cmdAttach(ctx, user, args)
	case "done":
		b.clearPending(ctx, user)
		out = msgAttachDone
	case "lock":
		out = b.cmdLock(ctx, args)
	case "unlock":
		out = b.cmdUnlock(ctx, args)
	case "setlock":
		out = b.cmdSetLock(ctx, args)
	case "password":
		out = b.cmdPassword(ctx, args)
	case "limit":
		out = b.cmdLimit(ctx, args)
	case "expire":
		out = b.cmdExpire(ctx, args)
	case "autodel":
		out = b.cmdAutoDelete(ctx, args)
	case "enable", "disable":
		out = b.cmdEnable(ctx, args, cmd == "enable")
	case "delete":
		out = b.cmdDelete(ctx, chat, args)
	case "info":
		out = b.cmdInfo(ctx, args)
	case "welcome":
		out = b.cmdWelcome(ctx, chat, strings.TrimSpace(strings.TrimPrefix(text, fields[0])))
	case "offer":
		out = b.cmdOffer(ctx, args)
	case "slots":
		out = b.cmdSlots()
	case "admin":
		out = b.cmdAdmin(ctx, a, args)
	case "admins":
		out = b.cmdAdmins(ctx)
	case "panel":
		out = b.cmdPanel()
	case "broadcast":
		out = b.cmdBroadcast(ctx, user, strings.TrimSpace(strings.TrimPrefix(text, fields[0])))
	case "stats":
		out = b.cmdStats(ctx)
	case "ban":
		out = b.cmdBan(ctx, user, args)
	case "unban":
		out = b.cmdUnban(ctx, args)
	case "msg":
		out = b.cmdMsg(ctx, args)
	case "pause", "resume":
		out = b.cmdPause(ctx, cmd == "pause")
	default:
		out = msgUnknownCommand
	}
	if out == "" {
		return // the command replied itself
	}
	b.reply(ctx, chat, 0, out, nil)
}

// permissionFor maps a command to the permission it needs. A command absent
// here is unknown, and unknown looks the same as forbidden.
func permissionFor(cmd string) admin.Permission {
	switch cmd {
	case "newcode", "attach", "done", "lock", "unlock", "password", "limit",
		"expire", "autodel", "enable", "disable", "delete", "info":
		return admin.ManageCodes
	case "setlock", "welcome", "offer", "slots":
		return admin.ManageSettings
	case "admin", "admins":
		return admin.ManageAdmins
	case "panel", "stats":
		// Any admin may open the panel; what they can do there is decided
		// there, from the same table.
		return admin.ViewStats
	case "broadcast":
		return admin.Broadcast
	case "ban", "unban", "msg":
		return admin.ManageUsers
	case "pause", "resume":
		return admin.ManageSettings
	}
	return ""
}

const (
	msgWelcome        = texts.DefaultWelcome
	msgHelp           = texts.DefaultHelp
	msgCancelled      = "لغو شد."
	msgUnknownCommand = "این دستور را نمی‌شناسم."
	msgAttachDone     = "تمام شد."
	msgPanel          = "پنل وب ربات (با همین حساب تلگرام وارد شوید):"
	msgBanned         = texts.DefaultBanned
	msgUsageBan       = "استفاده: /ban «شناسه» [دلیل]"
	msgUsageUnban     = "استفاده: /unban «شناسه»"
	msgUsageMsg       = "استفاده: /msg «شناسه» «متن»"
	msgPaused         = texts.DefaultPaused
	msgNoPanel        = "آدرس پنل وب در تنظیمات این ربات ثبت نشده، برای همین لینک مستقیم ندارم. از پنل پلتفرم وارد شوید: «ربات‌های من» ← این ربات ← «پنل مدیریت ربات»."
)
