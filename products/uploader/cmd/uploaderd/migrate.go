package main

import (
	"log/slog"

	kitrun "github.com/mrjvadi/products/kit/run"
	"github.com/mrjvadi/products/uploader/migrations"
)

// legacyThrough is the last file the old psql loop applied (0001–0014).
const legacyThrough = 14

// runMigrate is `uploaderd migrate [baseline --through 0014 | status]`; the
// runner is shared with every product (products/kit/run). args are os.Args[2:].
func runMigrate(log *slog.Logger, args []string) int {
	return kitrun.Migrate(log, kitrun.MigrateSpec{
		Product: "uploader", Binary: "uploaderd", FS: migrations.FS, LegacyThrough: legacyThrough,
	}, args)
}
