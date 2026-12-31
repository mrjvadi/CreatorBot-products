package delivery

import (
	"context"
	"log/slog"
	"regexp"
	"time"

	"github.com/mrjvadi/products/vpn/internal/linkaddr"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/subpage"
)

const (
	// gatherTimeout bounds everything asked of a panel for one answer.
	gatherTimeout = 15 * time.Second
	maxConfigs    = 50
)

// Tokens gives a service its page token.
type Tokens interface {
	SubToken(ctx context.Context, id int64) (string, error)
}

// Resolver gathers what Decide needs. The zero value has no page and asks no
// panel.
type Resolver struct {
	Tokens    Tokens
	PageOn    bool
	PublicURL string
	// PageSwitch is the owner's switch of the page; nil means on.
	PageSwitch func(ctx context.Context) bool
	Open       func(ctx context.Context, p store.Panel) (panel.Panel, error)
	Fetch      subpage.Fetcher // nil: the page's own downloader
	// PinStore records a first-use panel certificate fingerprint.
	PinStore func(ctx context.Context, panelID int, fingerprint string) error
	Hosts    Hosts // nil: no hosts of ours
	Subs     Subs  // nil: no subs
	Now      func() time.Time
}

// For is what the customer of v receives. account is what the panel just said
// about the service; nil asks the panel, only if the answer depends on it.
func (r *Resolver) For(ctx context.Context, v store.Service, p store.Panel, account *panel.User) Result {
	ctx, cancel := context.WithTimeout(ctx, gatherTimeout)
	defer cancel()
	if lines, ok, err := r.SubFeed(ctx, v); err != nil {
		return Result{} // fail closed, never the panel's lines raw
	} else if ok {
		// The replacement addresses are in the lines already, and display
		// lines stand in the configs here as in the feed (LAW-BOT-VPN-09).
		return Decide(linkaddr.Rules{}, Source{PageURL: r.pageURL(ctx, v), Links: lines})
	}
	if res, ok := r.hosted(ctx, v, p, account); ok {
		return res
	}
	return r.unchanged(ctx, v, p, account)
}

// unchanged is the answer for a service with no sub and no host on: our own
// list of its configs, or our page. The panel's subscription link is never
// given (LAW-BOT-VPN-10); it only tells us where to read the lines.
func (r *Resolver) unchanged(ctx context.Context, v store.Service, p store.Panel, account *panel.User) Result {
	in := Source{PageURL: r.pageURL(ctx, v), SubURL: v.SubURL}
	if account != nil {
		in.Links = account.Links
		if account.SubURL != "" {
			in.SubURL = account.SubURL
		}
	}
	in.SubURL = r.notOurs(in.SubURL)
	if len(in.Links) == 0 {
		in.Links = r.configs(ctx, p, account, v)
	}
	lines, hosted, err := r.Lines(ctx, v, p, in.Links)
	if err != nil {
		return Result{} // fail closed, never the panel's lines raw
	}
	if hosted {
		in.Links = lines
		return Decide(linkaddr.Rules{}, in)
	}
	return Decide(r.Rules(p), in)
}

// Address is the link for a service card: our page, or nothing. The panel's
// own link is never shown (LAW-BOT-VPN-10).
func (r *Resolver) Address(ctx context.Context, v store.Service, p store.Panel) string {
	return r.pageURL(ctx, v)
}

// Configs are the service's configs as the panel has them (not rewritten):
// what the driver returns, else the decoded subscription feed.
func (r *Resolver) Configs(ctx context.Context, v store.Service, p store.Panel) []string {
	ctx, cancel := context.WithTimeout(ctx, gatherTimeout)
	defer cancel()
	return r.configs(ctx, p, nil, v)
}

func (r *Resolver) configs(ctx context.Context, p store.Panel, account *panel.User, v store.Service) []string {
	if account == nil {
		account = r.account(ctx, p, v.Username)
	}
	sub := v.SubURL
	if account != nil {
		if len(account.Links) > 0 {
			return account.Links
		}
		if account.SubURL != "" {
			sub = account.SubURL
		}
	}
	if !linkaddr.IsWeb(sub) {
		return nil
	}
	var onPin func(string) error
	if r.PinStore != nil && subpage.PinCapture(p, sub) {
		onPin = func(fp string) error { return r.PinStore(ctx, p.ID, fp) }
	}
	body, err := subpage.Download(ctx, r.Fetch, sub, subpage.SelfSigned(p, sub), subpage.PinFor(p, sub), onPin)
	if err != nil {
		// The error may carry the address and the subscription id.
		slog.Default().Info("delivery: subscription feed unreadable", "service", v.ID)
		return nil
	}
	return shareLinks(subpage.ParseLinks(body))
}

func (r *Resolver) account(ctx context.Context, p store.Panel, username string) *panel.User {
	if r.Open == nil {
		return nil
	}
	drv, err := r.Open(ctx, p)
	if err != nil {
		return nil
	}
	u, err := drv.GetUser(ctx, username)
	if err != nil {
		return nil
	}
	return u
}

var shareLink = regexp.MustCompile(`^(vless|vmess|trojan|ss|ssr|hysteria|hysteria2|hy2|tuic|wireguard|wg|socks|socks5)://[^\s<>"]+`)

// shareLinks keeps the configs of a downloaded feed: a feed may also carry
// web addresses or a whole profile, which are not configs.
func shareLinks(lines []string) []string {
	var out []string
	for _, l := range lines {
		if shareLink.MatchString(l) && len(out) < maxConfigs {
			out = append(out, l)
		}
	}
	return out
}

// notOurs drops a subscription address on the bot's own host: it leads to the
// bot, not to the panel, so it is no link at all.
func (r *Resolver) notOurs(subURL string) string {
	if linkaddr.SameHost(r.PublicURL, subURL) {
		return ""
	}
	return subURL
}

// Rules are the panel's replacement rules as this bot applies them: its own
// public address is never a stand-in for a server's.
func (r *Resolver) Rules(p store.Panel) linkaddr.Rules { return p.LinkRules().Unless(r.PublicURL) }

// pageServed says whether customers can open the page right now.
func (r *Resolver) pageServed(ctx context.Context) bool {
	return r.PageOn && (r.PageSwitch == nil || r.PageSwitch(ctx))
}

func (r *Resolver) pageURL(ctx context.Context, v store.Service) string {
	if !r.pageServed(ctx) || r.Tokens == nil || v.Status == store.SvcRemoved || !linkaddr.DomainURL(r.PublicURL) {
		return ""
	}
	token, err := r.Tokens.SubToken(ctx, v.ID)
	if err != nil {
		return ""
	}
	return subpage.Link(r.PublicURL, token)
}
