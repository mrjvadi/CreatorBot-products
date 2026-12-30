package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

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
