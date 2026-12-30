// Command memberd is one rented member bot («ربات ممبر»).
//
// It is started by agentmanager with the PRODUCT_* variables set (product/v1)
// and answers the customer's other bots, over the link bus, whether a user is
// in one of the channels it administers. The process wiring lives in
// products/kit/run; serve.go is what is specific to this bot.
package main

import (
	"log/slog"
	"os"

	productv1 "github.com/mrjvadi/platform-contracts/product/v1"

	"github.com/mrjvadi/products/kit/run"
	"github.com/mrjvadi/products/member/migrations"
)

var version = "dev"

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if len(os.Args) > 1 && os.Args[1] == productv1.MigrateArg {
		spec := run.MigrateSpec{Product: "member", Binary: "memberd", FS: migrations.FS}
		os.Exit(run.Migrate(log, spec, os.Args[2:]))
	}
	var settings run.BotSettings
	// Sold as a small bot: collect before the container limit.
	opts := run.Options{Version: version, MemoryLimit: 48 << 20, Settings: &settings}
	os.Exit(run.Main(log, opts, func(p *run.Process) error { return serve(p, settings) }))
}
