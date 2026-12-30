package members

import (
	"context"

	"github.com/mrjvadi/products/kit/memberlink"
)

// Peers is the addresses of the connected ممبرها.
func (m *Members) Peers(ctx context.Context) ([]string, error) {
	ms, err := m.connected(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(ms))
	for i, x := range ms {
		out[i] = x.pair.Address
	}
	return out, nil
}

// StaysAfter asks the ممبر at addr who came and went through this bot's links
// since the cursor. An older ممبر refuses with unknown_op.
func (m *Members) StaysAfter(ctx context.Context, addr string, after int64) (memberlink.StaysResult, error) {
	var out memberlink.StaysResult
	err := m.call.Call(ctx, addr, memberlink.OpStays, memberlink.StaysBody{After: after}, &out)
	return out, err
}
