// Package migrations carries the member bot's SQL inside the binary, so the
// image that replaces a running instance also holds the schema changes it
// needs.
package migrations

import "embed"

// FS holds 0*.sql, at its root.
//
//go:embed 0*.sql
var FS embed.FS
