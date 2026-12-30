package delivery_test

import (
	"slices"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/delivery"
	"github.com/mrjvadi/products/vpn/internal/linkaddr"
)

func TestTheRule(t *testing.T) {
	cfg := []string{"vless://id@h.example.com:443#a"}
	toDomain := linkaddr.New("cdn.example.net", "", "203.0.113.9:2053", "")
	toIP := linkaddr.New("198.51.100.7", "panel.example.com", "", "")
	cases := []struct {
		name  string
		rules linkaddr.Rules
		in    delivery.Source
		kind  delivery.Kind
		url   string
		last  bool
	}{
		{name: "our own domain wins", in: delivery.Source{PageURL: "https://shop.example.com/s/t", SubURL: "https://p.example.com/sub/x"}, kind: delivery.Page, url: "https://shop.example.com/s/t"},
		{name: "our own page on an IP is no domain", in: delivery.Source{PageURL: "https://203.0.113.1/s/t", SubURL: "https://p.example.com/sub/x"}, kind: delivery.Subscription, url: "https://p.example.com/sub/x"},
		{name: "panel domain", in: delivery.Source{SubURL: "https://p.example.com:2096/sub/x", Links: cfg}, kind: delivery.Subscription, url: "https://p.example.com:2096/sub/x"},
		{name: "IPv4", in: delivery.Source{SubURL: "http://203.0.113.9:2096/sub/x", Links: cfg}, kind: delivery.Configs},
		{name: "short IPv4", in: delivery.Source{SubURL: "http://127.1/sub/x", Links: cfg}, kind: delivery.Configs},
		{name: "IPv6", in: delivery.Source{SubURL: "http://[2001:db8::1]:2096/sub/x", Links: cfg}, kind: delivery.Configs},
		{name: "localhost", in: delivery.Source{SubURL: "http://localhost:2096/sub/x", Links: cfg}, kind: delivery.Configs},
		{name: "machine name", in: delivery.Source{SubURL: "http://panel:2096/sub/x", Links: cfg}, kind: delivery.Configs},
		{name: "no address", in: delivery.Source{Links: cfg}, kind: delivery.Configs},
		{name: "stock config stored", in: delivery.Source{SubURL: "vless://id@h:1#s"}, kind: delivery.Configs},
		{name: "IP and no configs", in: delivery.Source{SubURL: "http://203.0.113.9/sub/x"}, kind: delivery.Subscription, url: "http://203.0.113.9/sub/x", last: true},
		{name: "localhost and no configs", in: delivery.Source{SubURL: "http://127.0.0.1/sub/x"}, kind: delivery.Nothing},
		{name: "relative", in: delivery.Source{SubURL: "/sub/x"}, kind: delivery.Nothing},
		{name: "empty", kind: delivery.Nothing},
		{name: "replacement domain applied", rules: toDomain, in: delivery.Source{SubURL: "http://203.0.113.9:2096/sub/x", Links: cfg}, kind: delivery.Subscription, url: "http://cdn.example.net:2096/sub/x"},
		{name: "replacement domain not applied", rules: toDomain, in: delivery.Source{SubURL: "http://198.51.100.1/sub/x", Links: cfg}, kind: delivery.Configs},
		{name: "replaced by an IP", rules: toIP, in: delivery.Source{SubURL: "https://panel.example.com/sub/x", Links: cfg}, kind: delivery.Configs},
	}
	for _, c := range cases {
		got := delivery.Decide(c.rules, c.in)
		if got.Kind != c.kind || got.URL != c.url || got.LastResort != c.last {
			t.Errorf("%s: %+v", c.name, got)
		}
		if c.kind == delivery.Configs && len(got.Configs) != 1 {
			t.Errorf("%s: configs %v", c.name, got.Configs)
		}
	}
	got := delivery.Decide(toDomain, delivery.Source{Links: []string{"vless://id@203.0.113.9:443#a"}})
	if !slices.Equal(got.Configs, []string{"vless://id@cdn.example.net:443#a"}) {
		t.Error("configs not given the replacement address:", got.Configs)
	}
}
