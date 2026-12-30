package bot

import (
	"context"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
)

// Package A: backup and restore (S32, T14). Spec: docs/bot-ux-spec.md 3.12.
//
//	bk:h    the page
//	bk:go   send the backup file
//	bk:rs   ask for a backup file to restore (the existing rst: buttons then
//	        preview, apply or cancel it; see cmd_storage.go)

func init() {
	RegisterCallback("bk:", Callback{Perm: admin.ManageSettings, Run: bkCallback})
	RegisterShortcut("backup", Shortcut{Perm: admin.ManageSettings, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen {
		return b.backupScreen()
	}})
	// /restore with no argument goes straight to its prompt: the page's own
	// «بازیابی از فایل» button would be a second tap for the same thing.
	RegisterShortcut("restore", Shortcut{Perm: admin.ManageSettings, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen {
		if s, ok := b.startRestore(ctx, c.User, false, "bk:h"); ok {
			return s
		}
		return b.backupScreen().WithNote(msgNoFiles)
	}})
}

func (b *Bot) backupScreen() ui.Screen {
	p := ui.NewPage("💾", "پشتیبان").Blank().
		Text("یک فایل json از کدها، تنظیمات، پلن‌ها و ادمین‌ها. کلیدهای درگاه در آن نیست.").
		Hint("پشتیبان را جایی امن نگه دارید.")
	s := ui.Screen{Text: p.String()}
	s.Add(ui.Primary("💾 گرفتن پشتیبان", "bk:go"), ui.Cb("📥 بازیابی از فایل", "bk:rs"))
	s.Add(ui.Nav("a:h")...)
	return s
}

func bkCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	switch c.Arg {
	case "h":
		b.Render(ctx, c.Chat, c.MessageID, b.backupScreen())
	case "go":
		if msg := b.sendBackup(ctx, c.Chat, c.User); msg != "" {
			b.Render(ctx, c.Chat, c.MessageID, b.backupScreen().WithNote(msg))
			return CallbackAnswer{}
		}
		return CallbackAnswer{Text: "💾 فایل پشتیبان فرستاده شد."}
	case "rs":
		s, ok := b.startRestore(ctx, c.User, false, "bk:h")
		if !ok {
			b.Render(ctx, c.Chat, c.MessageID, b.backupScreen().WithNote(msgNoFiles))
			return CallbackAnswer{}
		}
		b.Render(ctx, c.Chat, c.MessageID, s)
	}
	return CallbackAnswer{}
}
