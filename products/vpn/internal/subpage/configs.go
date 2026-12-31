package subpage

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/vpn/internal/hostline"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const (
	// configsWait bounds how long the page waits for a panel that does not
	// answer: the usage and the link must still open.
	configsWait = 5 * time.Second
	// configsShown caps the list; the subscription link carries them all.
	configsShown = 100
)

// ConfigLine is one config as the page lists it.
type ConfigLine struct {
	Name, Protocol, Link string
	Display              bool // a display line: shown, never connects (LAW-BOT-VPN-09)
}

// configs is the page's list: exactly what an app gets from the same link.
// asked false: the owner keeps the list off the page.
func (h *Handler) configs(ctx context.Context, svc store.Service) (list []ConfigLine, asked bool) {
	if h.ShowConfigs == nil || !h.ShowConfigs(ctx) {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, configsWait)
	defer cancel()
	body, err := h.customerBody(ctx, svc)
	if err != nil || IsClashYAML(body) {
		return nil, true
	}
	return ConfigLines(ParseLinks(body)), true
}

// shareLink is a config's own scheme: not a web address, not a comment line.
var shareLink = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9+.-]*://`)

// ConfigLines names the share links; web addresses and comments are left out.
func ConfigLines(links []string) []ConfigLine {
	var out []ConfigLine
	for _, l := range links {
		scheme, _, _ := strings.Cut(l, "://")
		scheme = strings.ToLower(scheme)
		if !shareLink.MatchString(l) || scheme == "http" || scheme == "https" {
			continue
		}
		if len(out) == configsShown {
			break
		}
		c := ConfigLine{Name: configName(l), Protocol: protocolName(scheme), Link: l, Display: hostline.IsInfo(l)}
		if c.Name == "" {
			c.Name = c.Protocol + " " + strconv.Itoa(len(out)+1)
		}
		out = append(out, c)
	}
	return out
}

func protocolName(scheme string) string {
	switch scheme {
	case "vmess":
		return "VMess"
	case "trojan":
		return "Trojan"
	case "ss":
		return "Shadowsocks"
	case "hysteria2", "hy2":
		return "Hysteria2"
	case "wireguard", "wg":
		return "WireGuard"
	}
	return strings.ToUpper(scheme)
}

// SampleConfigs are the configs of a preview: made-up servers, no real address.
func SampleConfigs() []ConfigLine {
	return ConfigLines([]string{
		"vless://00000000-0000-4000-8000-000000000000@de.example.com:443?type=ws&security=tls#Germany%201",
		"trojan://sample@tr.example.com:443?security=tls#Turkey%201"})
}

// configName is the name an app shows for a share link, "" when it has none.
func configName(l string) string {
	if raw, ok := strings.CutPrefix(l, "vmess://"); ok {
		var j map[string]any
		if dec, ok := decodeB64(raw); ok && json.Unmarshal(dec, &j) == nil {
			return cleanName(anyString(j["ps"]))
		}
	}
	_, name, _ := strings.Cut(l, "#")
	if dec, err := url.PathUnescape(name); err == nil {
		name = dec
	}
	return cleanName(name)
}

func cleanName(s string) string { return strings.TrimSpace(strings.Map(printable, s)) }
