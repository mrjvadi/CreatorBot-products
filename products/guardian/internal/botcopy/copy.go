package botcopy

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mrjvadi/products/guardian/internal/lang"
	"github.com/mrjvadi/products/guardian/internal/texts"
	kitcopy "github.com/mrjvadi/products/kit/botcopy"
	kitlang "github.com/mrjvadi/products/kit/lang"
)

// Options may be left empty.
type Options = kitcopy.Options

// Copy is the bot's words: the Book plus the values every text may use.
type Copy = kitcopy.Copy

// WithUser puts the person an update came from into ctx, for {first_name} and
// {username}.
func WithUser(ctx context.Context, first, username string) context.Context {
	return kitcopy.WithPerson(ctx, first, username)
}

// shown keeps the language button out of the texts page's demo while users do
// not choose.
func shown(s Settings, bot *kitlang.Bot) func(context.Context, string) bool {
	return func(ctx context.Context, button string) bool {
		if button != texts.KeyBtnLanguage {
			return true
		}
		rows, err := s.Settings(ctx)
		return err == nil && texts.Features().Read(rows).On(kitlang.UserFeature) && len(bot.Allowed(ctx)) > 1
	}
}

// NewLang is the guardian's catalogues and the bot's language, kept in the
// settings table.
func NewLang(ctx context.Context, s Settings, o kitlang.BotOptions) (*kitlang.Bot, error) {
	bundle, err := lang.New(o.Log)
	if err != nil {
		return nil, err
	}
	return kitlang.NewBot(ctx, bundle, s, o)
}

// New builds the Copy. pool keeps what the texts page saves (nil: memory, for
// tests); old is the settings table, where earlier releases kept their words.
// Without o.Lang the bot's language is read from old.
func New(pool *pgxpool.Pool, old Settings, o Options) (*Copy, error) {
	if o.Lang == nil {
		bot, err := NewLang(context.Background(), old, kitlang.BotOptions{Log: o.Log})
		if err != nil {
			return nil, err
		}
		o.Lang = bot
	}
	if o.Shown == nil {
		o.Shown = shown(old, o.Lang)
	}
	return kitcopy.New(Registry(), overlay(kitcopy.PanelStore(pool), old), o)
}
