package rest

import (
	"context"
	"fmt"
	"net/http"
	"net/url"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

// Bearer logs in with a form (the Marzban family) and sends the token it gets.
// With only a Token in the config the token is used as it is and never renewed.
type Bearer struct {
	LoginPath string
	Username  string
	Password  string
	Token     string
	Kind      string
}

// NewBearer builds the Bearer for a config.
func NewBearer(kind, loginPath string, cfg panel.Config) *Bearer {
	return &Bearer{Kind: kind, LoginPath: loginPath, Username: cfg.Username, Password: cfg.Password, Token: cfg.Token}
}

// Login implements Auth.
func (b *Bearer) Login(ctx context.Context, c *Client) (string, error) {
	if b.Username == "" && b.Password == "" {
		if b.Token == "" {
			return "", fmt.Errorf("%s: no credentials configured: %w", b.Kind, panel.ErrAuth)
		}
		return b.Token, nil
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	form := url.Values{"username": {b.Username}, "password": {b.Password}}
	if err := c.PostForm(ctx, b.LoginPath, form, &out); err != nil {
		return "", fmt.Errorf("login: %w", err)
	}
	if out.AccessToken == "" {
		return "", fmt.Errorf("%s login: no token in the reply: %w", b.Kind, panel.ErrAuth)
	}
	return out.AccessToken, nil
}

// Apply implements Auth.
func (b *Bearer) Apply(r *http.Request, cred string) { r.Header.Set("Authorization", "Bearer "+cred) }

// Header sends a fixed key in a header and has no login (Hiddify's API key).
type Header struct {
	Name  string
	Value string
}

// Login implements Auth.
func (h Header) Login(context.Context, *Client) (string, error) { return h.Value, nil }

// Apply implements Auth.
func (h Header) Apply(r *http.Request, cred string) { r.Header.Set(h.Name, cred) }

// FromConfig builds the Client every driver uses for cfg.
func FromConfig(kind string, cfg panel.Config, auth Auth, cookies bool, stale func(int) bool) *Client {
	return New(Options{Kind: kind, BaseURL: cfg.Root(), Auth: auth, Timeout: cfg.Timeout, InsecureTLS: cfg.InsecureTLS, CertPin: cfg.CertPin, OnCertPin: cfg.OnCertPin,
		Cookies: cookies, Stale: stale, Secrets: cfg.Secrets(), Log: cfg.Log})
}
