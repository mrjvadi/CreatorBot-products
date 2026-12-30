package subpage

import (
	"context"
	"encoding/base64"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/store"
)

// A service with no subscription link still has a feed, made from its configs.
func TestTheFeedIsMadeFromConfigsWhenThereIsNoLink(t *testing.T) {
	h, fs := rig(t, nil)
	fs.svc.SubURL = ""
	if w := get(h, "/s/"+tokOK, "v2rayNG/1.9"); w.Code != 503 {
		t.Fatal("without a source of configs:", w.Code)
	}
	h.Configs = func(context.Context, store.Service, store.Panel) []string {
		return []string{"vless://u@h.example.com:443#one", "trojan://p@t.example.com:443#two"}
	}
	w := get(h, "/s/"+tokOK, "v2rayNG/1.9")
	body, err := base64.StdEncoding.DecodeString(w.Body.String())
	if w.Code != 200 || err != nil || string(body) != "vless://u@h.example.com:443#one\ntrojan://p@t.example.com:443#two" {
		t.Fatal(w.Code, w.Body.String())
	}
}
