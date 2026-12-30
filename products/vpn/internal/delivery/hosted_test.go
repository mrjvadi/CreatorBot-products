package delivery_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/delivery"
	"github.com/mrjvadi/products/vpn/internal/hostline"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const panelLine = "vless://id@panel.example.com:443?type=ws&security=tls#panel"

type hosts []hostline.Inbound

func (h hosts) ServiceHosts(context.Context, int64) ([]hostline.Inbound, error) { return h, nil }

type tokens struct{}

func (tokens) SubToken(context.Context, int64) (string, error) { return strings.Repeat("A", 32), nil }

var cdn = hosts{{Protocol: "vless", Network: "ws", Security: "tls", Port: 443,
	Hosts: []hostline.Host{{ID: 1, Remark: "cdn", Address: []string{"cdn.example.net"}, Enabled: true}}}}

func hostedAccount() (store.Service, *panel.User) {
	v := store.Service{ID: 1, Username: "u", SubURL: "https://panel.example.com/sub/x"}
	return v, &panel.User{SubURL: v.SubURL, Links: []string{panelLine}}
}

// The panel's own subscription link lacks our hosts: without a page of ours
// the customer gets the configs, with the hosts in them.
func TestWithHostsAndNoDomainTheConfigsAreSent(t *testing.T) {
	v, account := hostedAccount()
	r := &delivery.Resolver{Hosts: cdn}
	got := r.For(t.Context(), v, store.Panel{}, account)
	if got.Kind != delivery.Configs || len(got.Configs) != 1 || !strings.Contains(got.Configs[0], "@cdn.example.net:443") ||
		!strings.HasSuffix(got.Configs[0], "#cdn") {
		t.Fatalf("%+v", got)
	}
	if r.Address(t.Context(), v, store.Panel{}) != "" {
		t.Fatal("the panel's link must not be on the card")
	}
}

func TestWithHostsAndADomainOurPageIsSent(t *testing.T) {
	v, account := hostedAccount()
	r := &delivery.Resolver{Hosts: cdn, Tokens: tokens{}, PageOn: true, PublicURL: "https://shop.example.com"}
	got := r.For(t.Context(), v, store.Panel{}, account)
	if got.Kind != delivery.Page || !strings.HasPrefix(got.URL, "https://shop.example.com/") {
		t.Fatalf("%+v", got)
	}
}

func TestWithoutHostsThePanelsLinkIsSentAsBefore(t *testing.T) {
	v, account := hostedAccount()
	r := &delivery.Resolver{Hosts: hosts(nil)}
	got := r.For(t.Context(), v, store.Panel{}, account)
	if got.Kind != delivery.Subscription || got.URL != v.SubURL {
		t.Fatalf("%+v", got)
	}
	lines, hosted := r.Lines(t.Context(), v, store.Panel{}, account.Links)
	if hosted || !slices.Equal(lines, account.Links) {
		t.Fatal(lines, hosted)
	}
}
