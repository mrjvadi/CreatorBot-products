//go:build demo

// Command ai-credit runs one rented ai-credit bot instance.
//
// Demo mode (AI_CREDIT_DEMO=1): fake data, mock AI provider, mock bus,
// mock botpay — the panel serves on AI_CREDIT_PANEL_ADDR and a scripted
// fake conversation runs once at startup so the flow is visible in logs.
//
// Production wiring (platform): kit/run loads the instance, kit/lang
// serves fa/en, the telegram transport is the real Bot API client, the
// AI provider is the ai-gateway over NATS (ai.request), subscription
// state comes from botpay over NATS, and the ledger store is Postgres
// with conditional updates. No provider key ever lives in this binary.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/mrjvadi/products/ai-credit/internal/ai"
	"github.com/mrjvadi/products/ai-credit/internal/botpay"
	"github.com/mrjvadi/products/ai-credit/internal/config"
	"github.com/mrjvadi/products/ai-credit/internal/ledger"
	"github.com/mrjvadi/products/ai-credit/internal/model"
	"github.com/mrjvadi/products/ai-credit/internal/natsbus"
	"github.com/mrjvadi/products/ai-credit/internal/panel"
	"github.com/mrjvadi/products/ai-credit/internal/service"
	"github.com/mrjvadi/products/ai-credit/internal/telegram"
	"github.com/mrjvadi/products/platformwiring"
)

// consoleTransport is the demo telegram transport: it prints instead
// of calling Telegram. No real bot token exists in demo mode.
type consoleTransport struct{ nextID int64 }

func (c *consoleTransport) Send(_ context.Context, msg telegram.Message) (int64, error) {
	c.nextID++
	fmt.Printf("[telegram send #%d chat=%d] %s\n", c.nextID, msg.ChatID, msg.Text)
	return c.nextID, nil
}

func (c *consoleTransport) Edit(_ context.Context, chatID, msgID int64, msg telegram.Message) error {
	fmt.Printf("[telegram edit #%d chat=%d] %s\n", msgID, chatID, msg.Text)
	return nil
}

func (c *consoleTransport) AnswerCallback(_ context.Context, id, text string) error {
	fmt.Printf("[telegram answerCallback %s] %s\n", id, text)
	return nil
}

func main() {
	cfg, err := config.Load()
	if err == nil && cfg.Demo && cfg.PanelToken == "" {
		cfg.PanelToken = randomToken() // per-run demo token, printed once below
		log.Printf("ai-credit demo panel token=%s", cfg.PanelToken)
	}
	if err != nil {
		log.Fatal(err)
	}
	wire, err := platformwiring.StartBot("ai-credit", cfg.InstanceID)
	if err != nil {
		log.Fatalf("platform wiring: %v", err)
	}
	defer wire.Close()
	plan := model.Plan(cfg.Plan)
	if plan != model.PlanFree && plan != model.PlanBulk {
		plan = model.PlanSingle
	}

	led := ledger.New(nil)
	if cfg.LedgerPath != "" {
		if loaded, err := ledger.Load(cfg.LedgerPath, nil); err == nil {
			led = loaded
		} else {
			log.Printf("ledger snapshot not loaded (%v); starting empty demo ledger", err)
		}
	}
	svc := service.New(led, &ai.Mock{})
	svc.Bus = natsbus.NewMockBus()
	pay := botpay.NewMock()
	pay.Set(botpay.Subscription{
		InstanceID: cfg.InstanceID, Active: true, Plan: string(plan),
		PaidUntil: time.Now().Add(30 * 24 * time.Hour),
	})
	svc.Botpay = pay
	svc.RegisterInstance(model.DefaultSettings(cfg.InstanceID, plan, cfg.OwnerID))
	if err := svc.GrantMonthlyPool(cfg.InstanceID, time.Now().Format("2006-01")); err != nil {
		log.Fatal(err)
	}
	if cfg.LedgerPath != "" {
		if err := led.Save(cfg.LedgerPath); err != nil {
			log.Fatal(err)
		}
	}

	// Periodic sweep: stale reservations refund automatically.
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for range t.C {
			svc.Ledger.SweepStale(10 * time.Minute)
		}
	}()

	if cfg.Demo {
		runDemoConversation(svc, cfg.InstanceID)
	}

	p := panel.New(cfg.InstanceID, svc, cfg.PanelToken, cfg.PanelTokenTTL)
	log.Printf("ai-credit instance=%s plan=%s panel=%s demo=%v",
		cfg.InstanceID, plan, cfg.PanelAddr, cfg.Demo)
	srv := &http.Server{
		Addr: cfg.PanelAddr, Handler: p.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Fatal(srv.ListenAndServe())
}

// runDemoConversation exercises /start, a question and the balance page
// with a fake user, so demo mode shows the real handler flow in logs.
func runDemoConversation(svc *service.Service, instanceID string) {
	h := telegram.New(instanceID, svc, &consoleTransport{})
	ctx := context.Background()
	const fakeUser = int64(1001)
	h.Handle(ctx, telegram.Update{UpdateID: 1, ChatID: fakeUser, UserID: fakeUser, Text: "/start"})
	h.Handle(ctx, telegram.Update{UpdateID: 2, ChatID: fakeUser, UserID: fakeUser, Text: "سلام! یه جمله‌ی انگیزشی بگو"})
	h.Handle(ctx, telegram.Update{UpdateID: 3, ChatID: fakeUser, UserID: fakeUser, Text: "/balance"})
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		log.Fatal(err)
	}
	return hex.EncodeToString(b)
}
