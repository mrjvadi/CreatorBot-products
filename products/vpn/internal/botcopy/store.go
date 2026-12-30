package botcopy

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	kitcopy "github.com/mrjvadi/products/kit/botcopy"
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/vpn/internal/settings"
)

// Source is what the overrides are read from. The real store also has Pool
// (the panel's own tables) and SetSettings.
type Source interface {
	Settings(ctx context.Context) (map[string]string, error)
}

type settingsWriter interface {
	SetSettings(ctx context.Context, values map[string]string) error
}

// carriedKeys are the settings that held words: setting key -> text key.
func carriedKeys() map[string]string {
	return map[string]string{
		settings.KeyWelcomeText: "welcome",
		settings.KeySupportText: "support",
		settings.KeyFAQText:     "faq",
	}
}

// newStore is the panel's own tables laid over the settings an older editor wrote.
func newStore(src Source) bottext.Store {
	var pool *pgxpool.Pool
	if p, ok := src.(interface{ Pool() *pgxpool.Pool }); ok {
		pool = p.Pool()
	}
	old := kitcopy.Old{Keys: carriedKeys(), Read: src.Settings, Carry: carried}
	if w, ok := src.(settingsWriter); ok {
		old.Mark = w.SetSettings
	}
	return kitcopy.Overlay(kitcopy.PanelStore(pool), old)
}

// carried is an old setting as a text of the page, with the same meaning: it
// was shown exactly as typed. False when it said nothing of its own.
func carried(setting, v string) (string, bool) {
	if strings.TrimSpace(v) == "" || settings.Validate(setting, v) != nil {
		return "", false
	}
	return bottext.Source([]bottext.Node{{Type: bottext.NodeText, Text: v}}), true
}
