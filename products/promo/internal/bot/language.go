package bot

import (
	"context"
	"errors"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// commandsEvery is how often the command menu is matched to the switches.
const commandsEvery = time.Minute

// speaker is the bot's language side (kit/lang).
func (b *Bot) speaker() kitlang.Speaker {
	return kitlang.AdminSpeaker(kitlang.Speaker{Bot: b.cfg.Lang, Users: b.cfg.Users, API: b.tg, Log: b.log, Menu: b.menu},
		b.on, b.st.Admins, func(a admin.Admin) int64 { return a.TelegramID })
}

// speaking is ctx in the language of user.
func (b *Bot) speaking(ctx context.Context, user int64) context.Context {
	return b.speaker().Speaking(ctx, user)
}

// words are the messages of the language of ctx.
func (b *Bot) words(ctx context.Context) kitlang.Printer { return b.cfg.Lang.Printer(ctx) }

// offers says the language button and /lang are there now.
func (b *Bot) offers(ctx context.Context) bool { return b.speaker().Offers(ctx) }

func (b *Bot) languageScreen(ctx context.Context) screen {
	p := b.words(ctx)
	return screen{p.T(texts.Language), keyboard(append(b.cfg.Lang.Picker(ctx, p.Lang.Code, cbLang), navRow(p, ""))...)}
}

// choose stores an admin's pick and answers with the home screen in it.
func (b *Bot) choose(ctx context.Context, user int64, code string) (string, *screen) {
	api, _ := b.tg.(kitlang.Commander)
	switch err := b.cfg.Lang.ChooseWithMenu(ctx, b.cfg.Users, api, user, code, b.speaker().Commands(ctx)); {
	case errors.Is(err, kitlang.ErrUnknown):
		s := b.languageScreen(ctx)
		return "", &s
	case err != nil:
		b.log.Warn("saving a language", "err", err)
		return b.words(ctx).T(texts.Busy), nil
	}
	s := b.homeScreen(kitlang.With(ctx, code))
	return "", &s
}

// menu is the bot's own commands.
func (b *Bot) menu(ctx context.Context) []kitlang.Command {
	cmds := []kitlang.Command{{Name: "start", Key: "command.start"}}
	if b.on(ctx, texts.FeatureHelp) {
		cmds = append(cmds, kitlang.Command{Name: "help", Key: "command.help"})
	}
	if b.on(ctx, texts.FeatureReportView) {
		cmds = append(cmds, kitlang.Command{Name: "report", Key: "command.report"})
	}
	if b.cfg.PanelURL != "" {
		cmds = append(cmds, kitlang.Command{Name: "panel", Key: "command.panel"})
	}
	cmds = append(cmds, kitlang.Command{Name: "cancel", Key: "command.cancel"})
	return cmds
}

// WatchCommands publishes the menu at start and again whenever a switch or a
// language that changes it does.
func (b *Bot) WatchCommands(ctx context.Context) { b.speaker().Watch(ctx, commandsEvery) }

// SyncCommands publishes the command menu and the bot's descriptions now.
func (b *Bot) SyncCommands(ctx context.Context) { b.speaker().Publish(ctx) }

// langButton is the home's way to the picker.
func (b *Bot) langButton(ctx context.Context) []tg.InlineKeyboardButton {
	return row(btn(b.words(ctx).T(texts.BtnLanguage), cbLang))
}
