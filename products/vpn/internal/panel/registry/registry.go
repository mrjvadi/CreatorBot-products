// Package registry turns a panel.Config into the driver for its kind. It is
// the only package that knows every driver.
package registry

import (
	"fmt"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/hiddify"
	"github.com/mrjvadi/products/vpn/internal/panel/manual"
	"github.com/mrjvadi/products/vpn/internal/panel/marzban"
	"github.com/mrjvadi/products/vpn/internal/panel/marzneshin"
	"github.com/mrjvadi/products/vpn/internal/panel/pasarguard"
	"github.com/mrjvadi/products/vpn/internal/panel/xui"
)

// Kinds lists what New accepts.
func Kinds() []string {
	return []string{panel.KindMarzban, panel.KindMarzneshin, panel.KindXUI, panel.KindHiddify,
		panel.KindPasarguard, panel.KindManual}
}

// Option supplies what a kind needs beyond its Config.
type Option func(*options)

type options struct{ stock manual.Stock }

// WithStock is the config stock a manual panel sells from.
func WithStock(s manual.Stock) Option { return func(o *options) { o.stock = s } }

// New builds the driver for cfg.Kind. An unknown kind is an error: a typo in
// a location must never fall back to some other panel.
func New(cfg panel.Config, opts ...Option) (panel.Panel, error) {
	var o options
	for _, f := range opts {
		f(&o)
	}
	switch cfg.Kind {
	case panel.KindMarzban:
		return wrap(marzban.New(cfg))
	case panel.KindMarzneshin:
		return wrap(marzneshin.New(cfg))
	case panel.KindXUI:
		return wrap(xui.New(cfg))
	case panel.KindHiddify:
		return wrap(hiddify.New(cfg))
	case panel.KindPasarguard:
		return wrap(pasarguard.New(cfg))
	case panel.KindManual:
		return wrap(manual.New(o.stock))
	default:
		return nil, fmt.Errorf("unknown panel kind %q (known: %v): %w", cfg.Kind, Kinds(), panel.ErrRejected)
	}
}

// wrap keeps a failed constructor's nil pointer from becoming a non-nil
// panel.Panel interface.
func wrap[P panel.Panel](p P, err error) (panel.Panel, error) {
	if err != nil {
		return nil, err
	}
	return p, nil
}

// CapsFor is what a panel software can do, known without a connection: the
// admin web shows it before any call is made. Each driver's own Caps method
// must agree (registry_test checks it).
func CapsFor(kind string) panel.Caps {
	switch kind {
	case panel.KindMarzban, panel.KindPasarguard, panel.KindMarzneshin:
		return panel.Caps{Online: true, LastSeen: true, OnHold: true, RevokeSub: true}
	case panel.KindXUI:
		return panel.Caps{Online: true, LastSeen: true, ConnectedIPs: true, ClearIPs: true, DeviceLimit: true, OnHold: true}
	default: // hiddify, manual: no verified API for any of it
		return panel.Caps{}
	}
}
