package migrations_test

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/migrate"
	"github.com/mrjvadi/products/member/migrations"
)

// LegacyThrough is the last file number that predates the runner: none, the
// member's schema was always applied by it.
const LegacyThrough = 0

// The real files: they load, are numbered without gaps, and pass the lint
// (the same check `memberd migrate` runs before it touches the database).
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
func TestChecksumOfTheAppliedFileNeverChanges(t *testing.T) {
	const want = "e78774aa035ba872d99ab6dde1952fea02739fd423d9c03682f0556cd6b931c0"
	b, err := fs.ReadFile(migrations.FS, "0001_member.sql")
	if err != nil {
		t.Fatal(err)
	}
	got := sha256.Sum256(b)
	if hex.EncodeToString(got[:]) != want {
		t.Error("0001_member.sql changed after it was recorded; add a new file instead")
	}
	ms, err := migrate.Load(migrations.FS, LegacyThrough)
	if err != nil {
		t.Fatal(err)
	}
	if ms[0].Checksum != want {
		t.Errorf("the runner computes another checksum: %s", ms[0].Checksum)
	}
}

// The pairing table is exactly what kit/link ships, with this product's names.
func TestThePairingDDLIsTheKitsOwn(t *testing.T) {
	b, err := fs.ReadFile(migrations.FS, "0001_member.sql")
	if err != nil {
		t.Fatal(err)
	}
	ddl := link.SchemaSQL("member_current_instance", "member_app")
	_, ddl, found := strings.Cut(ddl, "create table") // the kit's header comment is not part of the DDL
	if !found {
		t.Fatal("kit/link's DDL has no create table")
	}
	ddl = "create table" + ddl
	if !strings.Contains(string(b), ddl) {
		t.Error("the bot_links DDL drifted from kit/link/schema.sql")
	}
}
