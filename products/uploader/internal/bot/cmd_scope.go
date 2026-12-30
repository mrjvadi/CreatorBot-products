package bot

import (
	"context"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
)

// The slash-command menu (spec section 5). Everyone sees start, help and
// cancel (the default scope); each admin additionally sees the shortcuts their
// permissions allow, set for their own private chat with the SDK's scoped
// setMyCommands. Every old command still works typed; only these few are
// advertised. The menu entries are real commands of the bot, so the spec's
// inventory stays the single list.

// CommandScoper is the part of the SDK client that sets per-chat menus. The
// bot discovers it on its Telegram value; a fake without it simply sets none.
type CommandScoper interface {
	SetMyCommandsForChat(ctx context.Context, chatID int64, cmds []tg.BotCommand) error
	DeleteMyCommandsForChat(ctx context.Context, chatID int64) error
}

type defaultCommandSetter interface {
	SetMyCommands(ctx context.Context, cmds []tg.BotCommand) error
}

// DefaultCommands is the menu everybody sees.
func DefaultCommands() []tg.BotCommand {
	return []tg.BotCommand{
		{Command: "start", Description: "شروع / منوی اصلی"},
		{Command: "help", Description: "راهنما"},
		{Command: "cancel", Description: "لغو کارِ فعلی"},
	}
}

// AdminCommands is the menu one admin sees: the default three plus a
// shortcut per permission they hold.
func AdminCommands(a admin.Admin) []tg.BotCommand {
	cmds := DefaultCommands()
	if a.Can(admin.ManageCodes) {
		cmds = append(cmds,
			tg.BotCommand{Command: "newcode", Description: "➕ آپلود جدید"},
			tg.BotCommand{Command: "codes", Description: "🗂 کدها"})
	}
	if a.Can(admin.ViewStats) {
		cmds = append(cmds, tg.BotCommand{Command: "stats", Description: "📊 آمار"})
	}
	return cmds
}

// syncAdminCommands gives one admin their menu. A failure is only logged: the
// menu is a convenience, never a reason to fail the request that triggered it.
func (b *Bot) syncAdminCommands(ctx context.Context, a admin.Admin) {
	sc, ok := b.tg.(CommandScoper)
	if !ok {
		return
	}
	if err := sc.SetMyCommandsForChat(ctx, a.TelegramID, AdminCommands(a)); err != nil {
		b.log.Info("admin command menu not set", "admin", a.TelegramID, "err", err)
	}
}

// dropAdminCommands takes a removed admin's extra menu away.
func (b *Bot) dropAdminCommands(ctx context.Context, id int64) {
	sc, ok := b.tg.(CommandScoper)
	if !ok {
		return
	}
	if err := sc.DeleteMyCommandsForChat(ctx, id); err != nil {
		b.log.Info("admin command menu not removed", "admin", id, "err", err)
	}
}

// SyncCommands sets the default menu and every admin's own menu. Run calls it
// once at start-up; it can also be called by a host after a restore.
func (b *Bot) SyncCommands(ctx context.Context) {
	if d, ok := b.tg.(defaultCommandSetter); ok {
		if err := d.SetMyCommands(ctx, DefaultCommands()); err != nil {
			b.log.Info("default command menu not set", "err", err)
		}
	}
	if _, ok := b.tg.(CommandScoper); !ok {
		return
	}
	all, err := b.store.Admins(ctx)
	if err != nil {
		b.log.Warn("admins for command menus", "err", err)
		return
	}
	for _, a := range all {
		b.syncAdminCommands(ctx, a)
	}
}
