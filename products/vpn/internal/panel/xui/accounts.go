package xui

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/rest"
)

// DeleteUser implements panel.Panel.
func (p *Panel) DeleteUser(ctx context.Context, username string) error {
	f, err := p.find(ctx, username)
	if err != nil {
		return err
	}
	if p.modern.Load() {
		return p.deleteModern(ctx, username)
	}
	for _, id := range f.in {
		path := fmt.Sprintf("/panel/api/inbounds/%d/delClientByEmail/%s", id, url.PathEscape(username))
		_, err := p.call(ctx, http.MethodPost, path, nil)
		if rest.StatusOf(err) == http.StatusNotFound {
			if merr := p.deleteModern(ctx, username); merr == nil {
				p.modern.Store(true)
				return nil
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *Panel) deleteModern(ctx context.Context, username string) error {
	_, err := p.call(ctx, http.MethodPost, "/panel/api/clients/del/"+url.PathEscape(username), nil)
	return err
}

// ResetUsage implements panel.Panel: resetClientTraffic zeroes up and down.
func (p *Panel) ResetUsage(ctx context.Context, username string) error {
	f, err := p.find(ctx, username)
	if err != nil {
		return err
	}
	for _, id := range f.in {
		path := fmt.Sprintf("/panel/api/inbounds/%d/resetClientTraffic/%s", id, url.PathEscape(username))
		_, err := p.call(ctx, http.MethodPost, path, nil)
		if rest.StatusOf(err) == http.StatusNotFound { // a newer panel: one call for the client
			_, err = p.call(ctx, http.MethodPost, "/panel/api/clients/resetTraffic/"+url.PathEscape(username), nil)
			return err
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// ActiveCount implements panel.Panel: enabled clients of the panel.
func (p *Panel) ActiveCount(ctx context.Context) (int, error) {
	all, err := p.inboundList(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, f := range accounts(all) {
		if on, _ := f.client["enable"].(bool); on {
			n++
		}
	}
	return n, nil
}

// ListUsers implements panel.Panel: every client of the panel.
func (p *Panel) ListUsers(ctx context.Context) ([]panel.User, error) {
	all, err := p.inboundList(ctx)
	if err != nil {
		return nil, err
	}
	out := []panel.User{}
	base, _ := p.SubscriptionAddress(ctx)
	for _, f := range accounts(all) {
		out = append(out, *p.toUser(f, base))
	}
	return out, nil
}
