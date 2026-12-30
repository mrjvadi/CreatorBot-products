package bot

// The bot's languages (kit/lang): whose language a message is written in, the
// command menu and descriptions, and the screen a customer picks one on.

import (
	"context"
	"errors"
	"time"

	"github.com/mrjvadi/products/kit/bottext"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/vpn/internal/admin"
)

// commandsEvery is how often the command menu is matched to the switches.
const commandsEvery = time.Minute

// speaker is the bot's language side (kit/lang).
func (b *Bot) speaker() kitlang.Speaker {
	on := func(ctx context.Context, key string) bool {
		return b.cfg.Features != nil && b.cfg.Features.On(ctx, key)
	}
	return kitlang.AdminSpeaker(kitlang.Speaker{Bot: b.cfg.Lang, Users: b.cfg.Users, API: b.tg, Log: b.log, Menu: commandMenu},
		on, b.st.Admins, func(a admin.Admin) int64 { return a.TelegramID })
}

// speaking is ctx in the language of user, whatever ctx said before.
func (b *Bot) speaking(ctx context.Context, user int64) context.Context {
	return b.speaker().Speaking(ctx, user)
}

func commandMenu(context.Context) []kitlang.Command {
	return []kitlang.Command{{Name: "start", Key: "command.start"}, {Name: "buy", Key: "command.buy"},
		{Name: "services", Key: "command.services"}, {Name: "wallet", Key: "command.wallet"},
		{Name: "help", Key: "command.help"}}
}

// WatchCommands publishes the command menu and descriptions at start and again
// whenever a switch or a language that changes them does.
func (b *Bot) WatchCommands(ctx context.Context) { b.speaker().Watch(ctx, commandsEvery) }

// SyncCommands publishes them now.
func (b *Bot) SyncCommands(ctx context.Context) { b.speaker().Publish(ctx) }

// languageScreen is one button per language the owner allows.
func (b *Bot) languageScreen(r req) {
	if !b.speaker().Offers(r.ctx) {
		b.home(r)
		return
	}
	kb := bottext.NewKeyboard("language")
	code, _ := kitlang.From(r.ctx)
	for _, row := range b.cfg.Lang.Picker(r.ctx, code, "lg") {
		kb.Row(listed(row[0].Text, row[0].CallbackData))
	}
	kb.Row(b.btn(r.ctx, "nav.home", "h"))
	b.show(r, kb, say("language"))
}

// chooseLanguage stores a customer's pick and answers with the home in it.
func (b *Bot) chooseLanguage(r req, code string) {
	if !b.speaker().Offers(r.ctx) {
		b.home(r)
		return
	}
	api, _ := b.tg.(kitlang.Commander)
	switch err := b.cfg.Lang.ChooseWithMenu(r.ctx, b.cfg.Users, api, r.user, code, b.speaker().Commands(r.ctx)); {
	case errors.Is(err, kitlang.ErrUnknown):
		b.languageScreen(r)
	case err != nil:
		b.oops(r, err)
	default:
		r.ctx = kitlang.With(r.ctx, code)
		b.home(r)
	}
}
