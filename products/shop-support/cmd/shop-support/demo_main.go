//go:build demo

// Command shop-support runs the shop+support bot product.
//
// Local demo (fake data, no Telegram/NATS/real money):
//
//	go run ./cmd/shop-support -demo
//
// then open the printed panel URL. Without -demo it refuses to start
// until the production adapters are wired (fail-closed): Telegram Bot
// API transport, NATS bus, kit/payments engine, Postgres store and the
// platform plan service. See README.md.
package main

import (
	"context"
	"crypto/rand"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/mrjvadi/products/platformwiring"
	"github.com/mrjvadi/products/shop-support/internal/bot"
	"github.com/mrjvadi/products/shop-support/internal/domain"
	"github.com/mrjvadi/products/shop-support/internal/mocks"
	"github.com/mrjvadi/products/shop-support/internal/panel"
	"github.com/mrjvadi/products/shop-support/internal/ports"
	"github.com/mrjvadi/products/shop-support/internal/service"
	"github.com/mrjvadi/products/shop-support/internal/store"
)

func main() {
	demo := flag.Bool("demo", false, "run local demo with fake data and mock adapters")
	addr := flag.String("addr", "127.0.0.1:8090", "panel listen address")
	flag.Parse()

	if !*demo {
		fmt.Fprintln(os.Stderr, "shop-support: production adapters are not wired in this build "+
			"(Telegram transport, NATS, kit/payments, Postgres, plan service). "+
			"Refusing to start (fail-closed). Use -demo for the local fake-data demo.")
		os.Exit(2)
	}

	// Demo wiring: every external dependency is a mock. Nothing here
	// touches Telegram, a server, or real money.
	wire, err := platformwiring.StartBot("shop-support", "demo-shop")
	if err != nil {
		log.Fatalf("platform wiring: %v", err)
	}
	defer wire.Close()
	bus := &mocks.Bus{Plan: ports.Plan{Tier: "free", MaxProducts: 30, MaxOrdersMonth: 50, AdsRequired: true, Active: true}}
	pay := &mocks.PayEngine{}
	svc := service.New(store.NewMemory(), bus, mocks.PlanProvider{Bus: bus}, pay, mocks.Extractor{})
	sender := &mocks.Sender{}
	b := bot.New(svc, sender)

	seedDemo(svc)

	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		log.Fatal(err)
	}
	p := &panel.Panel{Svc: svc, Secret: secret, Notifier: b}
	token := panel.MintToken(secret, "demo-shop", "owner", 2*time.Hour)

	fmt.Printf("shop-support demo panel: http://%s/ (send header Authorization: Bearer %s)\n", *addr, token)
	fmt.Println("fake data only; payment/NATS/Telegram are mocks. Ctrl+C to stop.")
	log.Fatal(http.ListenAndServe(*addr, p.Handler()))
}

func seedDemo(svc *service.Service) {
	ctx := context.Background()
	const inst = "demo-shop"
	cat, _ := svc.CreateCategory(inst, "دیجیتال", "Digital")
	prod, _ := svc.CreateProduct(ctx, inst, service.ProductInput{
		CategoryID: cat.ID, TitleFA: "اشتراک یک‌ماهه نمونه", TitleEN: "Sample 1-month plan",
		DescFA: "تحویل خودکار بعد از پرداخت", DescEN: "Instant delivery after payment",
		Price: 150000, Currency: "IRT", Stock: -1, Delivery: domain.DeliveryDigital, Publish: true,
	})
	_ = svc.AddStockItems(inst, prod.ID, []string{"DEMO-CODE-1", "DEMO-CODE-2"})
	_, _ = svc.CreateProduct(ctx, inst, service.ProductInput{
		CategoryID: cat.ID, TitleFA: "کالای فیزیکی نمونه", TitleEN: "Sample physical item",
		Price: 450000, Currency: "IRT", Stock: 5, Delivery: domain.DeliveryManual, Publish: true,
	})
}
