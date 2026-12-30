package botcopy

import (
	"context"
	"log/slog"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/switches"
)

// withSwitches fills from the feature switches what the panel has to know: that
// own buttons are sent, and which declared ones a switched-off capability keeps
// back. A source that cannot hold switches (a test's) leaves both on.
func withSwitches(src Source, o Options) Options {
	store, ok := src.(features.Store)
	if !ok {
		return o
	}
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	sw, err := switches.New(store, log)
	if err != nil {
		log.Error("feature switches", "err", err) // the catalogue is fixed and tested
		return o
	}
	if o.OwnButtons == nil {
		o.OwnButtons = func(ctx context.Context) bool { return sw.On(ctx, features.OwnButtonsKey) }
	}
	if o.Shown == nil {
		o.Shown = func(ctx context.Context, button string) bool { return shown(ctx, src, sw, button) }
	}
	return o
}

func shown(ctx context.Context, src Source, sw *features.Service, button string) bool {
	switch button {
	case "pay.code":
		return sw.On(ctx, "discounts")
	case "menu.web_app":
		return sw.On(ctx, switches.WebApp)
	case "menu.referral":
		return sw.On(ctx, "referral")
	case "menu.trial", "buy.custom":
		rows, err := src.Settings(ctx)
		if err != nil {
			return true // the panel's demo only
		}
		sales := settings.Parse(rows).Sales
		if button == "menu.trial" {
			return sales.Trial.Active()
		}
		return sales.Custom.Active()
	}
	return true
}
