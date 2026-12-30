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
	if only := ClashProfile([]string{shown}); strings.Contains(only.YAML, "url-test") || !strings.Contains(only.YAML, `["DIRECT", "expires soon"]`) {
		t.Fatalf("with no real config:\n%s", only.YAML)
	}
	if got := ConfigLines([]string{shown, "trojan://p@a.example.com:443#real"}); len(got) != 1 || got[0].Name != "real" {
		t.Fatalf("listed as a config: %+v", got)
	}
}
