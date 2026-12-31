package panel

import (
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"
)

// DefaultTimeout bounds every call to a panel.
const DefaultTimeout = 15 * time.Second

// Config says how to reach one panel and where new accounts go. It carries
// secrets, so it never prints them: String, GoString and LogValue hide them.
type Config struct {
	Kind     string
	BaseURL  string // the panel's address; for hiddify it includes the secret proxy path
	Username string
	Password string
	// Token is a ready credential: the bearer token (marzban family) or the
	// API key (hiddify). Marzban-family panels use it instead of Username and
	// Password when those are empty.
	Token string
	// WebBasePath is the secret path a 3x-ui panel is served under (its
	// "URI path" setting, e.g. "/FhW9…/"), kept apart from the host. Empty
	// means BaseURL already holds it, or the panel has none.
	WebBasePath string
	// SubBaseURL is where subscription links are served when that is not
	// BaseURL (3x-ui and hiddify serve them elsewhere).
	SubBaseURL string
	// Inbounds is what a new account joins. By kind: marzban = protocol names
	// (default "vless"); marzneshin = service ids; pasarguard = group ids;
	// xui = exactly one inbound id; hiddify and manual ignore it.
	Inbounds    []string
	InsecureTLS bool // accept a self-signed certificate (the owner's choice per panel)
	// CertPin is the pinned SHA-256 leaf fingerprint for a self-signed
	// panel (LAW-BOT-VPN-08). Empty with InsecureTLS: first use reports the
	// fingerprint through OnCertPin and the caller stores it.
	CertPin   string
	OnCertPin func(string) error
	Timeout   time.Duration // 0 = DefaultTimeout
	Log       *slog.Logger  // nil = silent
}

// Secrets lists every value that must never reach an error or a log line.
func (c Config) Secrets() []string {
	var out []string
	for _, s := range []string{c.Password, c.Token, strings.Trim(c.WebBasePath, "/")} {
		if s != "" {
			out = append(out, s)
		}
	}
	if u, err := url.Parse(c.BaseURL); err == nil {
		if p := strings.Trim(u.Path, "/"); p != "" {
			out = append(out, p) // hiddify's proxy path is a credential
		}
		if u.User != nil {
			if pw, ok := u.User.Password(); ok && pw != "" {
				out = append(out, pw)
			}
		}
	}
	return out
}

// Validate checks what every remote driver needs.
func (c Config) Validate() error {
	u, err := url.Parse(c.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s: base url must be http(s)://host…: %w", c.Kind, ErrRejected)
	}
	return nil
}

// Root is the address every API path is added to: BaseURL plus WebBasePath.
func (c Config) Root() string {
	base := strings.TrimRight(c.BaseURL, "/")
	if p := strings.Trim(c.WebBasePath, "/"); p != "" {
		return base + "/" + p
	}
	return base
}

// String shows the kind and host only.
func (c Config) String() string {
	host := ""
	if u, err := url.Parse(c.BaseURL); err == nil {
		host = u.Host
	}
	return fmt.Sprintf("panel.Config{%s %s}", c.Kind, host)
}

// GoString keeps %#v from dumping the secrets.
func (c Config) GoString() string { return c.String() }

// LogValue keeps slog from dumping the secrets.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(slog.String("kind", c.Kind), slog.String("base", hostOf(c.BaseURL)))
}

func hostOf(raw string) string {
	if u, err := url.Parse(raw); err == nil {
		return u.Host
	}
	return ""
}

// Absolute makes a link the panel returned usable: a path ("/sub/abc") is
// joined to base's scheme and host; a full URL is returned as it is.
func Absolute(base, ref string) string {
	if ref == "" || !strings.HasPrefix(ref, "/") {
		return ref
	}
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return ref
	}
	return u.Scheme + "://" + u.Host + ref
}

// UnixOrZero is the panels' way to say "never": 0.
func UnixOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}
