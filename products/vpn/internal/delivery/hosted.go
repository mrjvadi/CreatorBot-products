package delivery

// A service with hosts of ours is not served by the panel's own subscription
// link, which cannot carry them: the customer gets our page link or the
// configs, both with the hosts applied here.

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/mrjvadi/products/vpn/internal/hostline"
	"github.com/mrjvadi/products/vpn/internal/linkaddr"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Hosts gives the inbounds of a service when a host of ours is on for one of
// them, nil otherwise.
type Hosts interface {
	ServiceHosts(ctx context.Context, serviceID int64) ([]hostline.Inbound, error)
}

// inbounds are the service's inbounds with our hosts; nil when no host is
// on. An unreadable host list is an error, never a silent fall back to the
// panel's own lines (LAW-BOT-VPN-10).
func (r *Resolver) inbounds(ctx context.Context, v store.Service) ([]hostline.Inbound, error) {
	if r.Hosts == nil {
		return nil, nil
	}
	in, err := r.Hosts.ServiceHosts(ctx, v.ID)
	if err != nil {
		slog.Default().Warn("delivery: hosts unreadable", "service", v.ID, "err", err)
		return nil, err
	}
	return in, nil
}

// variables is what the host variables say about v.
func (r *Resolver) variables(v store.Service) hostline.Account {
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	at := now()
	return hostline.Account{Username: v.Username, Status: v.ShownStatus(at), Used: v.UsedBytes, Total: v.VolumeBytes,
		Expires: v.ExpiresAt, Now: at}
}

// Lines are a service's configs as the customer gets them: the panel's
// replacement address first, then our hosts, whose address wins. hosted is
// false, and links come back with the replacement only, when no host is on.
func (r *Resolver) Lines(ctx context.Context, v store.Service, p store.Panel, links []string) (lines []string, hosted bool, err error) {
	links = r.Rules(p).Links(links)
	in, err := r.inbounds(ctx, v)
	if err != nil {
		return nil, false, err
	}
	if in == nil || len(links) == 0 {
		return links, false, nil
	}
	// which of several addresses a line gets is load spreading, not a secret
	out, uncertain := hostline.RewriteChecked(links, in, r.variables(v), rand.IntN)
	if uncertain {
		slog.Default().Warn("delivery: a line's host name is not certain; neutral name served, check the inbound details", "service", v.ID)
	}
	return out, true, nil
}

// hosted answers for a service with hosts; false when it has none or its lines
// cannot be had now, and the usual rule applies.
func (r *Resolver) hosted(ctx context.Context, v store.Service, p store.Panel, account *panel.User) (Result, bool) {
	if in, err := r.inbounds(ctx, v); err != nil || in == nil {
		return Result{}, false
	}
	var links []string
	if account != nil {
		links = account.Links
	}
	if len(links) == 0 {
		links = r.configs(ctx, p, account, v)
	}
	if len(links) == 0 && stock(v.SubURL) {
		links = []string{v.SubURL}
	}
	lines, ok, err := r.Lines(ctx, v, p, links)
	if err != nil || !ok {
		return Result{}, false
	}
	// The replacement address is in the lines already.
	return Decide(linkaddr.Rules{}, Source{PageURL: r.pageURL(ctx, v), Links: lines}), true
}
