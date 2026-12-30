// Package migrations carries the guardian's SQL inside the binary, so the image
// that replaces a running instance also holds the schema changes it needs
// (agentmanager/UPGRADE.md §4.5). isolation_test.d/ stays out of the image.
package migrations

import "embed"

// FS holds 0*.sql, at its root.
//
//go:embed 0*.sql
var FS embed.FS
