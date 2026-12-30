package apitoken_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/apitoken"
)

func TestATokenIsLongRandomAndOnlyItsHashIsNeeded(t *testing.T) {
	a, shown, hash, err := apitoken.New()
	b, _, _, _ := apitoken.New()
	if err != nil || a == b || !apitoken.WellFormed(a) || !strings.HasPrefix(a, shown) || len(shown) > 16 {
		t.Fatal(a, shown, err)
	}
	if !bytes.Equal(hash, apitoken.Hash(a)) || bytes.Contains(hash, []byte(a)) || len(hash) != 32 {
		t.Fatal("hash")
	}
	for _, bad := range []string{"", "vpn_", a + "x", "xxx_" + a[4:]} {
		if apitoken.WellFormed(bad) {
			t.Error("accepted", bad)
		}
	}
}

func TestATokenNeverDoesMoreThanItsCreator(t *testing.T) {
	creator := admin.Admin{TelegramID: 5, Perms: admin.Perms{Users: true, Stats: true}}
	if apitoken.May(creator, []string{"panels"}) || apitoken.May(creator, nil) || apitoken.May(admin.Admin{IsOwner: true}, []string{"admins"}) {
		t.Fatal("gave too much")
	}
	got := apitoken.Act(creator, []string{"users", "payments"}, false)
	if !got.Can(admin.Users) || got.Can(admin.Payments) || got.Can(admin.Stats) || got.IsOwner || admin.ReadOnly(got) {
		t.Fatalf("%+v", got)
	}
	creator.Perms.ReadOnly = true
	if !admin.ReadOnly(apitoken.Act(creator, []string{"users"}, false)) {
		t.Fatal("a read-only creator's token writes")
	}
	if apitoken.Act(admin.Admin{TelegramID: 5}, []string{"users"}, false).Can(admin.Users) {
		t.Fatal("a stripped creator's token still works")
	}
}
