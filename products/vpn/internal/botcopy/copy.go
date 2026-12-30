package botcopy

import (
	"context"
	"errors"

	kitcopy "github.com/mrjvadi/products/kit/botcopy"
	"github.com/mrjvadi/products/kit/bottext"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/vpn/internal/lang"
)

// Note is one message for a customer who did not just write: what sales and
// the jobs have to say, rendered by whoever sends it.
type Note struct {
	Key    string
	Values bottext.Values
	// Renew, when set, puts a «تمدید» button for that service under it.
	Renew int64
}

// Options may be left empty.
type Options = kitcopy.Options

// Copy is the bot's words: the Book plus the values every text may use.
type Copy = kitcopy.Copy

// WithPerson puts who a message is for into ctx, for {first_name} and
// {username}.
func WithPerson(ctx context.Context, first, username string) context.Context {
	return kitcopy.WithPerson(ctx, first, username)
}

// NewLang is the bot's languages, kept in the settings s.
func NewLang(ctx context.Context, s kitlang.Settings, o kitlang.BotOptions) (*kitlang.Bot, error) {
	return kitlang.NewBot(ctx, lang.Own.Bundle(), s, o)
}

// ReadOnly is settings that can be read and not written, for a Copy or a test
// that has no store.
func ReadOnly(s Source) kitlang.Settings { return readOnly{s} }

type readOnly struct{ Source }

func (readOnly) SetSetting(context.Context, string, string) error { return errReadOnly }

var errReadOnly = errors.New("botcopy: the settings are read only")

// New builds the Copy over src; without o.Lang it speaks Persian.
func New(src Source, o Options) (*Copy, error) {
	if o.Lang == nil {
		speech, err := NewLang(context.Background(), ReadOnly(src), kitlang.BotOptions{Log: o.Log})
		if err != nil {
			return nil, err
		}
		o.Lang = speech
	}
	return kitcopy.New(Registry(), newStore(src), withSwitches(src, o))
}

type noSettings struct{}

func (noSettings) Settings(context.Context) (map[string]string, error) { return nil, nil }

// Default is the words as they ship, with no owner behind them: for tests and
// tools that have no database.
func Default() *Copy {
	c, err := New(noSettings{}, Options{})
	if err != nil {
		panic(err) // Registry().Check is proved by a test
	}
	return c
}
