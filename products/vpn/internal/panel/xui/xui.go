// Package xui drives a 3x-ui panel (https://github.com/MHSanaei/3x-ui, the
// "Sanaei" fork) through /login and /panel/api/inbounds/….
//
// An account is one client, found by its e-mail field (the username), which
// 3x-ui keeps unique across the whole panel. Current versions put one client
// into several inbounds (/panel/api/clients/add with inboundIds); older ones
// hold it in one. Updates keep the client's id, so a customer's link survives
// a renewal. 3x-ui answers 200 with
// {"success":false,"msg":…} for most failures and 404 for an expired session,
// so both are handled here.
//
// Credentials: an API token (Config.Token, sent as "Authorization: Bearer …")
// is used when set; otherwise Username and Password open a cookie session that
// is renewed once when the panel says it expired. The panel's secret path is
// Config.WebBasePath. Panels that dropped the classic client routes in favour
// of /panel/api/clients/… are found out by the first 404 and used from then on
// (see modern.go).
package xui

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/mrjvadi/products/vpn/internal/linkaddr"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/rest"
)

// Panel is a 3x-ui connection.
type Panel struct {
	c        *rest.Client
	inbounds []int  // joined when a request names none
	subBase  string // typed by the owner; empty: asked from the panel
	host     string
	key      [sha256.Size]byte
	modern   atomic.Bool // the panel answers the /panel/api/clients/… routes instead of the classic ones
}

var (
	_ panel.Panel        = (*Panel)(nil)
	_ panel.SubSource    = (*Panel)(nil)
	_ panel.ConfigSource = (*Panel)(nil)
	_ panel.Lister       = (*Panel)(nil)
)

// New connects (lazily).
func New(cfg panel.Config) (*Panel, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	ids, err := inboundIDs(cfg.Inbounds)
	if err != nil {
		return nil, err
	}
	// An expired session answers 404 (the panel hides its API from strangers);
	// a token never expires, so only a 401 asks for a second try.
	stale := func(s int) bool { return s == http.StatusUnauthorized || (cfg.Token == "" && s == http.StatusNotFound) }
	c := rest.FromConfig(panel.KindXUI, cfg, &auth{user: cfg.Username, pass: cfg.Password, token: cfg.Token}, true, stale)
	key := sha256.Sum256([]byte(strings.Join([]string{cfg.Root(), cfg.Username, cfg.Password, cfg.Token}, "\x00")))
	host := ""
	if u, err := url.Parse(cfg.BaseURL); err == nil {
		host = u.Hostname()
	}
	return &Panel{c: c, inbounds: ids, subBase: strings.TrimRight(cfg.SubBaseURL, "/"), host: host, key: key}, nil
}

// Kind implements panel.Panel.
func (p *Panel) Kind() string { return panel.KindXUI }

type auth struct{ user, pass, token string }

// Login implements rest.Auth. A token is its own credential. Otherwise the
// session cookie lives in the client's jar, and the returned credential is the
// CSRF token newer panels want on unsafe requests ("" on classic panels).
func (a *auth) Login(ctx context.Context, c *rest.Client) (string, error) {
	if a.token != "" {
		return a.token, nil
	}
	var out envelope
	err := c.PostForm(ctx, "/login", url.Values{"username": {a.user}, "password": {a.pass}}, &out)
	if st := rest.StatusOf(err); st == http.StatusBadRequest || st == http.StatusUnsupportedMediaType {
		// a panel that only reads a JSON login body
		out = envelope{}
		err = c.PostJSON(ctx, "/login", map[string]string{"username": a.user, "password": a.pass}, &out)
	}
	if err != nil {
		return "", fmt.Errorf("login: %w", err)
	}
	if !out.Success {
		return "", fmt.Errorf("xui login refused: %w", panel.ErrAuth)
	}
	return csrfToken(ctx, c), nil
}

// csrfToken asks a newer panel for its CSRF token; classic panels have no such
// route, and any failure just means "send none".
func csrfToken(ctx context.Context, c *rest.Client) string {
	var env envelope
	if c.Get(ctx, "/csrf-token", &env) != nil || !env.Success {
		return ""
	}
	var tok string
	if json.Unmarshal(env.Obj, &tok) != nil {
		return ""
	}
	return tok
}

// Apply implements rest.Auth.
func (a *auth) Apply(r *http.Request, cred string) {
	switch {
	case a.token != "":
		r.Header.Set("Authorization", "Bearer "+a.token)
	case cred != "":
		r.Header.Set("X-CSRF-Token", cred)
	}
}

// envelope is 3x-ui's reply wrapper.
type envelope struct {
	Success bool            `json:"success"`
	Msg     string          `json:"msg"`
	Obj     json.RawMessage `json:"obj"`
}

// call runs one request and unwraps the envelope; success=false becomes a
// typed error. The panel's message is not copied: it can echo input.
func (p *Panel) call(ctx context.Context, method, path string, in any) (json.RawMessage, error) {
	var env envelope
	if err := p.c.Do(ctx, method, path, in, &env); err != nil {
		return nil, err
	}
	if !env.Success {
		return nil, fmt.Errorf("xui %s %s: %w", method, path, classify(env.Msg))
	}
	return env.Obj, nil
}

// classify sorts a failure message; unknown ones are ErrRejected.
func classify(msg string) error {
	m := strings.ToLower(msg)
	switch {
	case strings.Contains(m, "duplicate"), strings.Contains(m, "exist"):
		return panel.ErrExists
	case strings.Contains(m, "not found"), strings.Contains(m, "no client"):
		return panel.ErrNotFound
	default:
		return panel.ErrRejected
	}
}

// Health implements panel.Panel.
func (p *Panel) Health(ctx context.Context) error {
	_, err := p.call(ctx, http.MethodGet, "/panel/api/inbounds/list", nil)
	return err
}

func newID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}

func newSubID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", b), nil
}

// onHoldMillis is 3x-ui's "start counting at first use": a negative
// expiryTime holds the duration in milliseconds.
func onHoldMillis(days int) int64 { return -int64(days) * 86_400_000 }

func expiryMillis(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// GetUser implements panel.Panel.
func (p *Panel) GetUser(ctx context.Context, username string) (*panel.User, error) {
	f, err := p.find(ctx, username)
	if err != nil {
		return nil, err
	}
	base, _ := p.SubscriptionAddress(ctx)
	u := p.toUser(f, base)
	// Without a domain the customer gets the configs, not the link.
	if !linkaddr.DomainURL(u.SubURL) {
		u.Links = p.shareLinks(ctx, username)
	}
	return u, nil
}

// UpdateUser implements panel.Panel.
func (p *Panel) UpdateUser(ctx context.Context, username string, req panel.UpdateRequest) (*panel.User, error) {
	f, err := p.find(ctx, username)
	if err != nil {
		return nil, err
	}
	if req.DataLimit != nil {
		f.client["totalGB"] = *req.DataLimit
	}
	if req.ExpiresAt != nil {
		f.client["expiryTime"] = expiryMillis(*req.ExpiresAt)
	}
	if err := p.update(ctx, f); err != nil {
		return nil, err
	}
	return p.GetUser(ctx, username)
}

// EnableUser implements panel.Panel.
func (p *Panel) EnableUser(ctx context.Context, username string) error {
	return p.setEnabled(ctx, username, true)
}

// DisableUser implements panel.Panel.
func (p *Panel) DisableUser(ctx context.Context, username string) error {
	return p.setEnabled(ctx, username, false)
}

func (p *Panel) setEnabled(ctx context.Context, username string, on bool) error {
	f, err := p.find(ctx, username)
	if err != nil {
		return err
	}
	f.client["enable"] = on
	return p.update(ctx, f)
}

// Caps implements panel.Capable. 3x-ui records lastOnline and client IPs,
// has a per-client limitIp and a "first use" expiry (README: sources).
func (p *Panel) Caps() panel.Caps {
	return panel.Caps{Online: true, LastSeen: true, ConnectedIPs: true, ClearIPs: true, DeviceLimit: true, OnHold: true}
}

// ConnectedIPs implements panel.IPLister: POST /panel/api/inbounds/clientIps/{email}.
func (p *Panel) ConnectedIPs(ctx context.Context, username string) ([]string, error) {
	if _, err := p.find(ctx, username); err != nil {
		return nil, err
	}
	raw, err := p.call(ctx, http.MethodPost, "/panel/api/inbounds/clientIps/"+url.PathEscape(username), nil)
	if err != nil {
		return nil, err
	}
	return parseIPs(raw), nil
}

// parseIPs reads what the panel returns: the words "No IP Record", a JSON
// string holding a list, or a list of addresses or of {ip, timestamp} objects.
func parseIPs(raw json.RawMessage) []string {
	out := []string{}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		raw = json.RawMessage(text)
	}
	var plain []string
	if json.Unmarshal(raw, &plain) == nil {
		return append(out, plain...)
	}
	var objs []struct {
		IP string `json:"ip"`
	}
	if json.Unmarshal(raw, &objs) == nil {
		for _, o := range objs {
			if o.IP != "" {
				out = append(out, o.IP)
			}
		}
	}
	return out
}

// ClearIPs implements panel.IPClearer: POST /panel/api/inbounds/clearClientIps/{email}.
func (p *Panel) ClearIPs(ctx context.Context, username string) error {
	if _, err := p.find(ctx, username); err != nil {
		return err
	}
	_, err := p.call(ctx, http.MethodPost, "/panel/api/inbounds/clearClientIps/"+url.PathEscape(username), nil)
	return err
}

// SetDeviceLimit implements panel.DeviceLimiter: the client's limitIp.
func (p *Panel) SetDeviceLimit(ctx context.Context, username string, limit int) error {
	if limit < 0 {
		return fmt.Errorf("xui device limit %d: %w", limit, panel.ErrRejected)
	}
	f, err := p.find(ctx, username)
	if err != nil {
		return err
	}
	f.client["limitIp"] = limit
	return p.update(ctx, f)
}
