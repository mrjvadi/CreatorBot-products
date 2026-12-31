// PVME (پی‌وی من): two-way private-chat relay with Mini App owner
// console. Sellable=false and PriceSet=false until the P0s close
// (Postgres+RLS, real Telegram journey, owner price).
//
// Production build is fail-closed: PVME_INSTANCE_ID, PVME_OWNER_ID and
// PVME_BOT_TOKEN are required. Fake-data demo exists only in a demo
// build (-tags demo) with PVME_DEMO=1 on loopback and no bot token.
package main

import (
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/platformwiring"
	"github.com/mrjvadi/products/pvme/internal/pvme"
)

//go:embed web/index.html
var webFS embed.FS

func main() {
	demo := os.Getenv("PVME_DEMO") == "1"
	addr := os.Getenv("PVME_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8091"
	}
	ownerID, _ := strconv.ParseInt(os.Getenv("PVME_OWNER_ID"), 10, 64)
	instance := os.Getenv("PVME_INSTANCE_ID")
	if demo {
		if err := checkDemo(addr); err != nil {
			log.Fatal(err)
		}
		if ownerID == 0 {
			ownerID = 1
		}
		if instance == "" {
			instance = "demo-pvme"
		}
	} else {
		if instance == "" || ownerID == 0 || os.Getenv("PVME_BOT_TOKEN") == "" {
			log.Fatal("pvme: PVME_INSTANCE_ID, PVME_OWNER_ID and PVME_BOT_TOKEN are required (fail-closed, Sellable=false)")
		}
	}
	wire, err := platformwiring.StartBot("pvme", instance)
	if err != nil {
		log.Fatalf("platform wiring: %v", err)
	}
	defer wire.Close()
	store := pvme.NewStore(ownerID, &pvme.FakeSender{})
	if demo {
		seedDemo(store)
	}
	sub, _ := fs.Sub(webFS, "web")
	api := &pvme.API{Store: store, BotToken: os.Getenv("PVME_BOT_TOKEN")}
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for range t.C {
			store.RunDueBroadcasts()
		}
	}()
	log.Printf("pvme demo=%v addr=%s PriceSet=false Sellable=false", demo, addr)
	srv := &http.Server{Addr: addr, Handler: api.Handler(http.FileServer(http.FS(sub))),
		ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

func loopback(addr string) bool {
	return strings.HasPrefix(addr, "127.0.0.1:") || strings.HasPrefix(addr, "localhost:")
}
