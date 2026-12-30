package migrations_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"strings"
	"testing"

	"github.com/mrjvadi/products/guardian/migrations"
	"github.com/mrjvadi/products/kit/migrate"
)

// LegacyThrough is the last file number that predates the runner: none, the
// guardian's schema was always applied by it.
const LegacyThrough = 0

// The real files: they load, are numbered without gaps, and pass the lint
// (the same check `guardiand migrate` runs before it touches the database).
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
// changed byte stops every future migrate run. These are the recorded values.
func TestChecksumsOfAppliedFilesNeverChange(t *testing.T) {
	want := map[string]string{
		"0001_guardian.sql":         "00240eb6df2af16334db6bdf780377bfeb5b458f623919b1c1fdd45a88a3c927",
		"0002_membership_where.sql": "070fa78e625c59c4e3567fe31b4379b42428e2755ac0edaa9f65784f4db33db3",
		"0003_member_link.sql":      "0f3d5f5385b9e1de6660fa8ce373c2435ce52119f9cb991545ca1291feca458b",
		"0004_promo_plans.sql":      "c03519fedd428c492d03e326f699884c04d6ddaa6997cef296cc51982529e937",
	}
	for name, sum := range want {
		b, err := fs.ReadFile(migrations.FS, name)
		if err != nil {
			t.Fatal(err)
		}
		got := sha256.Sum256(b)
		if hex.EncodeToString(got[:]) != sum {
			t.Errorf("%s changed", name)
		}
	}
	ms, err := migrate.Load(migrations.FS, LegacyThrough)
	if err != nil {
		t.Fatal(err)
	}
	if ms[0].Checksum != want[ms[0].Version+".sql"] {
		t.Errorf("the runner computes another checksum for %s: %s", ms[0].Version, ms[0].Checksum)
	}
}
