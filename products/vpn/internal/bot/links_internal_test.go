package bot

import (
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/botcopy"
)

// No config is cut, dropped or left unescaped, however long the list.
func TestALongListOfConfigsArrivesWhole(t *testing.T) {
	var links []string
	for i := range 80 {
		links = append(links, "vless://id@host:443?a=1&n="+strings.Repeat("x", 100+i)+"#name")
	}
	messages := linkMessages("لینک‌های اتصال:", links)
	all := strings.Join(messages, "")
	for _, l := range links {
		if !strings.Contains(all, "<code>"+strings.ReplaceAll(l, "&", "&amp;")+"</code>") {
			t.Fatalf("a config was lost: %q", l)
		}
	}
	for _, m := range messages {
		if len([]rune(m)) > 4096+200 { // markup and escapes do not count at Telegram
			t.Fatalf("a message of %d", len([]rune(m)))
		}
	}
}

func TestAnOversizeLinkIsSentOnItsOwn(t *testing.T) {
	link := "https://sub.example.com/" + strings.Repeat("a", botcopy.LinkMax)
	p, long := linkPart("connect.link", link)
	if p.key != "connect.link_next" || len(long) != 1 || long[0] != link {
		t.Fatalf("%q %d", p.key, len(long))
	}
	if p, long = linkPart("connect.link", "https://sub.example.com/s/1"); p.key != "connect.link" || long != nil {
		t.Fatalf("%q %v", p.key, long)
	}
}
