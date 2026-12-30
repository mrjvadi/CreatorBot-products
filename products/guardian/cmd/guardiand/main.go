// Command guardiand is one rented guardian bot («ربات محافظ»).
//
// It is started by agentmanager with the PRODUCT_* variables set (product/v1),
// reads them first, and exits with a final code — not a retryable one — when
// they cannot work. Health is served before startup finishes, SIGTERM is
// honoured within the grace period, and no secret is ever logged. It talks to
// no other bot or service: the only things it shares with the uploader are the
// pairing key and the tickets signed with it (platform-contracts/guard/v1).
//
// The process wiring lives in products/kit/run; serve.go is what is specific
// to the guardian.
package main

import (
	"log/slog"
	"os"

	productv1 "github.com/mrjvadi/platform-contracts/product/v1"

	"github.com/mrjvadi/products/guardian/migrations"
	"github.com/mrjvadi/products/kit/run"
)

var version = "dev"

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if len(os.Args) > 1 && os.Args[1] == productv1.MigrateArg {
		spec := run.MigrateSpec{Product: "guardian", Binary: "guardiand", FS: migrations.FS}
		os.Exit(run.Migrate(log, spec, os.Args[2:]))
	}
	// The guardian is sold as a 60 MB bot: collect before the container limit.
	var settings run.BotSettings
	opts := run.Options{Version: version, MemoryLimit: 48 << 20, Settings: &settings}
	os.Exit(run.Main(log, opts, func(p *run.Process) error { return serve(p, settings) }))
}
