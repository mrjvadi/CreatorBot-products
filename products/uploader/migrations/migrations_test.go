package migrations_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/migrate"
	"github.com/mrjvadi/products/uploader/migrations"
)

// LegacyThrough is the last file number that predates the runner: files
// 0001-0014 were applied by psql and carry their own begin/commit.
const LegacyThrough = 14

// The real files: they load, are numbered without gaps, and pass the lint
// (the same check `uploaderd migrate` runs before it touches the database).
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
		if m.Number > LegacyThrough && strings.Contains(strings.ToLower(m.SQL), "begin;") {
			t.Errorf("%s has its own begin", m.Version)
		}
	}
}

// Applied files are recorded with their checksum in production databases; a
// changed byte stops every future migrate run. These are the recorded values.
func TestChecksumsOfAppliedFilesNeverChange(t *testing.T) {
	want := map[string]string{
		"0001_uploader.sql":    "4c94a92ee46c05d1d1c2e3cfb2cc6f76358a0f204ede2e8f9b2428f06d232119",
		"0015_guardian.sql":    "3522f036566f8b14c703c6e68859ec093a494c50e605f3f3007b3a39b38801f6",
		"0016_member_link.sql": "fb63fda986275a7de7401a81ee8cfe619caa640df0594b84986050ebfad0c0d5",
		"0017_promo_plans.sql": "cb14f74e5d642cc0d02b045c79cadf2f53aca7f0dd7e4a8a8c5ab89597df4e08",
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
