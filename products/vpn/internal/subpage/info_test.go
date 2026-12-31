package subpage

import (
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/hostline"
)

func TestADisplayLineIsNeverPickedByClashItself(t *testing.T) {
	shown := hostline.InfoLink(1, "expires soon", hostline.Account{})
	res := ClashProfile([]string{shown, "trojan://p@a.example.com:443#real"})
	if !strings.Contains(res.YAML, `["Auto", "real", "expires soon"]`) || strings.Count(res.YAML, `"expires soon"`) != 2 {
		t.Fatalf("manual group: after the real ones and in no other group:\n%s", res.YAML)
	}
	if only := ClashProfile([]string{shown}); strings.Contains(only.YAML, "expires soon") || !strings.Contains(only.YAML, "proxies: []") {
		t.Fatalf("with no real config:\n%s", only.YAML)
	}
	// In the page config list it stands beside the real one, marked display.
	if got := ConfigLines([]string{shown, "trojan://p@a.example.com:443#real"}); len(got) != 2 ||
		!got[0].Display || got[0].Name != "expires soon" || got[1].Display || got[1].Name != "real" {
		t.Fatalf("listed as a config: %+v", got)
	}
}

// A display line is never the only Clash proxy: when the real line is of a
// kind Clash cannot take, the profile carries neither.
func TestADisplayLineIsNeverTheOnlyClashProxy(t *testing.T) {
	shown := hostline.InfoLink(1, "demo", hostline.Account{})
	got := ClashProfile([]string{"wireguard://key@wg.example.com:51820#wg", shown})
	if strings.Contains(got.YAML, "127.0.0.1") || !strings.Contains(got.YAML, "proxies: []") {
		t.Fatalf("clash profile:\n%s", got.YAML)
	}
}
