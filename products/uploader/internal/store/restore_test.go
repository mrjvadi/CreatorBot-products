package store_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/mrjvadi/products/uploader/internal/backup"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// otherFP is a second, 16-character token fingerprint distinct from fp
// (store_test.go). code.Item.Validate requires exactly 16 characters, so a
// shorter placeholder like "old-token" would make the whole code invalid
// before the restore's own stale/via-storage bookkeeping is ever reached.
const otherFP = "fedcba9876543210"

// oneCodeDoc is the smallest restorable backup.Doc: one valid, empty code.
func oneCodeDoc(id, slug string) *backup.Doc {
	return &backup.Doc{
		Header: backup.Header{Format: backup.Format2},
		Codes:  []backup.Code{{ID: id, Slug: slug, Title: "T", Enabled: true}},
	}
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRestoreAcrossTokensMarksStaleAndViaStorage(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	if err := s.SetStorageChat(ctx, -7001); err != nil {
		t.Fatal(err)
	}

	doc := &backup.Doc{
		Header: backup.Header{Format: backup.Format2, Instance: "other-inst", TokenFingerprint: otherFP},
		Codes: []backup.Code{{
			ID: "rc1", Slug: "r-one", Title: "R", Enabled: true,
			Items: []backup.Item{
				// No copy: this one cannot be delivered under the new token.
				{Position: 0, Kind: "document", FileID: "F1", FileUniqueID: "U1", TokenFingerprint: otherFP},
				// A copy in the storage channel this instance now uses: deliverable.
				{Position: 1, Kind: "document", FileID: "F2", FileUniqueID: "U2", TokenFingerprint: otherFP,
					StorageChatID: -7001, StorageMessageID: 42},
			},
		}},
	}
	res, err := s.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicySkip, Fingerprint: fp, By: 1001, Now: at})
	if err != nil {
		t.Fatal(err)
	}
	if res.ItemsStale != 1 || res.ItemsViaStorage != 1 {
		t.Fatalf("stale=%d via=%d, want 1 and 1: %+v", res.ItemsStale, res.ItemsViaStorage, res)
	}
	got, err := s.CodeBySlug(ctx, "r-one")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 2 || got.Items[1].Storage.ChatID != -7001 || got.Items[1].Storage.MessageID != 42 {
		t.Fatalf("the storage copy did not survive the restore: %+v", got.Items)
	}
}

func TestADryRunChangesNothingAndRecordsNoRun(t *testing.T) {
	s := openLaneG(t, "inst_A")
	ctx := context.Background()
	doc := oneCodeDoc("d1", "dry-one")

	res, err := s.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicySkip, DryRun: true, Fingerprint: fp, By: 1001, Now: at})
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied {
		t.Fatal("a dry run reported Applied")
	}
	if res.CodesCreated != 1 {
		t.Fatalf("dry-run preview: CodesCreated = %d, want 1", res.CodesCreated)
	}
	if _, err := s.CodeBySlug(ctx, "dry-one"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("a dry run created a real code")
	}
	runs, err := s.RestoreRuns(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 0 {
		t.Fatalf("a dry run left %d restore_runs rows, want 0", len(runs))
	}
}

func TestSkipPolicyIsIdempotent(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	doc := oneCodeDoc("i1", "idem-one")
	doc.Codes[0].Title = "First"

	res1, err := s.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicySkip, Fingerprint: fp, By: 1001, Now: at})
	if err != nil {
		t.Fatal(err)
	}
	if res1.CodesCreated != 1 || res1.CodesSkipped != 0 {
		t.Fatalf("first restore: %+v", res1)
	}
	res2, err := s.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicySkip, Fingerprint: fp, By: 1001, Now: at})
	if err != nil {
		t.Fatal(err)
	}
	if res2.CodesSkipped != 1 || res2.CodesCreated != 0 {
		t.Fatalf("second restore under skip: %+v", res2)
	}
	got, _ := s.CodeBySlug(ctx, "idem-one")
	if got.Title != "First" {
		t.Fatalf("skip changed the existing code's title to %q", got.Title)
	}
}

func TestOverwritePolicyReplaces(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	doc := oneCodeDoc("o1", "over-one")
	doc.Codes[0].Title = "First"
	if _, err := s.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicySkip, Fingerprint: fp, By: 1001, Now: at}); err != nil {
		t.Fatal(err)
	}

	doc2 := oneCodeDoc("o1", "over-one")
	doc2.Codes[0].Title = "Second"
	res, err := s.Restore(ctx, doc2, store.RestoreOptions{Policy: store.PolicyOverwrite, Fingerprint: fp, By: 1001, Now: at})
	if err != nil {
		t.Fatal(err)
	}
	if res.CodesOverwritten != 1 {
		t.Fatalf("overwritten = %d, want 1: %+v", res.CodesOverwritten, res)
	}
	got, _ := s.CodeBySlug(ctx, "over-one")
	if got.Title != "Second" {
		t.Fatalf("title = %q, want Second", got.Title)
	}
}

func TestAFileFromAnotherInstanceStillLandsOnlyHere(t *testing.T) {
	a := open(t, "inst_A")
	b := openSecond(t, "inst_B")
	ctx := context.Background()
	doc := oneCodeDoc("x1", "cross-one")
	doc.Instance = "inst_B" // the file claims to be B's; RLS decides where it lands, not this field

	res, err := a.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicySkip, Fingerprint: fp, By: 1001, Now: at})
	if err != nil {
		t.Fatal(err)
	}
	if res.SameInstance {
		t.Fatal("SameInstance should be false: the file claims inst_B while the connection is inst_A")
	}
	if _, err := a.CodeBySlug(ctx, "cross-one"); err != nil {
		t.Fatalf("the code did not land in inst_A: %v", err)
	}
	if _, err := b.CodeBySlug(ctx, "cross-one"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("the code leaked into inst_B because the file said it came from there")
	}
}

func TestIncludeAdminsOffLeavesAdminsUntouched(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	if err := s.EnsureOwner(ctx, 1001); err != nil {
		t.Fatal(err)
	}

	doc := oneCodeDoc("a1", "adm-one")
	doc.Admins = []json.RawMessage{mustJSON(t, backup.Admin{TelegramID: 5555, ManageCodes: true})}

	res, err := s.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicySkip, Fingerprint: fp, By: 1001, Now: at, IncludeAdmins: false})
	if err != nil {
		t.Fatal(err)
	}
	if res.AdminsSet != 0 {
		t.Fatalf("AdminsSet = %d, want 0 when IncludeAdmins is off", res.AdminsSet)
	}
	if _, err := s.Admin(ctx, 5555); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("an admin from the file appeared although IncludeAdmins was off")
	}
}

func TestV1FormatRestoresCodesButNoAdmins(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	doc := &backup.Doc{
		Header: backup.Header{Format: backup.Format1, Instance: "old-panel"},
		Admins: []json.RawMessage{mustJSON(t, map[string]any{"telegram_id": 9999, "is_owner": false})},
		Codes:  []backup.Code{{ID: "v1", Slug: "v1-one", Title: "V1", Enabled: true}},
	}
	res, err := s.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicySkip, Fingerprint: fp, By: 1001, Now: at, IncludeAdmins: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.CodesCreated != 1 {
		t.Fatalf("v1 codes: created = %d, want 1", res.CodesCreated)
	}
	if res.AdminsSet != 0 {
		t.Fatalf("v1 admins were restored: AdminsSet = %d, want 0 (an admin list is never guessed at)", res.AdminsSet)
	}
	if _, err := s.CodeBySlug(ctx, "v1-one"); err != nil {
		t.Fatalf("v1 code missing: %v", err)
	}
	if _, err := s.Admin(ctx, 9999); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("a v1 admin row was restored")
	}
}

func TestInvalidCodeIsReportedNotFatalToTheRun(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	doc := &backup.Doc{
		Header: backup.Header{Format: backup.Format2},
		Codes: []backup.Code{
			{ID: "bad", Slug: "BAD SLUG!", Title: "Bad", Enabled: true}, // not a legal slug
			{ID: "good", Slug: "good-one", Title: "Good", Enabled: true},
		},
	}
	res, err := s.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicySkip, Fingerprint: fp, By: 1001, Now: at})
	if err != nil {
		t.Fatal(err)
	}
	if res.CodesInvalid != 1 || res.CodesCreated != 1 {
		t.Fatalf("invalid=%d created=%d, want 1 and 1: %+v", res.CodesInvalid, res.CodesCreated, res)
	}
	if len(res.Problems) != 1 || res.Problems[0].Kind != "code" {
		t.Fatalf("problems = %+v", res.Problems)
	}
	if _, err := s.CodeBySlug(ctx, "good-one"); err != nil {
		t.Fatal("a later valid code must still be restored after an earlier bad one in the same file")
	}
}

// A callback button carries the code id, so a restored id that is long or has
// odd characters is replaced by a fresh short one; a plain one is kept.
func TestRestoreKeepsOnlyIDsSafeForCallbackData(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	for _, c := range []struct {
		id, slug string
		keep     bool
	}{
		{"keep-me_1", "id-keep", true},
		{"c0123456789abcdef", "id-hex", true},
		{"a:b", "id-colon", false},
		{"with space", "id-space", false},
		{"é-id", "id-unicode", false},
		{"x123456789012345678901234567890123", "id-33", false}, // 34 chars
	} {
		doc := oneCodeDoc(c.id, c.slug)
		if _, err := s.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicySkip, Fingerprint: fp, By: 1001, Now: at}); err != nil {
			t.Fatal(err)
		}
		got, err := s.CodeBySlug(ctx, code.Slug(c.slug))
		if err != nil {
			t.Fatal(err)
		}
		if kept := string(got.ID) == c.id; kept != c.keep {
			t.Errorf("id %q: kept=%v, want %v (stored as %q)", c.id, kept, c.keep, got.ID)
		}
		if !c.keep && !regexp.MustCompile(`^c[0-9a-f]{16}$`).MatchString(string(got.ID)) {
			t.Errorf("id %q replaced by %q, want c+16 hex", c.id, got.ID)
		}
	}
}

func TestRestoreAutoDeleteDefaultsAcrossVersions(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	check := func(want int) {
		t.Helper()
		got, err := s.DeliverySettings(ctx)
		if err != nil || got.DefaultAutoDeleteSeconds != want {
			t.Fatalf("default = %d (%v), want %d seconds", got.DefaultAutoDeleteSeconds, err, want)
		}
	}
	check(30)
	fresh := s.ApplyNewCodeDefaults(ctx, newCode(t, "fresh", "fresh", "Fresh"))
	if fresh.Gates.AutoDeleteAfter != 30*time.Second {
		t.Fatalf("fresh code delay = %v", fresh.Gates.AutoDeleteAfter)
	}
	if err := s.SaveCode(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	for minutes, want := range map[string]int{"0": 0, "7": 420} {
		if err := s.SetSetting(ctx, store.SettingDefaultAutoDel, minutes); err != nil {
			t.Fatal(err)
		}
		check(want)
	}
	if err := s.SaveDeliverySettings(ctx, code.DeliverySettings{DefaultAutoDeleteSeconds: 31}); err != nil {
		t.Fatal(err)
	}
	check(31)
	if legacy, err := s.Setting(ctx, store.SettingDefaultAutoDel); err != nil || legacy != "1" {
		t.Fatalf("rollback projection = %q (%v)", legacy, err)
	}

	var raw bytes.Buffer
	if _, err := s.WriteBackup(ctx, &raw, store.BackupMeta{Instance: "inst_A", Fingerprint: fp, By: 1001, Now: at}); err != nil {
		t.Fatal(err)
	}
	exported, err := backup.Parse(&raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(exported.Codes) != 1 || exported.Codes[0].AutoDelete() != 30 {
		t.Fatalf("backup lost the code delay: %+v", exported.Codes)
	}
	if exported.Settings[store.SettingDefaultAutoDelSeconds] != "31" {
		t.Fatalf("backup lost seconds: %v", exported.Settings)
	}

	legacy := oneCodeDoc("legacy1", "legacy")
	legacy.Header.Format = backup.Format1
	legacy.Codes[0].AutoDeleteMinute = 2
	legacy.Settings = map[string]string{store.SettingDefaultAutoDel: "1"}
	for _, tc := range []struct {
		doc    *backup.Doc
		policy store.Policy
		want   int
	}{
		{legacy, store.PolicySkip, 31},
		{legacy, store.PolicyOverwrite, 60},
		{exported, store.PolicyOverwrite, 31},
	} {
		if _, err := s.Restore(ctx, tc.doc, store.RestoreOptions{Policy: tc.policy, Fingerprint: fp, By: 1001, Now: at}); err != nil {
			t.Fatal(err)
		}
		check(tc.want)
	}
	got, err := s.CodeBySlug(ctx, "legacy")
	if err != nil || got.Gates.AutoDeleteAfter != 2*time.Minute {
		t.Fatalf("legacy code delay = %v (%v)", got.Gates.AutoDeleteAfter, err)
	}

	// Saving the same projected value with the old binary is still an edit.
	if err := s.SetSetting(ctx, store.SettingDefaultAutoDel, "1"); err != nil {
		t.Fatal(err)
	}
	check(60)
	raw.Reset()
	if _, err := s.WriteBackup(ctx, &raw, store.BackupMeta{Instance: "inst_A", Fingerprint: fp, By: 1001, Now: at}); err != nil {
		t.Fatal(err)
	}
	exported, err = backup.Parse(&raw)
	if err != nil {
		t.Fatal(err)
	}
	if _, found := exported.Settings[store.SettingDefaultAutoDelSeconds]; found {
		t.Fatal("backup can revive the superseded seconds value")
	}
}

// A backup restored while the storage channel is off (or set to another chat)
// must still keep the references: they are the only pointer to the files, and
// pointing the channel at the right chat later makes them work again.
func TestRestoreKeepsReferencesEvenWhenTheStorageChannelIsOffOrElsewhere(t *testing.T) {
	for _, chat := range []int64{0, -8888} {
		s := open(t, "inst_A")
		ctx := context.Background()
		if chat != 0 {
			if err := s.SetStorageChat(ctx, chat); err != nil {
				t.Fatal(err)
			}
		}
		doc := &backup.Doc{
			Header: backup.Header{Format: backup.Format2, TokenFingerprint: otherFP},
			Codes: []backup.Code{{ID: "k1", Slug: "k-one", Title: "K", Enabled: true,
				Items: []backup.Item{{Position: 0, Kind: "document", FileID: "F1", FileUniqueID: "U1", TokenFingerprint: otherFP,
					StorageChatID: -7001, StorageMessageID: 42}}}},
		}
		res, err := s.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicySkip, Fingerprint: fp, By: 1001, Now: at})
		if err != nil {
			t.Fatal(err)
		}
		if res.RefsDropped != 0 || res.RefsElsewhere != 1 {
			t.Fatalf("chat %d: refs dropped=%d elsewhere=%d, want 0 and 1", chat, res.RefsDropped, res.RefsElsewhere)
		}
		got, _ := s.CodeBySlug(ctx, "k-one")
		if got.Items[0].Storage.ChatID != -7001 || got.Items[0].Storage.MessageID != 42 {
			t.Fatalf("chat %d: the reference was thrown away: %+v", chat, got.Items[0].Storage)
		}
		// Not deliverable yet, and the preview must say so.
		if res.ItemsStale != 1 {
			t.Fatalf("chat %d: stale=%d, want 1 until the channel matches", chat, res.ItemsStale)
		}
	}
}

// Overwrite replaces a code's items with the file's; an item the file knows no
// copy of must not lose the copy this instance already has of the same file.
func TestOverwriteKeepsAnExistingCopyTheFileDoesNotKnowAbout(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	if err := s.SetStorageChat(ctx, -7001); err != nil {
		t.Fatal(err)
	}
	doc := &backup.Doc{Header: backup.Header{Format: backup.Format2}, Codes: []backup.Code{{ID: "w1", Slug: "w-one", Title: "W", Enabled: true,
		Items: []backup.Item{{Position: 0, Kind: "document", FileID: "F1", FileUniqueID: "U1", TokenFingerprint: fp}}}}}
	if _, err := s.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicySkip, Fingerprint: fp, By: 1001, Now: at}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetItemStorage(ctx, "w1", 0, -7001, 77); err != nil {
		t.Fatal(err)
	}
	// The same file, taken before the copy existed, restored over it.
	if _, err := s.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicyOverwrite, Fingerprint: fp, By: 1001, Now: at}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.CodeBySlug(ctx, "w-one")
	if got.Items[0].Storage.MessageID != 77 {
		t.Fatalf("overwrite destroyed the existing storage copy: %+v", got.Items[0].Storage)
	}
}
