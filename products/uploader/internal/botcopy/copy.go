package botcopy

import (
	"context"

	kitcopy "github.com/mrjvadi/products/kit/botcopy"
)

// Source is what the overrides are read from. The real store also has Pool
// (the panel's own tables) and SettingsByKeys and SetSettings; a plain Setting
// reader (a test's fake) gets the old settings only.
type Source interface {
	Setting(ctx context.Context, key string) (string, error)
}

// Options may be left empty.
type Options = kitcopy.Options

// Copy is the bot's words: the Book plus the values every text may use.
type Copy = kitcopy.Copy

// WithUser puts the person an update came from into ctx, for {first_name} and
// {username}.
func WithUser(ctx context.Context, first, username string) context.Context {
	return kitcopy.WithPerson(ctx, first, username)
}

// New builds the Copy over src.
func New(src Source, o Options) (*Copy, error) {
	return kitcopy.New(Registry(), newStore(src), o)
}

// Must is New for the declaration itself, which a test proves correct.
func Must(src Source, o Options) *Copy {
	c, err := New(src, o)
	if err != nil {
		panic(err)
	}
	return c
}
