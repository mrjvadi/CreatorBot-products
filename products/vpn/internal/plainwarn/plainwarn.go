// Package plainwarn tells a bot's admins, once for each panel address, that
// requests reach it without encryption (http://) or with a self-signed
// certificate the owner accepted. Both are allowed only as the owner's
// explicit per-panel choice (LAW-BOT-VPN-08); the warning is the record
// that the choice was made knowingly, in direct mode as well as through
// the outgoing server.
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

// toldKey keys the warning to the panel and its current host, so changing
// the address warns again.
func toldKey(id int, base string) string {
	host := ""
	if u, err := url.Parse(base); err == nil {
		host = u.Host
	}
	return settingPrefix + strconv.Itoa(id) + "." + host
}

// Tell warns about one panel whose address was just saved.
func (w Warner) Tell(ctx context.Context, id int, name, base string) {
	if !Plain(base) || w.Alert == nil {
		return
	}
	if err := w.Store.SetSetting(ctx, toldKey(id, base), "1"); err != nil {
		w.Log.Warn("plain panel warning not recorded", "panel", id, "err", err)
		return
	}
	w.Alert(ctx, func(ctx context.Context) string {
		return lang.T(ctx, "admin.plain_panel", kitlang.V{"panel": texts.Esc(name)})
	})
}

// TellInsecure warns that a panel's self-signed certificate was accepted;
// the fingerprint is pinned on first use and a changed certificate stops
// the connection until the owner re-accepts.
func (w Warner) TellInsecure(ctx context.Context, id int, name, base string) {
	if w.Alert == nil {
		return
	}
	key := "outgoing.insecure_told." + strconv.Itoa(id) + "." + hostOf(base)
	if err := w.Store.SetSetting(ctx, key, "1"); err != nil {
		w.Log.Warn("insecure panel warning not recorded", "panel", id, "err", err)
		return
	}
	w.Alert(ctx, func(ctx context.Context) string {
		return lang.T(ctx, "admin.insecure_panel", kitlang.V{"panel": texts.Esc(name)})
	})
}

func hostOf(base string) string {
	if u, err := url.Parse(base); err == nil {
		return u.Host
	}
	return ""
}

// Sweep warns about every panel on http:// or with an accepted self-signed
// certificate that has not been told about at its current address.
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
		if p.Kind == panel.KindManual || !p.Enabled {
			continue
		}
		cfg, err := w.Store.PanelConfig(ctx, p.ID)
		if err != nil {
			continue
		}
		if told[toldKey(p.ID, cfg.BaseURL)] == "" {
			w.Tell(ctx, p.ID, p.Name, cfg.BaseURL)
		}
		if p.InsecureTLS && told["outgoing.insecure_told."+strconv.Itoa(p.ID)+"."+hostOf(cfg.BaseURL)] == "" {
			w.TellInsecure(ctx, p.ID, p.Name, cfg.BaseURL)
		}
	}
}
