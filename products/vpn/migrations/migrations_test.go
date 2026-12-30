package migrations_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/migrate"
	"github.com/mrjvadi/products/vpn/migrations"
)

// LegacyThrough is the last file number that predates the runner: none.
const LegacyThrough = 0

// The real files: they load, are numbered without gaps, and pass the lint
// (the same check `vpnd migrate` runs before it touches the database).
func TestEmbeddedFiles(t *testing.T) {
	ms, err := migrate.Load(migrations.FS, LegacyThrough)
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) == 0 {
		t.Fatal("no embedded files")
	}
	for i, m := range ms {
		if m.Number != i+1 {
			t.Fatalf("gap or reorder at %s (position %d)", m.Version, i+1)
		}
		if v := migrate.Lint(m); len(v) != 0 {
			t.Errorf("%v", v)
		}
		if strings.Contains(strings.ToLower(m.SQL), "begin;") {
			t.Errorf("%s has its own begin", m.Version)
		}
	}
}

// Applied files are recorded with their checksum in production databases; a
// changed byte stops every future migrate run. This is the recorded value.
// While no database has run the file yet, change both together.
func TestChecksumOfTheAppliedFileNeverChanges(t *testing.T) {
	const want = "bb7b06c0c3a9eeaec777edb9fc09ffc7423b1d731dc07769d4fc7f6be14371c7"
	b, err := fs.ReadFile(migrations.FS, "0001_vpn.sql")
	if err != nil {
		t.Fatal(err)
	}
	got := sha256.Sum256(b)
	if hex.EncodeToString(got[:]) != want {
		t.Error("0001_vpn.sql changed after it was recorded; add a new file instead")
	}
}
