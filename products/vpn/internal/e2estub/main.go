//go:build edgee2e

// Command e2estub is what the end-to-end proof of requests out (edge/e2e-out.sh)
// runs beside the real programs: a customer's panel that records who reached
// it, a TLS front for the fake Telegram, and the shop's seed and paid orders.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/store/storetest"
)

const (
	customer = int64(111)
	panelURL = "http://panel.e2e.test:8000"
)

// counted remembers the address of every connection it accepts.
type counted struct {
	net.Listener
	mu   *sync.Mutex
	from map[string]int
}

func (c counted) Accept() (net.Conn, error) {
	conn, err := c.Listener.Accept()
	if err == nil {
		host, _, _ := net.SplitHostPort(conn.RemoteAddr().String())
		c.mu.Lock()
		c.from[host]++
		c.mu.Unlock()
	}
	return conn, err
}

// panelServer is the stub panel on :8000; :8001 tells what it saw.
func panelServer() error {
	family := paneltest.NewFamily(false, "admin", "e2e-panel-password")
	ln, err := net.Listen("tcp", ":8000")
	if err != nil {
		return err
	}
	seen := counted{Listener: ln, mu: &sync.Mutex{}, from: map[string]int{}}
	go func() {
		log.Fatal(http.ListenAndServe(":8001", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			seen.mu.Lock()
			defer seen.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"from": seen.from, "created": len(family.Created())})
		})))
	}()
	// Every request on a connection of its own, so each one is counted.
	srv := &http.Server{Handler: family.Handler()}
	srv.SetKeepAlivesEnabled(false)
	return srv.Serve(seen)
}

func tlsFront(upstream, cert, key string) error {
	u, err := url.Parse(upstream)
	if err != nil {
		return err
	}
	return http.ListenAndServeTLS(":8443", cert, key, httputil.NewSingleHostReverseProxy(u))
}

type silent struct{}

func (silent) Tell(context.Context, int64, botcopy.Note)                  {}
func (silent) Speaking(ctx context.Context, _ int64) context.Context      { return ctx }
func (silent) NotifyAdmins(context.Context, func(context.Context) string) {}
func (silent) Delivered(context.Context, sales.Outcome)                   {}
func (silent) ReceiptSubmitted(context.Context, store.Payment)            {}
func (silent) PaymentDecided(context.Context, store.Payment, bool, int64) {}

func open(ctx context.Context) (*store.Store, error) {
	box, err := secretbox.New(os.Getenv("VPN_ENCRYPTION_KEY"))
	if err != nil {
		return nil, err
	}
	return store.Open(ctx, os.Getenv("VPN_POSTGRES_DSN"), os.Getenv("PRODUCT_INSTANCE_ID"), box)
}

// seed puts one panel, one place and one product in the shop, and money in the
// customer's wallet.
func seed(ctx context.Context, st *store.Store) error {
	p, err := st.CreatePanel(ctx, store.PanelInput{Name: "e2e-panel", Kind: panel.KindMarzban, Enabled: true, Inbounds: []string{"vless"},
		Secrets: store.Secrets{BaseURL: panelURL, Username: "admin", Password: "e2e-panel-password"}})
	if err != nil {
		return err
	}
	loc, err := st.CreateLocation(ctx, store.LocationInput{Label: "e2e", Visible: true, PanelIDs: []int{p.ID}})
	if err != nil {
		return err
	}
	gb := 10
	if _, err := st.CreateProduct(ctx, store.ProductInput{Title: "e2e-monthly", VolumeGB: &gb, Days: 30, PriceMinor: 1000,
		Currency: "IRT", Visible: true, LocationIDs: []int{loc.ID}}); err != nil {
		return err
	}
	if _, _, err := st.EnsureUser(ctx, customer, "customer"); err != nil {
		return err
	}
	_, _, err = st.AdjustWallet(ctx, customer, "IRT", 10000, 1, "seed")
	return err
}

// order pays for one purchase and leaves delivering it to the running bot, as
// after a crash between the money and the account.
func order(ctx context.Context, st *store.Store, key string) error {
	s, err := sales.New(sales.Options{Store: st, Notifier: silent{}, Now: time.Now, Log: slog.Default(),
		Open: func(context.Context, store.Panel) (panel.Panel, error) { return nil, errors.New("not from here") }})
	if err != nil {
		return err
	}
	locations, err := st.Locations(ctx)
	if err != nil {
		return err
	}
	products, err := st.Products(ctx)
	if err != nil {
		return err
	}
	o, err := s.StartBuy(ctx, customer, products[0].ID, locations[0].ID, key)
	if err != nil {
		return err
	}
	if _, _, err := storetest.PayWithWallet(ctx, st, o.ID, customer); err != nil {
		return err
	}
	fmt.Println(o.ID)
	return nil
}

func run(args []string) error {
	ctx := context.Background()
	switch args[0] {
	case "panel":
		return panelServer()
	case "tlsfront":
		return tlsFront(args[1], args[2], args[3])
	}
	st, err := open(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	if args[0] == "seed" {
		return seed(ctx, st)
	}
	return order(ctx, st, args[1])
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}
