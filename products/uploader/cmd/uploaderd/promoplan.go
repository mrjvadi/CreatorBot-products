package main

import (
	"log/slog"

	productv1 "github.com/mrjvadi/platform-contracts/product/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/promoplan"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// newPromoPlans wires the ad plans of the renter's paired promo bots. It reads
// the same pairings as the ممبر (those whose product is promo). Without a bus
// (conn nil) nothing can be pulled: plans already stored are used until they
// expire, and a bot that never had one shows no ads.
func newPromoPlans(inst productv1.Instance, conn *natsx.Conn, st *store.Store, mb *memberlink.Wiring, log *slog.Logger) *promoplan.Puller {
	cfg := promoplan.Config{Pairs: mb.Links, Plans: promoplan.NewPGStore(st.Pool()), Log: log}
	if conn != nil {
		cfg.Caller = link.NewClient(conn.Raw(), mb.Self, mb.Links, log)
	}
	return promoplan.New(cfg)
}
