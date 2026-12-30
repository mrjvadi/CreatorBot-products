package marzneshin_test

import (
	"errors"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/marzneshin"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
)

func TestMarzneshinSetInbounds(t *testing.T) {
	srv := paneltest.NewMarzneshin("a", "b")
	rec := &paneltest.Recorder{Inner: srv.Handler()}
	ts := httptest.NewServer(rec)
	defer ts.Close()
	p, err := marzneshin.New(panel.Config{Kind: panel.KindMarzneshin, BaseURL: ts.URL, Username: "a", Password: "b"})
	if err != nil {
		t.Fatal(err)
	}
	made, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "bob_02", Inbounds: []string{"1"}})
	if err != nil {
		t.Fatal(err)
	}
	rec.Take()

	// Only the list is written: keys and the link stay the panel's.
	for _, step := range []struct {
		refs []string
		sent string
	}{
		{[]string{"1", "2"}, `PUT /api/users/bob_02 {"service_ids":[1,2]}`},
		{[]string{"2"}, `PUT /api/users/bob_02 {"service_ids":[2]}`},
	} {
		if err := p.SetInbounds(t.Context(), "bob_02", step.refs); err != nil {
			t.Fatal(err)
		}
		if got := rec.Take(); !slices.Equal(got, []string{step.sent}) {
			t.Fatalf("sent %q, want %q", got, step.sent)
		}
	}
	after, err := p.GetUser(t.Context(), "bob_02")
	if err != nil || after.SubURL != made.SubURL || !slices.Equal(after.Links, made.Links) {
		t.Fatalf("the customer's link changed: %+v, %+v (%v)", made, after, err)
	}
	if err := p.SetInbounds(t.Context(), "nobody", []string{"1"}); !errors.Is(err, panel.ErrNotFound) {
		t.Fatalf("missing account: %v", err)
	}
}
