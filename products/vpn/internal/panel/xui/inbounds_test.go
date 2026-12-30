package xui_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
)

func TestXUISetInboundsAttachesAndNeverDetaches(t *testing.T) {
	srv := paneltest.NewXUI("a", "b")
	srv.Modern, srv.Count = true, 3
	p := severalInbounds(t, srv)
	if _, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "bob_02", Inbounds: []string{"1"}}); err != nil {
		t.Fatal(err)
	}
	id := srv.Client("bob_02")["id"]
	for _, step := range []struct {
		refs []string
		want []int
	}{
		{[]string{"1", "3"}, []int{1, 3}},
		{[]string{"1", "2", "3"}, []int{1, 3, 2}},
		{[]string{"2"}, []int{1, 3, 2}}, // taking away is not done on 3x-ui
	} {
		if err := p.SetInbounds(t.Context(), "bob_02", step.refs); err != nil {
			t.Fatal(err)
		}
		if got := srv.Inbounds("bob_02"); !slices.Equal(got, step.want) {
			t.Fatalf("%v: inbounds %v, want %v", step.refs, got, step.want)
		}
	}
	if after := srv.Client("bob_02")["id"]; after != id || id == nil {
		t.Fatalf("client id %v became %v", id, after)
	}
	if err := p.SetInbounds(t.Context(), "nobody", []string{"1"}); !errors.Is(err, panel.ErrNotFound) {
		t.Fatalf("missing account: %v", err)
	}
}

func TestXUISetInboundsOnAnOldVersionIsUnsupported(t *testing.T) {
	srv := paneltest.NewXUI("a", "b")
	srv.Modern, srv.Count = false, 3
	p := severalInbounds(t, srv)
	if _, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "bob_02", Inbounds: []string{"1"}}); err != nil {
		t.Fatal(err)
	}
	if err := p.SetInbounds(t.Context(), "bob_02", []string{"1", "2"}); !errors.Is(err, panel.ErrUnsupported) {
		t.Fatalf("err = %v, want unsupported", err)
	}
	if got := srv.Inbounds("bob_02"); !slices.Equal(got, []int{1}) {
		t.Fatalf("inbounds %v", got)
	}
}
