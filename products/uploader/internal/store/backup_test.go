package store_test

import (
	"bytes"
	"context"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/backup"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// clearBackupHistory empties backup_runs and restore_runs for both test
// instances. The shared reset() in store_test.go predates migration 0011 and
// does not know about these tables, so a run's history would otherwise leak
// between tests that both call BackupRuns/RestoreRuns.
func clearBackupHistory(t *testing.T) {
	t.Helper()
	_, owner := dsns(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, inst := range []string{"inst_A", "inst_B"} {
		if _, err := conn.Exec(ctx, `select set_config('uploader.instance', $1, false)`, inst); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, `delete from backup_runs; delete from restore_runs`); err != nil {
			t.Fatalf("clear backup history %s: %v", inst, err)
		}
	}
}

// openLaneG is open() with backup_runs/restore_runs also emptied, for tests
// that assert exactly how many history rows exist.
func openLaneG(t *testing.T, inst string) *store.Store {
	t.Helper()
	s := open(t, inst)
	clearBackupHistory(t)
	return s
}

// TestBackupStreamsWithoutTruncation is G-10: the old panel export read
// Codes(ctx, 500) and silently stopped there. This writes more than that cap
// and crosses backupCodes' own 200-row page more than twice, so both the old
// bug and a paging mistake in the new code would show up as a short file.
func TestBackupStreamsWithoutTruncation(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()

	const n = 520 // > 500 (the old cap) and > 2 internal pages of 200
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("bk%04d", i)
		slug := fmt.Sprintf("bulk-%04d", i)
		if err := s.SaveCode(ctx, newCode(t, id, slug, "Bulk "+slug)); err != nil {
			t.Fatalf("save %s: %v", slug, err)
		}
	}

	var buf bytes.Buffer
	st, err := s.WriteBackup(ctx, &buf, store.BackupMeta{
		Instance: "inst_A", Fingerprint: fp, Now: at, By: 1001, Source: "bot",
	})
	if err != nil {
		t.Fatal(err)
	}
	if st.Codes != n {
		t.Fatalf("BackupStats says %d codes, want %d", st.Codes, n)
	}

	doc, err := backup.ParseBytes(buf.Bytes())
	if err != nil {
		t.Fatalf("the exported file does not even parse: %v", err)
	}
	if len(doc.Codes) != n {
		t.Fatalf("the old export truncated at 500 (G-10); this one has %d of %d codes", len(doc.Codes), n)
	}
	seen := map[string]bool{}
	for _, c := range doc.Codes {
		if len(c.Items) != 1 {
			t.Fatalf("code %s has %d items, want 1", c.Slug, len(c.Items))
		}
		seen[c.Slug] = true
	}
	if len(seen) != n {
		t.Fatalf("duplicate or missing slugs after paging: %d distinct of %d", len(seen), n)
	}
}

func TestBackupHeaderCarriesFingerprintAndStorageChat(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	if err := s.SetStorageChat(ctx, -100555); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCode(ctx, newCode(t, "h1", "h-one", "H")); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if _, err := s.WriteBackup(ctx, &buf, store.BackupMeta{
		Instance: "inst_A", Fingerprint: "tok-fingerprint-1", Now: at, By: 1001, Source: "panel",
	}); err != nil {
		t.Fatal(err)
	}
	doc, err := backup.ParseBytes(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if doc.TokenFingerprint != "tok-fingerprint-1" {
		t.Fatalf("token_fingerprint = %q", doc.TokenFingerprint)
	}
	if doc.StorageChat != -100555 {
		t.Fatalf("storage_chat = %d, want -100555", doc.StorageChat)
	}
	if doc.Instance != "inst_A" {
		t.Fatalf("instance = %q", doc.Instance)
	}
	if doc.Format != backup.Format2 {
		t.Fatalf("format = %q", doc.Format)
	}
}

func TestBackupRunIsRecordedWithItsStatsAndSkippedWithoutAnActor(t *testing.T) {
	s := openLaneG(t, "inst_A")
	ctx := context.Background()
	if err := s.SaveCode(ctx, newCode(t, "r1", "r-one", "R")); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	st, err := s.WriteBackup(ctx, &buf, store.BackupMeta{Instance: "inst_A", Fingerprint: fp, Now: at, By: 1001, Source: "bot"})
	if err != nil {
		t.Fatal(err)
	}
	runs, err := s.BackupRuns(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 {
		t.Fatalf("%d backup_runs rows, want 1", len(runs))
	}
	r := runs[0]
	if r.Source != "bot" || r.Codes != st.Codes || r.Items != st.Items || r.Bytes != st.Bytes || r.CreatedBy != 1001 {
		t.Fatalf("run = %+v, stats = %+v", r, st)
	}

	// A backup with no actor (By == 0, e.g. an automated export) is still
	// delivered in full; it is just not worth a history row (best effort).
	var buf2 bytes.Buffer
	if _, err := s.WriteBackup(ctx, &buf2, store.BackupMeta{Instance: "inst_A", Fingerprint: fp, Now: at, Source: "panel"}); err != nil {
		t.Fatal(err)
	}
	runs, _ = s.BackupRuns(ctx, 10)
	if len(runs) != 1 {
		t.Fatalf("a By:0 backup was recorded anyway: %d rows", len(runs))
	}
}

func TestBackupNeverIncludesSecretLookingSettings(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	if err := s.SetSetting(ctx, "welcome", "hi"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting(ctx, "gateway.zarinpal.secret", "SHOULD-NOT-TRAVEL"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetSetting(ctx, "bot.paused", "1"); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if _, err := s.WriteBackup(ctx, &buf, store.BackupMeta{Instance: "inst_A", Fingerprint: fp, Now: at, By: 1001, Source: "panel"}); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(buf.Bytes(), []byte("SHOULD-NOT-TRAVEL")) {
		t.Fatal("a secret-looking setting's value reached the backup file's bytes")
	}
	doc, err := backup.ParseBytes(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := doc.Settings["gateway.zarinpal.secret"]; ok {
		t.Fatal("the gateway secret key is in the backup")
	}
	if _, ok := doc.Settings["bot.paused"]; ok {
		t.Fatal("a runtime-only setting (bot.paused) is in the backup")
	}
	if doc.Settings["welcome"] != "hi" {
		t.Fatalf("an ordinary setting did not travel: %+v", doc.Settings)
	}
}
