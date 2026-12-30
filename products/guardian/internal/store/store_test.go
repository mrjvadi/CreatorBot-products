package store_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/guardian/internal/admin"
	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/guardian/internal/testdb"
	"github.com/mrjvadi/products/kit/admins"
	"github.com/mrjvadi/products/kit/joinlink"
	"github.com/mrjvadi/products/kit/secretbox"
)

const hexKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

func open(t *testing.T, db testdb.DB, inst string) *store.Store {
	t.Helper()
	s, err := store.Open(context.Background(), db.AppDSN, inst)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestUsersBansAdmins(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	u, err := s.TouchUser(ctx, 42)
	if err != nil || u.Banned || u.Verified {
		t.Fatal(u, err)
	}
	if err := s.SetVerified(ctx, 42); err != nil {
		t.Fatal(err)
	}
	if err := s.Ban(ctx, 42, 1, "spam"); err != nil {
		t.Fatal(err)
	}
	u, _ = s.TouchUser(ctx, 42)
	if !u.Banned || !u.Verified || u.BanReason != "spam" {
		t.Fatal(u)
	}
	// banning someone who never came creates the row
	if err := s.Ban(ctx, 99, 1, ""); err != nil {
		t.Fatal(err)
	}
	us, total, err := s.ListUsers(ctx, store.UserFilter{BannedOnly: true})
	if err != nil || total != 2 || len(us) != 2 {
		t.Fatal(us, total, err)
	}
	us, total, _ = s.ListUsers(ctx, store.UserFilter{ID: 42})
	if total != 1 || us[0].TelegramID != 42 {
		t.Fatal(us)
	}
	if err := s.Unban(ctx, 42); err != nil {
		t.Fatal(err)
	}
	if u, _ = s.User(ctx, 42); u.Banned {
		t.Fatal("still banned")
	}
	tot, banned, _, err := s.UserCounts(ctx, time.Now())
	if err != nil || tot != 2 || banned != 1 {
		t.Fatal(tot, banned, err)
	}

	// admins: owner can't be demoted or removed
	if err := s.EnsureOwner(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ChangeAdmin(ctx, 7, 8, &admin.Perms{ManageLocks: true, ViewStats: true}); err != nil {
		t.Fatal(err)
	}
	a, _ := s.Admin(ctx, 8)
	if !a.Can(admin.ManageLocks) || a.Can(admin.ManageTexts) || a.IsOwner {
		t.Fatal(a)
	}
	if _, err := s.ChangeAdmin(ctx, 7, 7, &admin.Perms{}); !errors.Is(err, admins.ErrOwnerFixed) {
		t.Fatal(err)
	}
	if o, _ := s.Admin(ctx, 7); !o.IsOwner || !o.Perms.ManageAdmins {
		t.Fatal("owner demoted", o)
	}
	if _, err := s.ChangeAdmin(ctx, 7, 7, nil); !errors.Is(err, admins.ErrOwnerFixed) {
		t.Fatal("owner removed", err)
	}
	if _, err := s.ChangeAdmin(ctx, 7, 8, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Admin(ctx, 8); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestLocksSettingsStats(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	l1, err := s.AddLock(ctx, -1001, "Chan", own("https://t.me/chan"))
	if err != nil {
		t.Fatal(err)
	}
	l2, _ := s.AddLock(ctx, -1002, "", own(""))
	if l2.Position != l1.Position+1 {
		t.Fatal(l1, l2)
	}
	if _, err := s.AddLock(ctx, -1001, "", own("")); !errors.Is(err, store.ErrConflict) {
		t.Fatal(err)
	}
	if _, err := s.AddLock(ctx, -1003, "", own("javascript:x")); !errors.Is(err, store.ErrInvalid) {
		t.Fatal(err)
	}
	off := false
	if l, err := s.PatchLock(ctx, l1.ID, store.LockPatch{Active: &off}); err != nil || l.Active || l.Title != "Chan" {
		t.Fatal(l, err)
	}
	if err := s.DeleteLock(ctx, l2.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteLock(ctx, l2.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}

	_ = s.SetSetting(ctx, "k", "v")
	_ = s.SetSetting(ctx, "k", "v2")
	if v, _ := s.Setting(ctx, "k"); v != "v2" {
		t.Fatal(v)
	}
	_ = s.SetSetting(ctx, "k", "")
	if m, _ := s.Settings(ctx); len(m) != 0 {
		t.Fatal(m)
	}

	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 3; i++ {
		_ = s.Bump(ctx, store.KindEntered, "", 1, now)
	}
	_ = s.Bump(ctx, store.KindRefused, "join", 0, now)
	_ = s.Bump(ctx, store.KindEntered, "", 2, now.AddDate(0, 0, -20))
	st, err := s.Stats(ctx, 7, now)
	if err != nil || len(st) != 2 {
		t.Fatal(st, err)
	}
	if st[0].Kind != "entered" || st[0].N != 3 || st[1].Reason != "join" {
		t.Fatal(st)
	}
	if st, _ = s.Stats(ctx, 60, now); len(st) != 3 {
		t.Fatal("history is never dropped", st)
	}
}

func TestTargetsKeys(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	s := open(t, db, "inst_A")
	box, _ := secretbox.New(hexKey)

	if _, err := s.AddUploaderTarget(ctx, &secretbox.Box{}, "x", "@my_uploader_bot", "inst-up"); !errors.Is(err, secretbox.ErrNoKey) {
		t.Fatal("wrote a key without an encryption key:", err)
	}
	if _, err := s.AddUploaderTarget(ctx, box, "x", "bad name", "inst-up"); !errors.Is(err, store.ErrInvalid) {
		t.Fatal(err)
	}
	tg, err := s.AddUploaderTarget(ctx, box, "Main", "https://t.me/My_Uploader_Bot?start=x", "inst-up")
	if err != nil || tg.BotUsername != "my_uploader_bot" || tg.KeyID != 1 || !tg.Enabled || tg.Connected() || tg.Kind != store.TargetUploader {
		t.Fatal(tg, err)
	}
	if _, err := s.AddUploaderTarget(ctx, box, "dup", "my_uploader_bot", "inst-up2"); !errors.Is(err, store.ErrConflict) {
		t.Fatal(err)
	}
	_, k1, err := s.TargetKey(ctx, box, tg.ID)
	if err != nil {
		t.Fatal(err)
	}
	// at rest: not in the clear
	c, _ := pgx.Connect(ctx, db.OwnerDSN)
	defer c.Close(ctx)
	var sealed []byte
	_ = c.QueryRow(ctx, `select key_sealed from targets`).Scan(&sealed)
	if bytes.Contains(sealed, k1[:]) {
		t.Fatal("key stored in the clear")
	}
	// a wrong box key cannot open it
	other, _ := secretbox.New("ff" + hexKey[2:])
	if _, _, err := s.TargetKey(ctx, other, tg.ID); err == nil {
		t.Fatal("opened with the wrong key")
	}
	if err := s.MarkConnected(ctx, tg.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Target(ctx, tg.ID); !got.Connected() {
		t.Fatal("not connected after MarkConnected")
	}
	// rotate
	t2, err := s.RotateTarget(ctx, box, tg.ID)
	if err != nil || t2.KeyID != 2 || t2.RotatedAt == nil || t2.Connected() {
		t.Fatal(t2, err)
	}
	_, k2, err := s.TargetKey(ctx, box, tg.ID)
	if err != nil || k2 == k1 {
		t.Fatal("key not rotated", err)
	}
	// a row copied to another username does not open (aad)
	_, _ = c.Exec(ctx, `update targets set bot_username = 'moved_bot'`)
	if _, _, err := s.TargetKey(ctx, box, tg.ID); err == nil {
		t.Fatal("moved row opened")
	}
	_, _ = c.Exec(ctx, `update targets set bot_username = 'my_uploader_bot'`)
	if err := s.SetTargetEnabled(ctx, tg.ID, false); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Target(ctx, tg.ID); got.Enabled {
		t.Fatal("still enabled")
	}
	if err := s.DeleteTarget(ctx, tg.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Target(ctx, tg.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestOpenRequiresInstance(t *testing.T) {
	if _, err := store.Open(context.Background(), "postgres://x", ""); err == nil {
		t.Fatal("opened without an instance")
	}
}

func TestExternalAndCodes(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	box, _ := secretbox.New(hexKey)
	up, _ := s.AddUploaderTarget(ctx, box, "Up", "up_bot_one", "inst-up")
	ext, err := s.AddExternalTarget(ctx, "Other", "@some_other_bot")
	if err != nil || ext.Kind != store.TargetExternal || !ext.Connected() {
		t.Fatal(ext, err)
	}
	if _, _, err := s.TargetKey(ctx, box, ext.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("an external target has no key", err)
	}
	if _, err := s.RotateTarget(ctx, box, ext.ID); !errors.Is(err, store.ErrInvalid) {
		t.Fatal(err)
	}
	c, err := s.AddCode(ctx, up.ID, "my-file_1", "My file", "")
	if err != nil || len(c.Code) != 8 || c.Slug != "my-file_1" {
		t.Fatal(c, err)
	}
	if _, err := s.AddCode(ctx, up.ID, "Upper", "", ""); !errors.Is(err, store.ErrInvalid) {
		t.Fatal("uppercase uploader slug accepted", err)
	}
	if _, err := s.AddCode(ctx, up.ID, strings.Repeat("a", 38), "", ""); !errors.Is(err, store.ErrInvalid) {
		t.Fatal("too-long slug accepted", err)
	}
	if _, err := s.AddCode(ctx, ext.ID, "Ref_X", "", "promo-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddCode(ctx, ext.ID, "", "no param", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddCode(ctx, ext.ID, "x", "", "promo-1"); !errors.Is(err, store.ErrConflict) {
		t.Fatal(err)
	}
	if _, err := s.AddCode(ctx, ext.ID, "x", "", "a b"); !errors.Is(err, store.ErrInvalid) {
		t.Fatal(err)
	}
	got, tg, err := s.Resolve(ctx, " "+strings.ToUpper(c.Code))
	if err != nil || got.ID != c.ID || tg.ID != up.ID {
		t.Fatal(got, tg, err)
	}
	if _, _, err := s.Resolve(ctx, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if _, _, err := s.Resolve(ctx, "bad code!"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	_ = s.Hit(ctx, c.ID, false)
	_ = s.Hit(ctx, c.ID, false)
	_ = s.Hit(ctx, c.ID, true)
	got, _ = s.CodeByID(ctx, c.ID)
	if got.Entered != 2 || got.Sent != 1 {
		t.Fatal(got)
	}
	// K3: re-point, same guardian code
	slug := "other-file"
	p, err := s.PatchCode(ctx, c.ID, store.CodePatch{Slug: &slug})
	if err != nil || p.Code != c.Code || p.Slug != slug || p.UpdatedAt.Before(c.UpdatedAt) {
		t.Fatal(p, err)
	}
	// to an external target with a start parameter, and a bad one for an uploader
	p, err = s.PatchCode(ctx, c.ID, store.CodePatch{TargetID: &ext.ID})
	if err != nil || p.TargetID != ext.ID {
		t.Fatal(p, err)
	}
	bad := "Has Space"
	if _, err := s.PatchCode(ctx, c.ID, store.CodePatch{Slug: &bad}); !errors.Is(err, store.ErrInvalid) {
		t.Fatal(err)
	}
	// search: LIKE characters are literal
	if cs, n, _ := s.ListCodes(ctx, store.CodeFilter{Q: "%"}); n != 0 || len(cs) != 0 {
		t.Fatal("% matched everything", cs)
	}
	if _, n, _ := s.ListCodes(ctx, store.CodeFilter{Q: "promo"}); n != 1 {
		t.Fatal(n)
	}
	if _, n, _ := s.ListCodes(ctx, store.CodeFilter{TargetID: ext.ID}); n != 3 {
		t.Fatal(n)
	}
	// bulk: existing destinations keep their code
	cs, cr, err := s.AddCodes(ctx, up.ID, []store.BulkItem{{Slug: "aaa", Title: "A"}, {Slug: "bbb"}})
	if err != nil || len(cs) != 2 || !cr[0] || !cr[1] {
		t.Fatal(cs, cr, err)
	}
	cs2, cr2, _ := s.AddCodes(ctx, up.ID, []store.BulkItem{{Slug: "aaa"}, {Slug: "ccc"}})
	if cs2[0].ID != cs[0].ID || cr2[0] || !cr2[1] {
		t.Fatal(cs2, cr2)
	}
	// deleting a target removes its codes
	if err := s.DeleteTarget(ctx, up.ID); err != nil {
		t.Fatal(err)
	}
	if _, n, _ := s.ListCodes(ctx, store.CodeFilter{TargetID: up.ID}); n != 0 {
		t.Fatal(n)
	}
	if err := s.DeleteCode(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
}

// own is a lock link the admin gave.
func own(url string) joinlink.State { return joinlink.State{Source: joinlink.Own, URL: url} }
