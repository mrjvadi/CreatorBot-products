//go:build demo

package main

import (
	"context"
	"log"
	"os"
	"strings"

	"github.com/mrjvadi/products/channel-post/internal/app"
	"github.com/mrjvadi/products/channel-post/internal/bus"
	"github.com/mrjvadi/products/channel-post/internal/domain"
	"github.com/mrjvadi/products/channel-post/internal/pay"
	"github.com/mrjvadi/products/channel-post/internal/telegram"
)

// demoAdapters is the local-only fake wiring (demo build tag only).
// It refuses a real bot token and a non-loopback panel address.
func demoAdapters() (adapters, error) {
	if os.Getenv("BOT_TOKEN") != "" {
		return adapters{}, errDemo("demo refused with a real BOT_TOKEN set")
	}
	addr := env("PANEL_ADDR", "127.0.0.1:8080")
	if !strings.HasPrefix(addr, "127.0.0.1:") && !strings.HasPrefix(addr, "localhost:") {
		return adapters{}, errDemo("demo panel must listen on loopback")
	}
	log.Print("DEMO build: fake telegram/plan/ads, local data only")
	return adapters{
		tg:      telegram.NewFake(),
		gateway: pay.StaticGateway{Info: pay.PlanInfo{Plan: domain.PlanPro}},
		ads:     app.StaticAds{Text: "نمونه تبلیغ", URL: "https://t.me/example", OK: true},
		bus:     bus.NewMock(),
	}, nil
}

type errDemo string

func (e errDemo) Error() string { return string(e) }

// seedDemo creates one fake channel so the panel has something to show.
func seedDemo(ctx context.Context, svc *app.Service, instanceID string, ownerID int64) {
	_, _ = svc.ConnectChannel(ctx, instanceID, ownerID, -100123, "کانال نمونه", "demo_channel",
		domain.KindChannel, true, true)
}
