package subpage

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/store"
)

// The feed of a service with hosts of ours is the rewritten lines.
func TestTheFeedCarriesOurHosts(t *testing.T) {
	h, _ := rig(t, nil)
	var given []string
	h.Lines = func(_ context.Context, _ store.Service, _ store.Panel, links []string) ([]string, bool, error) {
		given = links
		return []string{"vless://u@cdn.example.net:443#ours"}, true, nil
	}
	w := get(h, "/s/"+tokOK, "v2rayNG/1.9.0")
	body, err := base64.StdEncoding.DecodeString(w.Body.String())
	if w.Code != 200 || err != nil || string(body) != "vless://u@cdn.example.net:443#ours" || len(given) != 2 {
		t.Fatalf("%d %q %v %v", w.Code, w.Body.String(), err, given)
	}
}

// A panel body that is its own ready Clash profile, or carries web links and
// comments beside the configs, never reaches the phone as it came: only our
// built list of config lines does (LAW-BOT-VPN-10).
func TestThePanelsRawBodyNeverReachesThePhone(t *testing.T) {
	h, _ := rig(t, func(context.Context, string, string, bool, string, func(string) error) ([]byte, error) {
		return []byte("proxies:\n  - name: panel-own\n    type: vless\n    server: h.example.com\n"), nil
	})
	if w := get(h, "/s/"+tokOK+"/feed", "v2rayNG"); w.Code != 503 {
		t.Fatalf("panel clash profile passed through: %d %q", w.Code, w.Body.String())
	}
	h, _ = rig(t, func(context.Context, string, string, bool, string, func(string) error) ([]byte, error) {
		return []byte("# panel comment\nhttps://panel.example.com/sub/x\nvless://u@h.example.com:443#one\n"), nil
	})
	w := get(h, "/s/"+tokOK+"/feed", "v2rayNG")
	decoded, err := base64.StdEncoding.DecodeString(w.Body.String())
	if w.Code != 200 || err != nil || string(decoded) != "vless://u@h.example.com:443#one" {
		t.Fatalf("%d %q", w.Code, w.Body.String())
	}
}
