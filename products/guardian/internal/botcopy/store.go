package botcopy

import (
	"context"
	"strings"

	kitcopy "github.com/mrjvadi/products/kit/botcopy"
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/guardian/internal/texts"
)

// Settings is the table where earlier releases kept the owner's words.
type Settings interface {
	Settings(ctx context.Context) (map[string]string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// overlay is base laid over the old settings rows; the old rows were named as
// the texts are.
func overlay(base bottext.Store, old Settings) bottext.Store {
	defaults := texts.OldDefaults()
	keys := make(map[string]string, len(defaults))
	for key := range defaults {
		keys[key] = key
	}
	return kitcopy.Overlay(base, kitcopy.Old{
		Keys: keys,
		Read: old.Settings,
		Mark: func(ctx context.Context, marks map[string]string) error {
			for k, v := range marks {
				if err := old.SetSetting(ctx, k, v); err != nil {
					return err
				}
			}
			return nil
		},
		Carry: func(key, v string) (string, bool) { return carried(key, v, defaults[key]) },
	})
}

// carried is an old row in the texts page's form with the same meaning; false
// when it says nothing of its own. Old texts were plain, with {{service.key}}
// and, in the ready message only, {title}.
func carried(key, v, def string) (string, bool) {
	v = strings.TrimSpace(v)
	switch {
	case v == "" || v == def:
		return "", false
	case strings.HasPrefix(key, "btn."):
		return v, true
	case key == texts.KeyReady:
		// Earlier releases sent this one with its spaces and lines collapsed.
		return kitcopy.PlainSource(strings.Join(strings.Fields(v), " "), []string{"{title}"}, nil), true
	}
	return kitcopy.PlainSource(v, nil, nil), true
}
