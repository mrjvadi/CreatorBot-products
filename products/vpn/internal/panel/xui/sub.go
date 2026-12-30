// Where a customer's link comes from on 3x-ui. The address the owner typed
// always wins. Without one the panel is asked for its own (defaultSettings,
// which composes subURI from the request's host when none is stored), and when
// its subscription service is off the account's share links are used instead.
// Checked against MHSanaei/3x-ui, internal/web (2026-12).
package xui

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/rest"
)

const (
	subKept       = 5 * time.Minute // an answer of the panel
	subFailedKept = time.Minute     // no answer
	subTimeout    = 5 * time.Second // a sale never waits longer for it
	maxLink       = 4096
	maxLinks      = 50
	maxSubAddress = 900 // the stored link (address + id) holds 1024
)

type subAnswer struct {
	address string
	state   panel.SubState
	until   time.Time
}

// subCache outlives the drivers, which are built for each use.
var subCache = struct { //nolint:gochecknoglobals // a per-process cache, keyed by panel and credential
	sync.Mutex
	m map[[sha256.Size]byte]subAnswer
}{m: map[[sha256.Size]byte]subAnswer{}}

// SubscriptionAddress implements panel.SubSource.
func (p *Panel) SubscriptionAddress(ctx context.Context) (string, panel.SubState) {
	if p.subBase != "" {
		return p.subBase, panel.SubOK
	}
	subCache.Lock()
	a, ok := subCache.m[p.key]
	subCache.Unlock()
	if ok && time.Now().Before(a.until) {
		return a.address, a.state
	}
	return p.askSubscription(ctx)
}

// askSubscription asks the panel now and remembers what it said.
func (p *Panel) askSubscription(ctx context.Context) (string, panel.SubState) {
	ctx, cancel := context.WithTimeout(ctx, subTimeout)
	defer cancel()
	address, state := p.readSettings(ctx)
	kept := subKept
	if state == panel.SubUnknown {
		kept = subFailedKept
	}
	subCache.Lock()
	subCache.m[p.key] = subAnswer{address: address, state: state, until: time.Now().Add(kept)}
	subCache.Unlock()
	return address, state
}

func (p *Panel) readSettings(ctx context.Context) (string, panel.SubState) {
	raw, err := p.optional(ctx, http.MethodPost, "/panel/api/setting/defaultSettings")
	if rest.StatusOf(err) == http.StatusNotFound { // older panels
		raw, err = p.optional(ctx, http.MethodPost, "/panel/setting/defaultSettings")
	}
	var s struct {
		Enable *bool  `json:"subEnable"`
		URI    string `json:"subURI"`
	}
	if err != nil || json.Unmarshal(raw, &s) != nil || s.Enable == nil {
		return "", panel.SubUnknown
	}
	if !*s.Enable {
		return "", panel.SubOff
	}
	if !usable(s.URI, p.host) {
		return "", panel.SubUnknown
	}
	return strings.TrimRight(s.URI, "/"), panel.SubOK
}

// optional is call for a route older panels do not have: a 404 there is not an
// expired session.
func (p *Panel) optional(ctx context.Context, method, path string) (json.RawMessage, error) {
	var env envelope
	if err := p.c.Optional(ctx, method, path, &env); err != nil {
		return nil, err
	}
	if !env.Success {
		return nil, fmt.Errorf("xui %s: %w", method, panel.ErrRejected)
	}
	return env.Obj, nil
}

// usable accepts what may be shown to a customer: an http(s) address with a
// host and nothing odd. A loopback address is refused unless the panel itself
// is reached that way (the panel behind a proxy composes it from the wrong host).
func usable(raw, panelHost string) bool {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > maxSubAddress || strings.ContainsAny(raw, " \t\r\n<>\"") {
		return false
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return !local(u.Hostname()) || local(panelHost)
}

func local(host string) bool {
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || (ip != nil && (ip.IsLoopback() || ip.IsUnspecified()))
}

var shareLink = regexp.MustCompile(`^[a-z][a-z0-9+.-]*://[^\s<>"]+$`)

// ServesConfigs implements panel.ConfigSource: it asks for the links of an
// account that does not exist; only a panel with the route answers.
func (p *Panel) ServesConfigs(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, subTimeout)
	defer cancel()
	_, err := p.optional(ctx, http.MethodGet, "/panel/api/clients/links/links_probe")
	return err == nil || (rest.StatusOf(err) == 0 && errors.Is(err, panel.ErrRejected))
}

// shareLinks are the account's per-protocol links, or nothing: older panels do
// not have the route (404) and a non-admin token is refused (403).
func (p *Panel) shareLinks(ctx context.Context, email string) []string {
	ctx, cancel := context.WithTimeout(ctx, subTimeout)
	defer cancel()
	raw, err := p.optional(ctx, http.MethodGet, "/panel/api/clients/links/"+url.PathEscape(email))
	if err != nil {
		return nil
	}
	var list []string
	if json.Unmarshal(raw, &list) != nil {
		var text string
		if json.Unmarshal(raw, &text) != nil {
			return nil
		}
		list = strings.Split(text, "\n")
	}
	var out []string
	for _, l := range list {
		l = strings.TrimSpace(l)
		if len(l) <= maxLink && len(out) < maxLinks && shareLink.MatchString(l) {
			out = append(out, l)
		}
	}
	return out
}
