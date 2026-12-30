package xui

import (
	"context"
	"fmt"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/rest"
)

// SetInbounds implements panel.InboundSetter by attaching the client to the
// inbounds it is not in (current versions only); it is never detached.
func (p *Panel) SetInbounds(ctx context.Context, username string, refs []string) error {
	ids, err := inboundIDs(refs)
	if err != nil {
		return err
	}
	f, err := p.find(ctx, username)
	if err != nil {
		return err
	}
	if err := p.attach(ctx, username, missing(ids, f.in)); err != nil {
		if rest.StatusOf(err) == 404 {
			return fmt.Errorf("xui: this version holds a client in one inbound only: %w", panel.ErrUnsupported)
		}
		return err
	}
	return nil
}
