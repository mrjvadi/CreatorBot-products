package panel_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
	"github.com/mrjvadi/products/vpn/internal/panel/registry"
)

func list(t *testing.T, kind string, h http.Handler) panel.Inventory {
	t.Helper()
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	p, err := registry.New(panel.Config{Kind: kind, BaseURL: ts.URL, Username: "a", Password: "b"})
	if err != nil {
		t.Fatal(err)
	}
	inv, err := p.(panel.Lister).ListConfigs(t.Context())
	if err != nil {
		t.Fatal(kind, err)
	}
	return inv
}

func describe(inv panel.Inventory) map[string]string {
	out := map[string]string{}
	for _, c := range inv.Configs {
		for _, in := range c.Inbounds {
			out[c.Ref] += fmt.Sprintf("[%s %s/%s/%s:%d %s]", in.Key, in.Protocol, in.Network, in.Security, in.Port, in.Path+in.SNI)
		}
	}
	return out
}

func TestEveryBackendListsItsConfigsAndWhatIsInThem(t *testing.T) {
	cases := []struct {
		kind string
		h    http.Handler
		want map[string]string
	}{
		{panel.KindMarzban, paneltest.NewFamily(false, "a", "b").Handler(), map[string]string{
			"trojan/TROJAN": "[ trojan/tcp/tls:2053 ]", "vless/REALITY": "[ vless/tcp/reality:443 ]", "vless/WS": "[ vless/ws/none:8080 ]"}},
		{panel.KindPasarguard, paneltest.NewFamily(true, "a", "b").Handler(), map[string]string{
			"1": "[REALITY vless/tcp/reality:443 www.example.com][WS vless/ws/none:8080 /ws]", "2": "[TROJAN trojan/tcp/tls:2053 ]"}},
		{panel.KindMarzneshin, paneltest.NewMarzneshin("a", "b").Handler(), map[string]string{
			"1": "[REALITY vless/tcp/reality:443 ]", "2": "[REALITY vless/tcp/reality:443 ]"}},
	}
	for _, c := range cases {
		inv := list(t, c.kind, c.h)
		if got := describe(inv); !inv.Multi || fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s: %v", c.kind, got)
		}
	}
}

func TestAnXrayInboundIsReadFromEitherFormOfStreamSettings(t *testing.T) {
	const object = `{"tag":"a","protocol":"vless","port":443,"streamSettings":{"network":"grpc","security":"tls",
		"grpcSettings":{"serviceName":"svc"},"tlsSettings":{"serverName":"s.example.com","alpn":["h2"]}}}`
	const text = `{"tag":"a","protocol":"vless","port":"443","streamSettings":"{\"network\":\"grpc\",\"security\":\"tls\",\"grpcSettings\":{\"serviceName\":\"svc\"},\"tlsSettings\":{\"serverName\":\"s.example.com\",\"alpn\":[\"h2\"]}}"}`
	want := panel.Inbound{Key: "a", Name: "a", Protocol: "vless", Network: "grpc", Security: "tls", Port: 443,
		Path: "svc", SNI: "s.example.com", ALPN: "h2"}
	for _, raw := range []string{object, text} {
		if got, ok := panel.XrayInbound(json.RawMessage(raw)); !ok || got != want {
			t.Errorf("%+v", got)
		}
	}
	if _, ok := panel.XrayInbound(json.RawMessage(`{"protocol":"vless"}`)); ok {
		t.Error("an inbound without a tag was taken")
	}
}
