package delivery_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/delivery"
	"github.com/mrjvadi/products/vpn/internal/hostline"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const panelLine = "vless://id@panel.example.com:443?type=ws&security=tls#panel"

type hosts []hostline.Inbound

func (h hosts) ServiceHosts(context.Context, int64) ([]hostline.Inbound, error) { return h, nil }

type tokens struct{}

func (tokens) SubToken(context.Context, int64) (string, error) { return strings.Repeat("A", 32), nil }

var cdn = hosts{{Protocol: "vless", Network: "ws", Security: "tls", Port: 443,
	Hosts: []hostline.Host{{ID: 1, Remark: "cdn", Address: []string{"cdn.example.net"}, Enabled: true}}}}

func hostedAccount() (store.Service, *panel.User) {
	v := store.Service{ID: 1, Username: "u", SubURL: "https://panel.example.com/sub/x"}
	return v, &panel.User{SubURL: v.SubURL, Links: []string{panelLine}}
}

// The panel's own subscription link lacks our hosts: without a page of ours
// the customer gets the configs, with the hosts in them.
func TestWithHostsAndNoDomainTheConfigsAreSent(t *testing.T) {
	v, account := hostedAccount()
	r := &delivery.Resolver{Hosts: cdn}
	got := r.For(t.Context(), v, store.Panel{}, account)
	if got.Kind != delivery.Configs || len(got.Configs) != 1 || !strings.Contains(got.Configs[0], "@cdn.example.net:443") ||
		!strings.HasSuffix(got.Configs[0], "#cdn") {
		t.Fatalf("%+v", got)
	}
	if r.Address(t.Context(), v, store.Panel{}) != "" {
		t.Fatal("the panel's link must not be on the card")
	}
}

func TestWithHostsAndADomainOurPageIsSent(t *testing.T) {
	v, account := hostedAccount()
	r := &delivery.Resolver{Hosts: cdn, Tokens: tokens{}, PageOn: true, PublicURL: "https://shop.example.com"}
	got := r.For(t.Context(), v, store.Panel{}, account)
	if got.Kind != delivery.Page || !strings.HasPrefix(got.URL, "https://shop.example.com/") {
		t.Fatalf("%+v", got)
	}
}

// Without hosts the customer still never gets the panel's own link: our
// list of the configs is sent instead (LAW-BOT-VPN-10).
func TestWithoutHostsOurListIsSentNotThePanelsLink(t *testing.T) {
	v, account := hostedAccount()
	r := &delivery.Resolver{Hosts: hosts(nil)}
	got := r.For(t.Context(), v, store.Panel{}, account)
	if got.Kind != delivery.Configs || got.URL != "" || !slices.Equal(got.Configs, account.Links) {
		t.Fatalf("%+v", got)
	}
	lines, hosted, err := r.Lines(t.Context(), v, store.Panel{}, account.Links)
	if err != nil {
		t.Fatal(err)
	}
	if hosted || !slices.Equal(lines, account.Links) {
		t.Fatal(lines, hosted)
	}
}

// A service the jobs have not marked yet tells one state everywhere: past
// its date or out of volume it is expired/limited in the bot message and
// page too, not only in the composed feed, so a display host limited to
// that state comes and one limited to active does not (LAW-BOT-VPN-09).
func TestDisplayHostsFollowTheShownStatus(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	past := now.Add(-time.Hour)
	for _, tc := range []struct {
		name string
		v    store.Service
		want string
	}{
		{"expired by date", store.Service{Status: store.SvcActive, ExpiresAt: &past}, "expired-demo"},
		{"limited by volume", store.Service{Status: store.SvcActive, VolumeBytes: 10, UsedBytes: 10}, "limited-demo"},
	} {
		hs := hosts{{Protocol: "vless", Network: "ws", Security: "tls", Port: 443, Hosts: []hostline.Host{
			{ID: 1, Display: true, Enabled: true, Remark: "active-demo", Status: []string{"active"}},
			{ID: 2, Display: true, Enabled: true, Remark: "expired-demo", Status: []string{"expired"}},
			{ID: 3, Display: true, Enabled: true, Remark: "limited-demo", Status: []string{"limited"}},
		}}}
		r := &delivery.Resolver{Hosts: hs, Now: func() time.Time { return now }}
		lines, hosted, _ := r.Lines(t.Context(), tc.v, store.Panel{}, []string{panelLine})
		joined := strings.Join(lines, "\n")
		if !hosted || !strings.Contains(joined, tc.want) || strings.Contains(joined, "active-demo") {
			t.Fatalf("%s: %v", tc.name, lines)
		}
	}
}
