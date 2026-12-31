//go:build demo

// Command paid-subscription runs the product locally with fake adapters
// (no real Telegram, NATS, botpay or kit/payments). In production the
// platform wires the real adapters behind the same ports and mounts the
// panel behind the console proxy; see README.md.
//
// Fail-closed startup: without PAID_SUB_FAKE=1 the process refuses to run,
// because real adapters are not wired in this build — it must never
// pretend to sell with fakes.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/mrjvadi/products/paid-subscription/internal/bot"
	"github.com/mrjvadi/products/paid-subscription/internal/domain"
	"github.com/mrjvadi/products/paid-subscription/internal/panel"
	"github.com/mrjvadi/products/paid-subscription/internal/ports"
	"github.com/mrjvadi/products/paid-subscription/internal/ratelimit"
	"github.com/mrjvadi/products/paid-subscription/internal/service"
	"github.com/mrjvadi/products/paid-subscription/internal/store"
	"github.com/mrjvadi/products/platformwiring"
)

func main() {
	if os.Getenv("PAID_SUB_FAKE") != "1" {
		log.Fatal("real adapters not wired in this build; set PAID_SUB_FAKE=1 for the local demo")
	}
	wire, err := platformwiring.StartBot("paid-subscription", "demo")
	if err != nil {
		log.Fatalf("platform wiring: %v", err)
	}
	defer wire.Close()
	st := store.NewMemory()
	tg := &ports.FakeTelegram{}
	svc := &service.Service{
		Store:  st,
		Bus:    &ports.FakeBus{},
		Botpay: &ports.FakeBotpay{OK: true},
		Kit:    &ports.FakeKit{},
		TG:     tg,
	}
	// Demo instance with fake data only.
	svc.CreateInstance("demo", 1001, domain.TierPaid)
	_, _ = svc.UpdateSettings("demo", 3, 3, true)
	ch, err := svc.AddChannel("demo", -100123, "Demo private channel", true, true)
	if err != nil {
		log.Fatal(err)
	}
	if _, err := svc.AddPlan("demo", ch.ID, "ماهانه", 30, 9900000, "IRT", 0); err != nil {
		log.Fatal(err)
	}
	_ = &bot.Bot{Svc: svc, Store: st, TG: tg, InstanceID: "demo",
		Secret: randomSecret(), Limit: ratelimit.New(1, 5, time.Now)}

	token := os.Getenv("PANEL_TOKEN")
	if token == "" {
		token = string(randomSecret())
	}
	p := &panel.Panel{Svc: svc, Store: st, InstanceID: "demo", Token: token,
		TokenExp: time.Now().Add(2 * time.Hour)}

	// Background sweep: reminders, grace, expiry removal.
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for range t.C {
			svc.Sweep(context.Background())
			svc.ExpireOrders("demo")
		}
	}()

	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = "127.0.0.1:8090"
	}
	log.Printf("paid-subscription demo panel on %s (fake adapters, demo data) token=%s", addr, token)
	log.Fatal(http.ListenAndServe(addr, p.Handler()))
}

func randomSecret() []byte {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		log.Fatal(err)
	}
	return []byte(hex.EncodeToString(b))
}
