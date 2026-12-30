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
	h.Lines = func(_ context.Context, _ store.Service, _ store.Panel, links []string) ([]string, bool) {
		given = links
		return []string{"vless://u@cdn.example.net:443#ours"}, true
	}
	w := get(h, "/s/"+tokOK, "v2rayNG/1.9.0")
	body, err := base64.StdEncoding.DecodeString(w.Body.String())
	if w.Code != 200 || err != nil || string(body) != "vless://u@cdn.example.net:443#ours" || len(given) != 2 {
		t.Fatalf("%d %q %v %v", w.Code, w.Body.String(), err, given)
	}
}
