package botcopy

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	kitcopy "github.com/mrjvadi/products/kit/botcopy"
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/uploader/internal/texts"
)

type bulkReader interface {
	SettingsByKeys(ctx context.Context, keys []string) (map[string]string, error)
}

type settingsWriter interface {
	SetSettings(ctx context.Context, kv map[string]string) error
}

// newStore is the panel's own tables laid over the settings rows the bot and
// the older editors write.
func newStore(src Source) bottext.Store {
	var pool *pgxpool.Pool
	if p, ok := src.(interface{ Pool() *pgxpool.Pool }); ok {
		pool = p.Pool()
	}
	keys := settingKeys()
	old := kitcopy.Old{Keys: keys, Carry: carried, Read: func(ctx context.Context) (map[string]string, error) {
		return read(ctx, src, kitcopy.Wanted(keys))
	}}
	if w, ok := src.(settingsWriter); ok {
		old.Mark = w.SetSettings
	}
	return kitcopy.Overlay(kitcopy.PanelStore(pool), old)
}

// settingKeys are the settings that hold words: setting key -> texts page key.
func settingKeys() map[string]string {
	out := map[string]string{}
	for _, k := range append(texts.Keys(), texts.SettingWarnText) {
		if bk, ok := texts.BotKey(k); ok {
			out[k] = bk
		}
	}
	return out
}

func read(ctx context.Context, src Source, keys []string) (map[string]string, error) {
	if b, ok := src.(bulkReader); ok {
		return b.SettingsByKeys(ctx, keys)
	}
	out := map[string]string{}
	for _, k := range keys {
		// A missing setting is an error for some fakes and "" for others.
		if v, err := src.Setting(ctx, k); err == nil && v != "" {
			out[k] = v
		}
	}
	return out, nil
}

// carried is an old setting in the texts page's form with the same meaning;
// false when it says nothing of its own.
func carried(setting, v string) (string, bool) {
	v = strings.TrimSpace(v)
	switch {
	case v == "":
		return "", false
	case setting == "welcome":
		// Telegram HTML as written. It had no {words}: a brace was a brace.
		return v, v != texts.DefaultWelcome && keep(&v)
	case setting == texts.SettingWarnText:
		return plainSource(v, []string{"{time}", "{sec}", "{min}"}), true
	}
	it, ok := texts.Lookup(setting)
	if !ok || v == it.Default {
		return "", false
	}
	if it.Kind == texts.KindLabel {
		return v, true
	}
	return plainSource(v, texts.Placeholders(setting)), true
}

// keep escapes every brace of an HTML text that is not a {{service.key}}.
func keep(v *string) bool {
	var b strings.Builder
	last := 0
	for _, m := range kitcopy.ServiceKey.FindAllStringIndex(*v, -1) {
		b.WriteString(strings.ReplaceAll((*v)[last:m[0]], "{", "&#123;"))
		b.WriteString((*v)[m[0]:m[1]])
		last = m[1]
	}
	b.WriteString(strings.ReplaceAll((*v)[last:], "{", "&#123;"))
	*v = b.String()
	return true
}

// plainSource is a plain-text template as a source (kitcopy.PlainSource);
// {link} and {reason} were filled with their own line break.
func plainSource(v string, words []string) string {
	return kitcopy.PlainSource(v, words, func(tok, before string) string {
		if (tok == "{link}" || tok == "{reason}") && !strings.HasSuffix(before, "\n") {
			return before + "\n"
		}
		return before
	})
}
