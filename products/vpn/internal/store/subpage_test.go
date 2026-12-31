package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

func TestPageTokenIsMadeOnceFoundByItselfAndDiesWithRotationRevokeAndRemoval(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	a, b := open(t, db, "inst_A"), open(t, db, "inst_B")
	p, _ := a.CreatePanel(ctx, input("a"))
	if _, _, err := a.EnsureUser(ctx, 7, "u"); err != nil {
		t.Fatal(err)
	}
	v, _, err := a.CreateService(ctx, store.NewService{UserID: 7, ProductTitle: "p", Currency: "IRT", PanelID: p.ID, Username: "tok_0001", Status: store.SvcActive, SubURL: "https://x.example/sub/1"})
	if err != nil {
		t.Fatal(err)
	}
	// concurrent first opens all see one token
	toks := make([]string, 12)
	var wg sync.WaitGroup
	for i := range toks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var err error
			if toks[i], err = a.SubToken(ctx, v.ID); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	for _, tk := range toks {
		if tk != toks[0] || !store.ValidToken(tk) {
			t.Fatalf("tokens differ or are malformed: %v", toks)
		}
	}
	got, err := a.ServiceBySubToken(ctx, toks[0])
	if err != nil || got.ID != v.ID {
		t.Fatalf("%v %v", got.ID, err)
	}
	// another instance never finds it
	if _, err := b.ServiceBySubToken(ctx, toks[0]); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-instance: %v", err)
	}
	if _, err := a.ServiceBySubToken(ctx, "short"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	// rotate: the old one is dead, the new one lives
	fresh, err := a.RotateSubToken(ctx, v.ID)
	if err != nil || fresh == toks[0] {
		t.Fatalf("%v", err)
	}
	if _, err := a.ServiceBySubToken(ctx, toks[0]); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("old token still works")
	}
	// «new sub link» (revoke) rotates it too
	if err := a.RecordRevoked(ctx, v.ID, "https://x.example/sub/2", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ServiceBySubToken(ctx, fresh); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("token survived the revoke")
	}
	cur, _ := a.SubToken(ctx, v.ID)
	if cur == fresh {
		t.Fatal("token not replaced")
	}
	// a removed service has no page
	z := store.SvcRemoved
	if err := a.ApplyServiceChange(ctx, v.ID, store.ServiceChange{Status: z}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ServiceBySubToken(ctx, cur); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("removed service still has a page")
	}
	if _, err := a.RotateSubToken(ctx, v.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestSubPageDefaultsSaveKeepsLogoAndIsPerInstance(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	a, b := open(t, db, "inst_A"), open(t, db, "inst_B")
	d, err := a.SubPage(ctx)
	if err != nil || d.Look != store.LookLight || d.Brand != "" || d.Logo != nil {
		t.Fatalf("%+v %v", d, err)
	}
	if err := a.SaveSubPage(ctx, store.SubPage{Brand: "Acme", Look: store.LookNight, Accent: "#aabbcc", Logo: []byte("L1")}, false); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveSubPage(ctx, store.SubPage{Brand: "Acme2", Look: store.LookCustom, Background: "#000000", Foreground: "#ffffff"}, true); err != nil {
		t.Fatal(err)
	}
	g, _ := a.SubPage(ctx)
	if g.Brand != "Acme2" || g.Look != store.LookCustom || string(g.Logo) != "L1" || g.Accent != "" {
		t.Fatalf("%+v", g)
	}
	if o, _ := b.SubPage(ctx); o.Brand != "" || o.Logo != nil {
		t.Fatalf("another instance sees %+v", o)
	}
	if err := a.SaveSubPage(ctx, store.SubPage{Look: store.LookLight}, false); err != nil {
		t.Fatal(err)
	}
	if g, _ := a.SubPage(ctx); g.Logo != nil {
		t.Fatal("logo not removed")
	}
	// the database refuses what the API should have refused
	for _, bad := range []store.SubPage{{Look: "neon"}, {Look: "light", Accent: "red"}, {Look: "light", Logo: make([]byte, 307201)}} {
		if err := a.SaveSubPage(ctx, bad, false); err == nil {
			t.Errorf("accepted %+v", bad.Look)
		}
	}
}

// A legacy plaintext token keeps working, is sealed and hashed by the
// backfill, and no plaintext remains in the database afterwards.
func TestLegacyPlaintextTokenIsMigratedAndKeepsWorking(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	a := open(t, db, "inst_A")
	p, _ := a.CreatePanel(ctx, input("a"))
	if _, _, err := a.EnsureUser(ctx, 7, "u"); err != nil {
		t.Fatal(err)
	}
	v, _, err := a.CreateService(ctx, store.NewService{UserID: 7, ProductTitle: "p", Currency: "IRT", PanelID: p.ID, Username: "tok_legacy", Status: store.SvcActive, SubURL: "https://x.example/sub/1"})
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := store.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	owner, err := pgx.Connect(ctx, db.OwnerDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close(ctx)
	if _, err := owner.Exec(ctx, `update services set sub_token = $1, sub_token_hash = null, sub_token_sealed = null where id = $2`, legacy, v.ID); err != nil {
		t.Fatal(err)
	}
	// The old link works before the backfill and migrates on read.
	got, err := a.ServiceBySubToken(ctx, legacy)
	if err != nil || got.ID != v.ID {
		t.Fatalf("legacy lookup: %v %v", got.ID, err)
	}
	if n, err := a.MigrateSubTokens(ctx); err != nil || n != 0 {
		t.Fatalf("backfill after read-migration: %d %v", n, err)
	}
	var plain int
	if err := owner.QueryRow(ctx, `select count(*) from services where sub_token is not null`).Scan(&plain); err != nil || plain != 0 {
		t.Fatalf("plaintext rows: %d %v", plain, err)
	}
	// Display and lookup still agree after migration.
	shown, err := a.SubToken(ctx, v.ID)
	if err != nil || shown != legacy {
		t.Fatalf("shown %q err %v", shown, err)
	}
	if got, err := a.ServiceBySubToken(ctx, legacy); err != nil || got.ID != v.ID {
		t.Fatalf("lookup after migration: %v %v", got.ID, err)
	}
}
