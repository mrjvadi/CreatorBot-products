package botcopy

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	kitcopy "github.com/mrjvadi/products/kit/botcopy"
	kitlang "github.com/mrjvadi/products/kit/lang"

	"github.com/mrjvadi/products/member/internal/lang"
)

// Options may be left empty.
type Options = kitcopy.Options

// Copy is the bot's words: the Book plus the values every text may use.
type Copy = kitcopy.Copy

// NewLang is the member bot's catalogues and the bot's language, kept in the
// settings table.
func NewLang(ctx context.Context, s kitlang.Settings, o kitlang.BotOptions) (*kitlang.Bot, error) {
	bundle, err := lang.New(o.Log)
	if err != nil {
		return nil, err
	}
	return kitlang.NewBot(ctx, bundle, s, o)
}

// New builds the Copy. pool keeps what the texts page saves (nil: memory, for
// tests). Without o.Lang the bot speaks Persian.
func New(pool *pgxpool.Pool, o Options) (*Copy, error) {
	if o.Lang == nil {
		bot, err := NewLang(context.Background(), noSettings{}, kitlang.BotOptions{Log: o.Log})
		if err != nil {
			return nil, err
		}
		o.Lang = bot
	}
	return kitcopy.New(Registry(), kitcopy.PanelStore(pool), o)
}

// noSettings is a settings table with nothing in it.
type noSettings struct{}

func (noSettings) Settings(context.Context) (map[string]string, error) { return nil, nil }
func (noSettings) SetSetting(context.Context, string, string) error    { return nil }

// Defaults is a Copy with no owner's changes behind it. The declaration is
// proven by a test, so it cannot fail.
func Defaults() *Copy {
	c, err := New(nil, Options{})
	if err != nil {
		panic(err)
	}
	return c
}
