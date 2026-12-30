// Package migrations is memberbotd's schema, applied by `memberbotd migrate`.
package migrations

import "embed"

// FS holds the numbered SQL files.
//
//go:embed *.sql
var FS embed.FS
