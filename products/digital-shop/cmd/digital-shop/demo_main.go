//go:build demo

// Command digital-shop runs the product locally with fake data only:
// mock supplier, fake kit/payments, fake NATS bus, fake Telegram.
// No real supplier, payment, Telegram bot or server is contacted.
//
// It seeds two demo instances, runs one full purchase end-to-end through
// the bot layer, prints the recorded calls/events, and serves the web
// panel on :8080 (token printed for the demo instance).
package main

import (
	"context"
	"crypto/rand"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/mrjvadi/products/digital-shop/internal/bot"
	"github.com/mrjvadi/products/digital-shop/internal/domain"
	"github.com/mrjvadi/products/digital-shop/internal/fakes"
	"github.com/mrjvadi/products/digital-shop/internal/i18n"
	"github.com/mrjvadi/products/digital-shop/internal/panel"
	"github.com/mrjvadi/products/digital-shop/internal/service"
	"github.com/mrjvadi/products/digital-shop/internal/store"
	"github.com/mrjvadi/products/platformwiring"
)

func main() {
	wire, err := platformwiring.StartBot("digital-shop", "demo-shop")
	if err != nil {
		log.Fatalf("platform wiring: %v", err)
	}
	defer wire.Close()
	st := store.NewMemory()
	st.PutInstance(domain.Instance{ID: "demo-shop", OwnerID: 1, Plan: domain.PlanPaid, ShopName: "فروشگاه نمونه"})
	st.PutInstance(domain.Instance{ID: "demo-free", OwnerID: 2, Plan: domain.PlanFree, ShopName: "فروشگاه رایگان"})
	// Demo only: confirm sample prices locally so the fake flow runs.
	// Real sale stays blocked until a real supplier price is verified.
	for _, l := range st.Listings("demo-shop") {
		sku, _ := domain.SKUByID(l.SKUID)
		l.PriceVerified = true
		l.Enabled = sku.Category == domain.CatStars || sku.Category == domain.CatPremium
		_ = st.SaveListing(l)
	}

	pay := fakes.NewFakePayments()
	bus := &fakes.FakeBus{}
	svc := service.New(service.Config{
		Store: st, Payments: pay, Supplier: fakes.NewMockSupplier(),
		Bus: bus, BotPay: fakes.FakeBotPay{Paid: true},
	})
	tg := &fakes.FakeTelegram{}
	b := bot.New(svc, tg, false)
	ctx := context.Background()

	// One full fake purchase: /start -> stars -> SKU -> recipient ->
	// confirm -> pay (fake kit/payments settles) -> delivery receipt.
	steps := []bot.Update{
		{ID: 1, InstanceID: "demo-shop", ChatID: 10, UserID: 99, Lang: i18n.FA, Text: "/start"},
		{ID: 2, InstanceID: "demo-shop", ChatID: 10, UserID: 99, Lang: i18n.FA, CallbackID: "c2", Callback: "cat:stars", MessageID: 1},
		{ID: 3, InstanceID: "demo-shop", ChatID: 10, UserID: 99, Lang: i18n.FA, CallbackID: "c3", Callback: "sku:stars-100", MessageID: 1},
		{ID: 4, InstanceID: "demo-shop", ChatID: 10, UserID: 99, Lang: i18n.FA, Text: "@buyer_demo"},
	}
	for _, u := range steps {
		b.Handle(ctx, u)
	}
	// Tap the buttons exactly as rendered: confirm/paid carry
	// one-time tokens, never a bare action or the order id.
	findBtn := func(prefix string) string {
		found := ""
		for _, m := range append(tg.Sent, tg.Edited...) {
			for _, row := range m.Buttons {
				for _, btn := range row {
					if strings.HasPrefix(btn.CallbackData, prefix) {
						found = btn.CallbackData
					}
				}
			}
		}
		return found
	}
	b.Handle(ctx, bot.Update{ID: 5, InstanceID: "demo-shop", ChatID: 10, UserID: 99,
		Lang: i18n.FA, CallbackID: "c5", Callback: findBtn("confirm:"), MessageID: 2})
	orders := svc.BuyerOrders("demo-shop", 99)
	if len(orders) == 1 {
		pay.MarkPaid("demo-shop", orders[0].ID) // fake settlement in kit/payments
		b.Handle(ctx, bot.Update{ID: 6, InstanceID: "demo-shop", ChatID: 10, UserID: 99,
			Lang: i18n.FA, CallbackID: "c6", Callback: findBtn("paid:"), MessageID: 2})
	}
	fmt.Println("telegram calls:", tg.Calls)
	fmt.Println("bus events:", bus.Subjects())
	for _, o := range svc.BuyerOrders("demo-shop", 99) {
		fmt.Printf("order %s sku=%s state=%s\n", o.ID, o.SKUID, o.State)
	}
	for _, m := range tg.Sent {
		fmt.Println("--- message ---\n" + m.Text)
	}

	secret := []byte(os.Getenv("PANEL_SECRET"))
	if len(secret) == 0 {
		secret = randomSecret() // per-run demo secret
	}
	p := panel.New(svc, st, secret)
	fmt.Println("panel: http://localhost:8080/?token=" + p.IssueToken("demo-shop", time.Hour))
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", p.Handler()))
}

func randomSecret() []byte {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		log.Fatal(err)
	}
	return b
}
