package sharing_test

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/fake"
	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/sharing"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

type alerts struct{ got []string }

func (a *alerts) ShareAlert(_ context.Context, v store.Service, n, _ int) {
	a.got = append(a.got, v.Username+":"+strconv.Itoa(n))
}

func TestTooManyAddressesAlertOncePerDayAndDisableNothing(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	box, _ := secretbox.New(strings.Repeat("cd", 32))
	st, err := store.Open(ctx, testdb.New(t).AppDSN, "inst_S", box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	p, err := st.CreatePanel(ctx, store.PanelInput{Name: "x", Kind: panel.KindXUI, Enabled: true, Secrets: store.Secrets{BaseURL: "https://x.example", Token: "t"}})
	if err != nil {
		t.Fatal(err)
	}
	drv := fake.New(clock)
	_, _, _ = st.EnsureUser(ctx, 7, "")
	add := func(name string, ips ...string) {
		if _, err := drv.CreateUser(ctx, panel.CreateRequest{Username: name}); err != nil {
			t.Fatal(err)
		}
		drv.Online(name, now, ips...)
		seen := now
		if _, _, err := st.CreateService(ctx, store.NewService{UserID: 7, ProductTitle: "m", Currency: "IRT", PanelID: p.ID, Username: name, Status: store.SvcActive, OnlineAt: &seen}); err != nil {
			t.Fatal(err)
		}
	}
	add("shared_one", "1.1.1.1", "2.2.2.2", "3.3.3.3", "3.3.3.3")
	add("normal_one", "1.1.1.1", "2.2.2.2")
	got := &alerts{}
	c := sharing.Checker{Store: st, Alert: got, Now: clock, Log: slog.New(slog.DiscardHandler),
		Open: func(context.Context, store.Panel) (panel.Panel, error) { return drv, nil }}

	c.Run(ctx) // off by default
	if len(got.got) != 0 || drv.Calls("ConnectedIPs") != 0 {
		t.Fatal("ran while off", got.got)
	}
	if err := st.SetSetting(ctx, settings.KeyShareIPLimit, "2"); err != nil {
		t.Fatal(err)
	}
	c.Run(ctx)
	c.Run(ctx)
	now = now.Add(30 * time.Minute)
	c.Run(ctx)
	if strings.Join(got.got, ",") != "shared_one:3" {
		t.Fatal(got.got)
	}
	if drv.Calls("DisableUser") != 0 || drv.Users()["shared_one"].Status != panel.StatusActive {
		t.Fatal("a service was switched off")
	}
	now = now.Add(24 * time.Hour)
	asked := drv.Calls("ConnectedIPs")
	c.Run(ctx) // not seen lately: the panel is not asked
	if drv.Calls("ConnectedIPs") != asked {
		t.Fatal("asked about an idle account")
	}
}
