package bot

import (
	"context"
	"fmt"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/guardian/internal/admin"
	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/kit/features"
	kitlang "github.com/mrjvadi/products/kit/lang"
)

// commandsEvery is how often the command menu is matched to the switches.
const commandsEvery = time.Minute

// profile is what Telegram shows about the bot before /start.
var profile = kitlang.Profile{Description: "profile.description", Short: "profile.short"}

// watchCommands publishes the menu and again whenever a switch or a language
// that changes it does.
func (b *Bot) watchCommands(ctx context.Context) {
	published := ""
	for {
		on := b.cfg.Features.Snapshot(ctx)
		now := fmt.Sprint(on.On(texts.FeatureHelp), on.On(texts.FeatureReportView), b.mayChoose(on),
			b.cfg.Lang.Code(ctx), b.cfg.Lang.Allowed(ctx))
		if now != published {
			published = now
			b.SyncCommands(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(commandsEvery):
		}
	}
}

// SyncCommands publishes the command menu and the bot's descriptions in the
// bot's language (and, while users choose, in each allowed one), and in each
// admin's chat also /panel and /report, in that admin's language.
func (b *Bot) SyncCommands(ctx context.Context) {
	on := b.cfg.Features.Snapshot(ctx)
	var perUser []kitlang.Lang
	if b.mayChoose(on) {
		perUser = b.cfg.Lang.Allowed(ctx)
	}
	if api, ok := b.tg.(kitlang.Profiler); ok {
		if err := b.cfg.Lang.SetProfile(ctx, api, perUser, profile); err != nil {
			b.log.Info("set the bot's description", "err", err)
		}
	}
	api, ok := b.tg.(kitlang.Commander)
	if !ok {
		return
	}
	base := b.menu(on)
	if err := b.cfg.Lang.SetCommands(ctx, api, perUser, base); err != nil {
		b.log.Info("setMyCommands", "err", err)
	}
	b.adminCommands(ctx, api, on, base)
}

// menu is everyone's command list.
func (b *Bot) menu(on features.Set) []kitlang.Command {
	cmds := []kitlang.Command{{Name: "start", Key: "command.start"}}
	if on.On(texts.FeatureHelp) {
		cmds = append(cmds, kitlang.Command{Name: "help", Key: "command.help"})
	}
	if b.mayChoose(on) {
		cmds = append(cmds, kitlang.Command{Name: "lang", Key: "command.lang"})
	}
	return cmds
}

func (b *Bot) adminCommands(ctx context.Context, api kitlang.Commander, on features.Set, base []kitlang.Command) {
	admins, err := b.st.Admins(ctx)
	if err != nil {
		return
	}
	for _, a := range admins {
		b.adminMenu(ctx, api, on, base, a, b.cfg.Lang.For(ctx, b.cfg.Users, b.mayChoose(on), a.TelegramID))
	}
}

func (b *Bot) adminMenu(ctx context.Context, api kitlang.Commander, on features.Set, base []kitlang.Command, a admin.Admin, code string) {
	cmds := append(base[:len(base):len(base)], kitlang.Command{Name: "panel", Key: "command.panel"})
	if on.On(texts.FeatureReportView) && a.Can(admin.ManageLocks) {
		cmds = append(cmds, kitlang.Command{Name: "report", Key: "command.report"})
	}
	_ = api.SetMyCommandsLang(ctx, tg.ScopeChat(a.TelegramID), "", b.cfg.Lang.Bundle.Menu(code, cmds))
}

// choose stores a user's pick and gives their chat the menu of it; picking the
// bot's own language is going back to the default, which forgets the choice and
// removes the chat's menu. Menus are written here and at start, never per
// message.
func (b *Bot) choose(ctx context.Context, on features.Set, user int64, code string) error {
	back := code == b.cfg.Lang.Code(ctx)
	var err error
	if back {
		err = b.cfg.Users.SetUserLang(ctx, user, "")
	} else {
		err = b.cfg.Lang.Choose(ctx, b.cfg.Users, user, code)
	}
	api, ok := b.tg.(kitlang.Commander)
	if err != nil || !ok {
		return err
	}
	if a, err := b.st.Admin(ctx, user); err == nil {
		b.adminMenu(ctx, api, on, b.menu(on), a, code)
		return nil
	}
	if back {
		err = api.DeleteMyCommandsLang(ctx, tg.ScopeChat(user), "")
	} else {
		err = b.cfg.Lang.SetUserCommands(ctx, api, user, code, b.menu(on))
	}
	if err != nil {
		b.log.Info("set a user's commands", "err", err)
	}
	return nil
}
