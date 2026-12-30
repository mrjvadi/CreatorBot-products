// Package rest is the HTTP side every panel driver shares: one client with a
// deadline on every call, a cached credential that is renewed once when the
// panel says it is stale, errors sorted into the panel.Err… classes, and
// scrubbing so no secret leaves in an error or a log line.
package rest

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/mrjvadi/products/kit/outgoing"
	"github.com/mrjvadi/products/vpn/internal/panel"
)

const maxBody = 4 << 20 // a panel reply larger than this is not a panel reply

// Auth is how a panel recognises us.
type Auth interface {
	// Login obtains the credential. It may return "" when the credential
	// lives in the client's cookie jar.
	Login(ctx context.Context, c *Client) (string, error)
	// Apply puts the credential on a request.
	Apply(r *http.Request, cred string)
}

// Options builds a Client.
type Options struct {
	Kind        string
	BaseURL     string
	Auth        Auth
	Timeout     time.Duration
	InsecureTLS bool
	Cookies     bool                  // keep a cookie jar (3x-ui sessions)
	Stale       func(status int) bool // which status means "log in again"; default 401
	Secrets     []string
	Log         *slog.Logger
}

// Client talks to one panel.
type Client struct {
	kind    string
	base    string
	hc      *http.Client
	auth    Auth
	stale   func(int) bool
	secrets []string
	log     *slog.Logger

	// exit says whether a failure was the outgoing server's.
	exit outgoing.Exit

	mu   sync.Mutex // guards the credential
	cred string
	ok   bool
	gen  uint64 // bumped on every login, so racing 401s log in once
}

// New builds a Client; it makes no request.
func New(o Options) *Client {
	tr := outgoing.Transport()
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: o.InsecureTLS} //nolint:gosec // the owner opts in per panel for self-signed certificates
	hc := &http.Client{Transport: tr, Timeout: o.Timeout}
	if hc.Timeout <= 0 {
		hc.Timeout = panel.DefaultTimeout
	}
	if o.Cookies {
		hc.Jar, _ = cookiejar.New(nil)
	}
	c := &Client{kind: o.Kind, base: strings.TrimRight(o.BaseURL, "/"), hc: hc, auth: o.Auth, exit: outgoing.FromEnv(),
		stale: o.Stale, secrets: o.Secrets, log: o.Log}
	if c.stale == nil {
		c.stale = func(s int) bool { return s == http.StatusUnauthorized }
	}
	if c.log == nil {
		c.log = slog.New(slog.DiscardHandler)
	}
	return c
}

// Do sends in as JSON (nil = no body) with the credential and decodes the
// reply into out (nil = ignore it). A stale credential is renewed once.
func (c *Client) Do(ctx context.Context, method, path string, in, out any) error {
	body, err := encode(in)
	if err != nil {
		return fmt.Errorf("%s %s: %w", c.kind, path, err)
	}
	cred, gen, err := c.credential(ctx)
	if err != nil {
		return err
	}
	status, data, err := c.send(ctx, method, path, body, func(r *http.Request) { c.auth.Apply(r, cred) })
	if err == nil && c.stale(status) {
		if cred, _, err = c.refresh(ctx, gen); err != nil {
			return err
		}
		status, data, err = c.send(ctx, method, path, body, func(r *http.Request) { c.auth.Apply(r, cred) })
	}
	if err != nil {
		return err
	}
	return c.finish(method, path, status, data, out)
}

// Optional is Do for a route a panel may simply not have: whatever the status,
// the credential is not renewed, so a missing route never causes a login.
func (c *Client) Optional(ctx context.Context, method, path string, out any) error {
	cred, _, err := c.credential(ctx)
	if err != nil {
		return err
	}
	status, data, err := c.send(ctx, method, path, nil, func(r *http.Request) { c.auth.Apply(r, cred) })
	if err != nil {
		return err
	}
	return c.finish(method, path, status, data, out)
}

// PostForm sends a form without a credential (the login call itself).
func (c *Client) PostForm(ctx context.Context, path string, form url.Values, out any) error {
	apply := func(r *http.Request) { r.Header.Set("Content-Type", "application/x-www-form-urlencoded") }
	status, data, err := c.send(ctx, http.MethodPost, path, []byte(form.Encode()), apply)
	if err != nil {
		return err
	}
	return c.finish(http.MethodPost, path, status, data, out)
}

// Get sends a GET without a credential (cookies, if any, still travel).
func (c *Client) Get(ctx context.Context, path string, out any) error {
	status, data, err := c.send(ctx, http.MethodGet, path, nil, func(*http.Request) {})
	if err != nil {
		return err
	}
	return c.finish(http.MethodGet, path, status, data, out)
}

// PostJSON sends a JSON body without a credential (a login that wants JSON).
func (c *Client) PostJSON(ctx context.Context, path string, in, out any) error {
	body, err := encode(in)
	if err != nil {
		return fmt.Errorf("%s %s: %w", c.kind, path, err)
	}
	status, data, err := c.send(ctx, http.MethodPost, path, body, func(*http.Request) {})
	if err != nil {
		return err
	}
	return c.finish(http.MethodPost, path, status, data, out)
}

func (c *Client) finish(method, path string, status int, data []byte, out any) error {
	if err := StatusError(c.kind, method, path, status); err != nil {
		return err
	}
	if out == nil || len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%s %s %s: unreadable reply: %w: %w", c.kind, method, path, panel.ErrUnavailable, err)
	}
	return nil
}

func (c *Client) send(ctx context.Context, method, path string, body []byte, apply func(*http.Request)) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, fmt.Errorf("%s %s: %w", c.kind, path, panel.ErrRejected)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	apply(req)
	start := time.Now()
	resp, err := c.hc.Do(req)
	if err != nil {
		return 0, nil, c.transportError(ctx, method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return 0, nil, c.transportError(ctx, method, path, err)
	}
	c.log.Debug("panel call", "kind", c.kind, "method", method, "path", path, "status", resp.StatusCode,
		"ms", time.Since(start).Milliseconds())
	return resp.StatusCode, data, nil
}

// transportError drops the URL net/http puts in its errors (a hiddify base URL
// holds a credential) and scrubs what is left.
func (c *Client) transportError(ctx context.Context, method, path string, err error) error {
	if ctx.Err() != nil {
		return fmt.Errorf("%s %s %s: %w", c.kind, method, path, ctx.Err())
	}
	// A connection already open through a dead edge only times out: ask before
	// blaming the panel, or a paid order would be refunded.
	if errors.Is(err, panel.ErrOutgoing) || c.exit.Down(ctx) {
		return fmt.Errorf("%s %s %s: %w: %w", c.kind, method, path, panel.ErrUnavailable, panel.ErrOutgoing)
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("%s %s %s: %w: %s", c.kind, method, path, panel.ErrUnavailable, Scrub(err.Error(), c.secrets))
}

func (c *Client) credential(ctx context.Context) (string, uint64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ok {
		return c.cred, c.gen, nil
	}
	return c.loginLocked(ctx)
}

// refresh logs in again unless another caller already did since gen.
func (c *Client) refresh(ctx context.Context, gen uint64) (string, uint64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ok && c.gen != gen {
		return c.cred, c.gen, nil
	}
	return c.loginLocked(ctx)
}

func (c *Client) loginLocked(ctx context.Context) (string, uint64, error) {
	cred, err := c.auth.Login(ctx, c)
	if err != nil {
		c.ok = false
		return "", c.gen, err
	}
	c.cred, c.ok = cred, true
	c.gen++
	c.log.Debug("panel login", "kind", c.kind)
	return c.cred, c.gen, nil
}

func encode(in any) ([]byte, error) {
	if in == nil {
		return nil, nil
	}
	return json.Marshal(in)
}

// StatusError sorts an HTTP status into the panel.Err… classes; nil for 2xx.
// It never includes the reply body, which could echo a credential.
func StatusError(kind, method, path string, status int) error {
	var class error
	switch {
	case status >= 200 && status < 300:
		return nil
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		class = panel.ErrAuth
	case status == http.StatusNotFound:
		class = panel.ErrNotFound
	case status == http.StatusConflict:
		class = panel.ErrExists
	case status == http.StatusRequestTimeout, status == http.StatusTooManyRequests, status >= 500:
		class = panel.ErrUnavailable
	default:
		class = panel.ErrRejected
	}
	return &HTTPError{Status: status, class: class, msg: fmt.Sprintf("%s %s %s: %v (HTTP %d)", kind, method, path, class, status)}
}

// HTTPError is a non-2xx answer, sorted into a panel.Err… class. Callers that
// must tell "route missing" (404) from "thing missing" read Status.
type HTTPError struct {
	Status int
	class  error
	msg    string
}

// Error implements error; it never includes the reply body.
func (e *HTTPError) Error() string { return e.msg }

// Unwrap gives the panel.Err… class.
func (e *HTTPError) Unwrap() error { return e.class }

// StatusOf is the HTTP status inside err, or 0 when err is not an HTTP answer.
func StatusOf(err error) int {
	var he *HTTPError
	if errors.As(err, &he) {
		return he.Status
	}
	return 0
}

// Scrub replaces every secret in s.
func Scrub(s string, secrets []string) string {
	for _, sec := range secrets {
		if sec != "" {
			s = strings.ReplaceAll(s, sec, "***")
		}
	}
	return s
}
