package hostline

import (
	"strings"
	"testing"
)

func TestASourceGivesTheLinesOfAnInbound(t *testing.T) {
	links := []string{
		"vless://u@a.example:443?type=tcp&security=tls#one",
		"vless://u@a.example:2053?type=ws&security=tls#two",
		"not a line",
	}
	s := NewSource(links, []Inbound{{Protocol: "vless", Network: "tcp", Port: 443}, {Protocol: "vless", Network: "ws", Port: 2053}})
	if got := s.Plain(1); len(got) != 1 || got[0] != links[1] {
		t.Fatalf("plain: %v", got)
	}
	got := s.Hosted(0, Host{Enabled: true, Remark: "fast", Address: []string{"b.example"}}, Account{Status: "active"}, func(int) int { return 0 })
	if len(got) != 1 || !strings.Contains(got[0], "b.example") || !strings.HasSuffix(got[0], "#fast") {
		t.Fatalf("hosted: %v", got)
	}
	if off := s.Hosted(0, Host{Remark: "off"}, Account{}, nil); off != nil {
		t.Fatalf("a host switched off made %v", off)
	}
}
