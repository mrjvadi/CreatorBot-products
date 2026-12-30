package store_test

import (
	"errors"
	"testing"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/guardian/internal/testdb"
	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/pgstore"
	"github.com/mrjvadi/products/kit/promoplan"
	"github.com/mrjvadi/products/kit/secretbox"
)

func TestThePairingTableIsTheOneTheKitExpects(t *testing.T) {
	link.AssertSchema(t, open(t, testdb.New(t), "inst_A").Pool())
}

func TestPairingsOfTwoInstancesStayApart(t *testing.T) {
	db := testdb.New(t)
	a, b := open(t, db, "inst_A"), open(t, db, "inst_B")
	box, err := secretbox.New(hexKey)
	if err != nil {
		t.Fatal(err)
	}
	la, lb := link.NewPGStore(a.Pool(), box), link.NewPGStore(b.Pool(), box)
	key, _ := linkv1.NewKey()
	peer := link.NewPair{Address: link.AddressOf("member-1"), Product: "member", Username: "member_bot"}
	if _, err := la.Put(t.Context(), peer, link.Issued{KeyID: 1, Key: key}); err != nil {
		t.Fatal(err)
	}
	if ps, err := lb.List(t.Context()); err != nil || len(ps) != 0 {
		t.Fatalf("B sees A's pairing: %v %v", ps, err)
	}
	if _, err := lb.Get(t.Context(), peer.Address); !errors.Is(err, pgstore.ErrNotFound) {
		t.Fatalf("B reads A's pairing: %v", err)
	}
	if err := lb.Delete(t.Context(), peer.Address); !errors.Is(err, pgstore.ErrNotFound) {
		t.Fatalf("B deletes A's pairing: %v", err)
	}
}

func TestThePromoPlanTableIsTheOneTheKitExpects(t *testing.T) {
	promoplan.AssertSchema(t, open(t, testdb.New(t), "inst_A").Pool())
}
