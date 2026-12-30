// Command vpnd is one rented VPN-selling bot («ربات فروش VPN»).
//
// agentmanager starts it with the PRODUCT_* variables set (product/v1). The
// process wiring (health, settings, shutdown) lives in products/kit/run;
// serve.go is what is specific to this bot.
package main

import (
	"log/slog"
	"os"

	productv1 "github.com/mrjvadi/platform-contracts/product/v1"

	"github.com/mrjvadi/products/kit/run"
	"github.com/mrjvadi/products/vpn/migrations"
)

var version = "dev"

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if len(os.Args) > 1 && os.Args[1] == productv1.MigrateArg {
		spec := run.MigrateSpec{Product: "vpn", Binary: "vpnd", FS: migrations.FS}
		os.Exit(run.Migrate(log, spec, os.Args[2:]))
	}
	var settings run.BotSettings
	opts := run.Options{Version: version, MemoryLimit: 96 << 20, Settings: &settings}
	os.Exit(run.Main(log, opts, func(p *run.Process) error { return serve(p, settings) }))
}
