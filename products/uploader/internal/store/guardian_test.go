package store_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

func gkeyBytes(fill byte) []byte { return bytes.Repeat([]byte{fill}, 32) }

func cleanGuardians(t *testing.T) {
	t.Helper()
	_, owner := dsns(t)
	ctx := context.Background()
	c, err := pgx.Connect(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	for _, inst := range []string{"inst_A", "inst_B"} {
		_, _ = c.Exec(ctx, `select set_config('uploader.instance', $1, false)`, inst)
		if _, err := c.Exec(ctx, `delete from guardian_links`); err != nil {
			t.Fatal(err)
		}
	}
}

// rawRow reads the stored columns as the owner, to see what is at rest.
func rawRow(t *testing.T, inst, name string) (sealed, plain []byte) {
	t.Helper()
	_, owner := dsns(t)
	ctx := context.Background()
	c, err := pgx.Connect(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	_, _ = c.Exec(ctx, `select set_config('uploader.instance', $1, false)`, inst)
	if err := c.QueryRow(ctx, `select key_sealed, key_plain from guardian_links where guardian_username = $1`, name).Scan(&sealed, &plain); err != nil {
		t.Fatal(err)
	}
	return
}

func TestGuardianKeyIsStoredPlainWithoutAHostKeyAndSealedWith(t *testing.T) {
	s := open(t, "inst_A")
	cleanGuardians(t)
	ctx := context.Background()
	key := gkeyBytes(0x5A)

	// No host encryption key: the pairing still works, the key sits in its own row.
	if _, err := s.PutGuardian(ctx, store.GuardianPut{Username: "myguardbot", KeyID: 4, Key: key, Target: "upbot"}); err != nil {
		t.Fatal(err)
	}
	sealed, plain := rawRow(t, "inst_A", "myguardbot")
	if sealed != nil || !bytes.Equal(plain, key) {
		t.Fatalf("without a box the key is plain: sealed=%v plain=%x", sealed != nil, plain)
	}
	ks, err := s.GuardianKeys(ctx)
	if err != nil || len(ks) != 1 || !ks[0].Usable || !bytes.Equal(ks[0].Key[:], key) {
		t.Fatalf("%v %+v", err, ks)
	}

	// With a box: re-pairing seals it and nothing plain is left behind.
	box, err := secretbox.New(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	s.SetSecretBox(box)
	if _, err := s.PutGuardian(ctx, store.GuardianPut{Username: "myguardbot", KeyID: 5, Key: key, Target: "upbot"}); err != nil {
		t.Fatal(err)
	}
	sealed, plain = rawRow(t, "inst_A", "myguardbot")
	if plain != nil || len(sealed) == 0 || bytes.Contains(sealed, key) {
		t.Fatalf("with a box the key is sealed: sealed=%d plain=%v", len(sealed), plain != nil)
	}
	if ks, _ = s.GuardianKeys(ctx); len(ks) != 1 || !ks[0].Usable || ks[0].KeyID != 5 || !bytes.Equal(ks[0].Key[:], key) {
		t.Fatalf("%+v", ks)
	}

	// The host key is lost: the connection is reported unusable (never a
	// wrong key), and the lists still work.
	s.SetSecretBox(nil)
	if ks, _ = s.GuardianKeys(ctx); len(ks) != 1 || ks[0].Usable {
		t.Fatalf("a sealed key without the box is unusable: %+v", ks)
	}
	if ls, err := s.Guardians(ctx); err != nil || len(ls) != 1 {
		t.Fatalf("%v %+v", err, ls)
	}
}

func TestGuardianPutIsIdempotentAndKeepsSettingsWhenAbsent(t *testing.T) {
	s := open(t, "inst_A")
	cleanGuardians(t)
	ctx := context.Background()
	only, no := store.GuardianOnly, false
	if _, err := s.PutGuardian(ctx, store.GuardianPut{Username: "MyGuardBot", KeyID: 1, Key: gkeyBytes(1), Mode: &only, CheckLocks: &no}); err != nil {
		t.Fatal(err)
	}
	l, err := s.PutGuardian(ctx, store.GuardianPut{Username: "@myguardbot", KeyID: 9, Key: gkeyBytes(2)})
	if err != nil || l.KeyID != 9 || l.Mode != store.GuardianOnly || l.CheckLocks {
		t.Fatalf("%v %+v", err, l)
	}
	if ls, _ := s.Guardians(ctx); len(ls) != 1 {
		t.Fatalf("one guardian, got %+v", ls)
	}
	// A fresh connection gets the defaults.
	l, err = s.PutGuardian(ctx, store.GuardianPut{Username: "otherguardbot", KeyID: 1, Key: gkeyBytes(3)})
	if err != nil || l.Mode != store.GuardianBoth || !l.CheckLocks {
		t.Fatalf("%v %+v", err, l)
	}
	both := store.GuardianBoth
	if l, err = s.PatchGuardian(ctx, "otherguardbot", &both, &no); err != nil || l.CheckLocks {
		t.Fatalf("%v %+v", err, l)
	}
	if _, err := s.PatchGuardian(ctx, "ghostbot", &both, nil); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("patch of nothing: %v", err)
	}
	if err := s.DeleteGuardian(ctx, "ghostbot"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete of nothing: %v", err)
	}
}

func TestGuardianRefusesBadInputAndTooMany(t *testing.T) {
	s := open(t, "inst_A")
	cleanGuardians(t)
	ctx := context.Background()
	bad := "strict"
	for name, in := range map[string]store.GuardianPut{
		"name":   {Username: "x", KeyID: 1, Key: gkeyBytes(1)},
		"id":     {Username: "myguardbot", KeyID: 65536, Key: gkeyBytes(1)},
		"key":    {Username: "myguardbot", KeyID: 1, Key: []byte("short")},
		"mode":   {Username: "myguardbot", KeyID: 1, Key: gkeyBytes(1), Mode: &bad},
		"id < 0": {Username: "myguardbot", KeyID: -1, Key: gkeyBytes(1)},
	} {
		if _, err := s.PutGuardian(ctx, in); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for i := 0; i < store.MaxGuardians; i++ {
		if _, err := s.PutGuardian(ctx, store.GuardianPut{Username: "guardbot" + string(rune('a'+i)), KeyID: i, Key: gkeyBytes(1)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.PutGuardian(ctx, store.GuardianPut{Username: "onetoomanybot", KeyID: 1, Key: gkeyBytes(1)}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("over the cap: %v", err)
	}
	// Re-keying one that exists is not "one more".
	if _, err := s.PutGuardian(ctx, store.GuardianPut{Username: "guardbota", KeyID: 2, Key: gkeyBytes(1)}); err != nil {
		t.Fatal(err)
	}
}

func TestGuardianLinksAreInstanceIsolated(t *testing.T) {
	a := open(t, "inst_A")
	b := openSecond(t, "inst_B")
	cleanGuardians(t)
	ctx := context.Background()
	if _, err := a.PutGuardian(ctx, store.GuardianPut{Username: "myguardbot", KeyID: 1, Key: gkeyBytes(1)}); err != nil {
		t.Fatal(err)
	}
	if ls, _ := b.Guardians(ctx); len(ls) != 0 {
		t.Fatalf("B saw A's guardian: %+v", ls)
	}
	if ks, _ := b.GuardianKeys(ctx); len(ks) != 0 {
		t.Fatalf("B saw A's key: %+v", ks)
	}
	if err := b.DeleteGuardian(ctx, "myguardbot"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B deleted A's guardian: %v", err)
	}
	if _, err := b.PutGuardian(ctx, store.GuardianPut{Username: "myguardbot", KeyID: 2, Key: gkeyBytes(2)}); err != nil {
		t.Fatal(err) // the same name is free in B
	}
	if ks, _ := a.GuardianKeys(ctx); len(ks) != 1 || ks[0].KeyID != 1 {
		t.Fatalf("B's pairing changed A's: %+v", ks)
	}
}

func TestReservedGT1SlugsAreRefusedForNewCodesAndRenames(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	c := newCode(t, "g1", "gt1new", "x")
	if err := s.SaveCode(ctx, c); !errors.Is(err, store.ErrInvalid) || !errors.Is(err, code.ErrReservedSlug) {
		t.Fatalf("creating gt1new: %v", err)
	}
	ok := newCode(t, "g2", "fine", "x")
	if err := s.SaveCode(ctx, ok); err != nil {
		t.Fatal(err)
	}
	if err := s.RenameCode(ctx, "g2", "gt1fine"); !errors.Is(err, code.ErrReservedSlug) {
		t.Fatalf("rename: %v", err)
	}
	if _, err := s.NextFreeSlug(ctx, "gt1-"); !errors.Is(err, code.ErrReservedSlug) {
		t.Fatalf("random slug with a reserved prefix: %v", err)
	}
	if err := s.SaveCode(ctx, ok); err != nil { // untouched
		t.Fatal(err)
	}
}
