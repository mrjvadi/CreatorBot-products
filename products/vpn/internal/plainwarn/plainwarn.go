// Package plainwarn tells a bot's admins, once for each panel, that requests
// going out through an outgoing server reach it without encryption (its
// address starts with http://). It is allowed: the owner decides.
package plainwarn

import (
	"context"
	"log/slog"
	"net/url"
	"strconv"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// settingPrefix keys the panels already told about.
const settingPrefix = "outgoing.plain_told."

// Store is what the warner reads and writes.
type Store interface {
	Panels(ctx context.Context) ([]store.Panel, error)
	PanelConfig(ctx context.Context, id int) (panel.Config, error)
	Settings(ctx context.Context) (map[string]string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Alert tells the bot's admins something.
type Alert func(ctx context.Context, say func(context.Context) string)

// Warner sends the warnings.
type Warner struct {
	Store Store
	Alert Alert
	Log   *slog.Logger
}

// Plain reports whether a panel address is reached without encryption.
func Plain(base string) bool {
	u, err := url.Parse(base)
	return err == nil && u.Scheme == "http"
}

// Tell warns about one panel whose address was just saved.
func (w Warner) Tell(ctx context.Context, id int, name, base string) {
	if !Plain(base) || w.Alert == nil {
		return
	}
	// Marked before it is sent: at most once, even if the send fails.
	if err := w.Store.SetSetting(ctx, settingPrefix+strconv.Itoa(id), "1"); err != nil {
		w.Log.Warn("plain panel warning not recorded", "panel", id, "err", err)
		return
	}
	w.Alert(ctx, func(ctx context.Context) string {
		return lang.T(ctx, "admin.plain_panel", kitlang.V{"panel": texts.Esc(name)})
	})
}

// Sweep warns about every panel that was already on http:// and has not been
// told about: the case of the outgoing server being switched on later. Call it
// only while requests go out through one.
func (w Warner) Sweep(ctx context.Context) {
	if w.Alert == nil {
		return
	}
	panels, err := w.Store.Panels(ctx)
	if err != nil {
		w.Log.Warn("plain panel warnings", "err", err)
		return
	}
	told, err := w.Store.Settings(ctx)
	if err != nil {
		w.Log.Warn("plain panel warnings", "err", err)
		return
	}
	for _, p := range panels {
		if p.Kind == panel.KindManual || !p.Enabled || told[settingPrefix+strconv.Itoa(p.ID)] != "" {
			continue
		}
		cfg, err := w.Store.PanelConfig(ctx, p.ID)
		if err != nil {
			continue
		}
		w.Tell(ctx, p.ID, p.Name, cfg.BaseURL)
	}
}
