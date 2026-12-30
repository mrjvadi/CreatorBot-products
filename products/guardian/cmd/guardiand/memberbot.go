package main

import (
	"github.com/mrjvadi/platform-sdk-go/natsx"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/run"
)

// wireMemberBot wires how the guardian uses the owner's paired ممبر. Without
// a bus (bus nil) no ممبر can be asked and the guardian's own view decides
// alone.
func wireMemberBot(p *run.Process, c parts, bus *natsx.Conn) *memberlink.Wiring {
	var raw link.Bus
	if bus != nil {
		raw = bus.Raw()
	}
	return memberlink.Wire(memberlink.WireOptions{Instance: p.Inst.InstanceID, Product: p.Inst.Product,
		Username: func() string { return c.me.Username }, Pool: c.st.Pool(), Box: c.box, Bus: raw, Cache: c.rdb,
		Own: c.client, SelfID: c.me.ID, Log: p.Log})
}
