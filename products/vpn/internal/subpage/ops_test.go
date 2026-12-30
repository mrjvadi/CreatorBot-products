package subpage

import (
	"encoding/base64"
	"strconv"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/settings"
)

func TestTheFeedAndItsClashProfileShowTheReplacementAddress(t *testing.T) {
	h, fs := rig(t, nil)
	fs.panel.Host, fs.panel.LinkHost = "h.example.com", "cdn.example.net"
	raw, err := base64.StdEncoding.DecodeString(get(h, "/s/"+tokOK+"/feed", "v2rayNG/1.9").Body.String())
	if err != nil {
		t.Fatal(err)
	}
	// only the panel's own address changes; TLS and Host keep the old name
	for _, want := range []string{"@cdn.example.net:443", "sni=h.example.com", "host=h.example.com", "@t.example.com:443"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("feed lacks %s: %s", want, raw)
		}
	}
	clash := get(h, "/s/"+tokOK+"?format=clash", browser).Body.String()
	if !strings.Contains(clash, `server: "cdn.example.net"`) || strings.Contains(clash, `server: "h.example.com"`) {
		t.Error(clash)
	}
}

func TestTheAnnouncementIsOnThePageWhileItRunsAndIsPlainText(t *testing.T) {
	h, fs := rig(t, nil)
	fs.settings = map[string]string{settings.KeyAnnouncementOn: "1", settings.KeyAnnouncementText: "تعمیرات <b>امشب</b>"}
	body := get(h, "/s/"+tokOK, browser).Body.String()
	if !strings.Contains(body, "تعمیرات &lt;b&gt;امشب&lt;/b&gt;") {
		t.Fatal("banner missing or not escaped")
	}
	fs.settings[settings.KeyAnnouncementUntil] = strconv.FormatInt(now.Unix()-1, 10)
	if strings.Contains(get(h, "/s/"+tokOK, browser).Body.String(), "تعمیرات") {
		t.Fatal("an ended announcement is shown")
	}
}
