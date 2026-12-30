package linkaddr

import "testing"

func TestTheBotsOwnAddressNeverReplacesAServerAddress(t *testing.T) {
	const own = "https://vpn.shop.com"
	for raw, want := range map[string]bool{
		"vpn.shop.com": true, "VPN.Shop.com.": true, "https://vpn.shop.com:8443/sub": true,
		"shop.com": false, "a.vpn.shop.com": false, "": false, "203.0.113.4": false,
	} {
		if got := SameHost(own, raw); got != want {
			t.Errorf("%q: %v", raw, got)
		}
	}
	if SameHost("", "vpn.shop.com") {
		t.Error("a bot with no public address has no own host")
	}
	link := "vless://id@1.2.3.4:443?security=none#x"
	if got := New("vpn.shop.com", "1.2.3.4", "", "").Unless(own).Link(link); got != link {
		t.Errorf("a replacement by the bot's own host was applied: %q", got)
	}
	if got := New("cdn.shop.com", "1.2.3.4", "", "").Unless(own).Link(link); got == link {
		t.Error("a normal replacement stopped working")
	}
}
