package main

import (
	"log/slog"

	productv1 "github.com/mrjvadi/platform-contracts/product/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/platform-sdk-go/redisx"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// newMemberBot wires how this bot uses the renter's paired ممبر. Without a bus
// (conn nil) no ممبر can be asked and the bot's own view decides alone.
func newMemberBot(inst productv1.Instance, conn *natsx.Conn, st *store.Store, box *secretbox.Box, rdb *redisx.Client, client *tg.Client, me tg.User, log *slog.Logger) *memberlink.Wiring {
	var bus link.Bus
	if conn != nil {
		bus = conn.Raw()
	}
	return memberlink.Wire(memberlink.WireOptions{Instance: inst.InstanceID, Product: inst.Product, Username: func() string { return me.Username },
		Pool: st.Pool(), Box: box, Bus: bus, Cache: rdb, Own: client, SelfID: me.ID, Log: log})
}
