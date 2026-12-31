//go:build demo

// Command downloader runs the v1 product locally: mock resolver (no real
// download, no network scraping), in-memory store, fake payment interface
// and the owner panel. It proves the full flow end to end with fake data.
//
// Production wiring (real NATS bus, kit/payments adapter over botpay,
// Telegram transport, central resolver) replaces the mocks at exactly
// these construction points; MODE=production refuses to start until then.
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/mrjvadi/products/downloader/internal/ads"
	"github.com/mrjvadi/products/downloader/internal/bot"
	"github.com/mrjvadi/products/downloader/internal/bus"
	"github.com/mrjvadi/products/downloader/internal/cache"
	"github.com/mrjvadi/products/downloader/internal/config"
	"github.com/mrjvadi/products/downloader/internal/panel"
	"github.com/mrjvadi/products/downloader/internal/payments"
	"github.com/mrjvadi/products/downloader/internal/queue"
	"github.com/mrjvadi/products/downloader/internal/quota"
	"github.com/mrjvadi/products/downloader/internal/resolver"
	"github.com/mrjvadi/products/downloader/internal/service"
	"github.com/mrjvadi/products/downloader/internal/store"
	"github.com/mrjvadi/products/platformwiring"
)

// consoleSender prints bot actions instead of calling Telegram (local demo).
type consoleSender struct{ seq int64 }

func (c *consoleSender) Send(chatID int64, m bot.Message) (int64, error) {
	c.seq++
	fmt.Printf("[send chat=%d msg=%d] %s\n", chatID, c.seq, m.Text)
	return c.seq, nil
}
func (c *consoleSender) Edit(chatID, msgID int64, m bot.Message) error {
	fmt.Printf("[edit chat=%d msg=%d] %s\n", chatID, msgID, m.Text)
	return nil
}
func (c *consoleSender) AnswerCallback(id, text string) error {
	fmt.Printf("[answer %s] %s\n", id, text)
	return nil
}
func (c *consoleSender) SendFile(chatID int64, f bot.FileDelivery) (string, error) {
	fmt.Printf("[file chat=%d] %s\n%s\n", chatID, f.Media.Shortcode, f.Caption)
	return "demo-file-" + f.Media.Shortcode, nil
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}

	wire, err := platformwiring.StartBot("downloader", cfg.InstanceID)
	if err != nil {
		log.Fatalf("platform wiring: %v", err)
	}
	defer wire.Close()
	shared := service.NewShared(
		store.New(), quota.New(),
		queue.New(queue.Config{Workers: cfg.Workers, Capacity: cfg.QueueCapacity,
			Timeout: 3 * time.Minute, Retries: 2}),
		cache.NewMediaCache(48*time.Hour, 20000),
		cache.NewFileIDCache(),
		resolver.NewMock(), // MOCK: no real download ever happens in v1
		&bus.Mock{},        // MOCK: replace with real NATS bus in production
	)
	svc := service.New(cfg.InstanceID, cfg.Plan, shared,
		payments.NewFake(map[int64]int64{1001: 5000}), // fake wallet fixture
		&ads.Mock{Allowed: true})
	b := &bot.Bot{Svc: svc, Sender: &consoleSender{}}

	// Scripted local demo with fake data (no Telegram, no network).
	ctx := context.Background()
	b.HandleMessage(ctx, 1001, 1001, "/start", "fa")
	b.HandleMessage(ctx, 1001, 1001,
		"اینو بگیر https://www.instagram.com/reel/DEMO12345/?igsh=tracking", "fa")
	b.WaitIdle()
	b.HandleMessage(ctx, 1001, 1001,
		"https://www.instagram.com/reel/DEMO12345/", "fa") // cache hit, half quota
	b.WaitIdle()
	fmt.Printf("stats: %+v\n", svc.Stats())

	if cfg.PanelToken == "" {
		fmt.Println("panel disabled (set PANEL_TOKEN/PANEL_CSRF/PANEL_TOKEN_EXPIRES to enable)")
		return
	}
	p := panel.New(svc, map[string]panel.Session{
		cfg.PanelToken: {InstanceID: cfg.InstanceID,
			ExpiresAt: cfg.PanelExpiry, CSRF: cfg.PanelCSRF},
	})
	srv := &http.Server{Addr: cfg.PanelAddr, Handler: p.Handler(),
		ReadHeaderTimeout: 5 * time.Second}
	go func() {
		fmt.Printf("panel on http://%s (instance %s, plan %s)\n",
			cfg.PanelAddr, cfg.InstanceID, cfg.Plan)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("panel: %v", err)
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt)
	<-stop
	_ = srv.Shutdown(context.Background())
	shared.Queue.Close()
}
