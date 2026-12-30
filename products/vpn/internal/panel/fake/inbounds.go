package fake

import (
	"context"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

// SetInbounds implements panel.InboundSetter.
func (p *Panel) SetInbounds(_ context.Context, username string, inbounds []string) error {
	_, err := p.with("SetInbounds", username, func(*panel.User) { p.joined[username] = inbounds })
	return err
}

// Inbounds are the configs an account is in.
func (p *Panel) Inbounds(username string) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.joined[username]
}
