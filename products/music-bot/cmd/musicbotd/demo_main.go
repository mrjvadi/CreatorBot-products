//go:build demo

// Demo entrypoint: fake central archive, one demo instance, panel on
// :8080. No real Telegram, server, key or music source.
package main

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/mrjvadi/products/music-bot/internal/archive"
	"github.com/mrjvadi/products/music-bot/internal/domain"
	"github.com/mrjvadi/products/music-bot/internal/service"
	"github.com/mrjvadi/products/music-bot/internal/store"
	"github.com/mrjvadi/products/music-bot/internal/web"
	"github.com/mrjvadi/products/platformwiring"
)

func main() {
	if os.Getenv("MUSIC_MODE") == "production" {
		log.Fatal("production refused: real archive/stt/botpay wiring not connected; demo only (fail-closed)")
	}
	if os.Getenv("MUSIC_DEMO") != "1" {
		log.Fatal("set MUSIC_DEMO=1 for local fake-data demo (fail-closed)")
	}
	wire, err := platformwiring.StartBot("music-bot", "demo")
	if err != nil {
		log.Fatalf("platform wiring: %v", err)
	}
	defer wire.Close()
	st := store.New()
	svc := &service.Service{
		Central: archive.NewMock(archive.SeedFake()),
		Store:   st,
		Plans:   service.MockPlans{"demo": domain.PlanPro},
	}
	if _, err := svc.AddPrivate("demo", domain.Track{
		Title: "آهنگ خصوصی نمونه", Artist: "خواننده محلی",
		Qualities: []domain.Quality{domain.Quality128},
	}); err != nil {
		log.Fatal(err)
	}
	panel := &web.Panel{Svc: svc, Store: st, Instance: "demo", Plan: domain.PlanPro, Token: randomToken(), CSRF: randomToken(), TokenExpiry: time.Now().Add(12 * time.Hour)}
	log.Printf("music-bot demo panel on 127.0.0.1:8080 (fake data) token=%s csrf=%s", panel.Token, panel.CSRF)
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", panel.Handler()))
}

func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		log.Fatal(err)
	}
	return hex.EncodeToString(b)
}
