// Package migrations carries the uploader's SQL inside the binary, so the
// image that is about to replace a running instance is also the image that
// holds the schema changes it needs (agentmanager/UPGRADE.md §4.5).
//
// Only the numbered files in this directory are embedded. isolation_test.d/
// and run_isolation.sh are test tooling and stay out of the image.
package migrations

import "embed"

// FS holds 0*.sql, at its root.
//
//go:embed 0*.sql
var FS embed.FS
