package subpage

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/outgoing"
	"github.com/mrjvadi/products/kit/ratelimit"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Source is what the public surface reads; *store.Store implements it.
type Source interface {
	ServiceBySubToken(ctx context.Context, token string) (store.Service, error)
	Panel(ctx context.Context, id int) (store.Panel, error)
	SubPage(ctx context.Context) (store.SubPage, error)
	Settings(ctx context.Context) (map[string]string, error)
	SetPanelCertPin(ctx context.Context, id int, fingerprint string) error
}

// Fetcher downloads a panel's subscription for the feed. The URL is the
// panel's own and never leaves this process. insecure accepts a self-signed
// certificate, the owner's choice for that panel.
type Fetcher func(ctx context.Context, rawURL, userAgent string, insecure bool, certPin string, onPin func(string) error) ([]byte, error)

// Options builds a Handler.
type Options struct {
	Store Source
	// BaseURL is the instance's canonical public address (PRODUCT_PUBLIC_URL);
	// every link on the page is built from it, never from the Host header.
	BaseURL string
	Fetch   Fetcher // nil: HTTP GET with limits
	Now     func() time.Time
	Loc     *time.Location // dates of the page; nil = UTC
	Log     *slog.Logger
	// Configs are a service's configs when the panel gives no subscription
	// link; the feed is then made from them. nil: such a feed is unavailable.
	Configs func(ctx context.Context, v store.Service, p store.Panel) []string
	// Lines applies the panel's replacement address and our hosts to a
	// service's configs; hosted false: the body is served as it came.
	Lines func(ctx context.Context, v store.Service, p store.Panel, links []string) (lines []string, hosted bool, err error)
	// Sub is the list of a service with a sub, which replaces the panel's
	// subscription; nil, or false: the usual feed.
	Sub func(ctx context.Context, v store.Service) (lines []string, ok bool, err error)
	// ShowConfigs says the page lists the configs themselves; nil: it does not.
	ShowConfigs func(context.Context) bool
	// Language is the bot's language, which the page follows; nil: Persian.
	Language func(context.Context) string
	// Rate: requests per second and burst per client; Misses is the same for
	// requests with an unknown token. Zero values take the defaults.
	Rate, Burst, MissRate, MissBurst float64
}

// Handler is the public surface: /s/{token}, /s/{token}/feed, /s/{token}/logo.
type Handler struct {
	Options
	mux    *http.ServeMux
	all    *ratelimit.Limiter
	misses *ratelimit.Limiter

	mu     sync.Mutex
	cache  map[cacheKey]cached
	cached int // bytes held by cache
}

// cacheKey includes the address, so a replaced panel link is never answered
// with the old one's body.
type cacheKey struct {
	id  int64
	url string
}

type cached struct {
	body []byte
	at   time.Time
}

const (
	feedCacheTTL   = 30 * time.Second
	feedCacheMax   = 512
	feedCacheBytes = 16 << 20
	updateInterval = 6 // hours, profile-update-interval
	maxFeedBytes   = 4 << 20
	fetchAgent     = "v2rayN/6.45"
	limiterMax     = 20000 // client addresses remembered
)

// New builds the public handler.
func New(o Options) (*Handler, error) {
	if o.Store == nil {
		return nil, errors.New("subpage: a store is required")
	}
	o.defaults()
	h := &Handler{Options: o, mux: http.NewServeMux(), cache: map[cacheKey]cached{},
		all:    ratelimit.New(o.Rate, int(o.Burst), limiterMax, o.Now),
		misses: ratelimit.New(o.MissRate, int(o.MissBurst), limiterMax, o.Now)}
	h.mux.HandleFunc("GET /s/{token}", h.page)
	h.mux.HandleFunc("GET /s/{token}/feed", h.feed)
	h.mux.HandleFunc("GET /s/{token}/logo", h.logo)
	return h, nil
}

func (o *Options) defaults() {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Fetch == nil {
		o.Fetch = httpFetch
	}
	if o.Loc == nil {
		o.Loc = time.UTC
	}
	o.BaseURL = strings.TrimRight(o.BaseURL, "/")
	o.Rate = cmp.Or(o.Rate, 2)
	o.Burst = cmp.Or(o.Burst, 40)
	o.MissRate = cmp.Or(o.MissRate, 0.2)
	o.MissBurst = cmp.Or(o.MissBurst, 8)
}

// ServeHTTP rate-limits, then routes. Everything that is not a known path
// answers the same bare 404 as an unknown token.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	hd := w.Header()
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Referrer-Policy", "no-referrer")
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Robots-Tag", "noindex, nofollow, noarchive")
	ip := ratelimit.ClientIP(r)
	if !h.all.Allow(ip) {
		w.Header().Set("Retry-After", "10")
		http.Error(w, "Too Many Requests", http.StatusTooManyRequests)
		return
	}
	// An unknown path is a miss too: scanning for tokens is what the strict bucket is for.
	if _, pat := h.mux.Handler(r); pat == "" {
		h.miss(w, ip)
		return
	}
	r = r.WithContext(context.WithValue(r.Context(), ipKey{}, ip))
	h.mux.ServeHTTP(w, r)
}

type ipKey struct{}

// miss answers a request that matched nothing; after a few from one address
// it answers 429 instead, which tells a scanner to stop. Guessing is hopeless
// anyway (192-bit tokens); a valid token is never blocked by misses, because
// many customers share one address.
func (h *Handler) miss(w http.ResponseWriter, ip string) {
	if !h.misses.Allow(ip) {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "Too Many Requests", http.StatusTooManyRequests)
		return
	}
	http.Error(w, "Not Found", http.StatusNotFound)
}

// lookup finds the live service of a token or answers the uniform 404.
func (h *Handler) lookup(w http.ResponseWriter, r *http.Request) (store.Service, bool) {
	svc, err := h.Store.ServiceBySubToken(r.Context(), r.PathValue("token"))
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			h.Log.Warn("sub page lookup failed", "err", err)
			http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
			return store.Service{}, false
		}
		ip, _ := r.Context().Value(ipKey{}).(string)
		h.miss(w, ip)
		return store.Service{}, false
	}
	return svc, true
}

func (h *Handler) pageURL(token string) string {
	if h.BaseURL == "" {
		return ""
	}
	return h.BaseURL + "/s/" + token
}

// Link is the public URL of a token's page and feed ("" when there is no base address).
func Link(base, token string) string {
	if base == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + "/s/" + token
}

// namesAny reports whether the client's User-Agent names one of apps.
func namesAny(ua string, apps ...string) bool {
	ua = strings.ToLower(ua)
	for _, a := range apps {
		if strings.Contains(ua, a) {
			return true
		}
	}
	return false
}

// wantsFeed decides between the page and the feed on the same URL: an app
// pasted this link, a browser opened it.
func wantsFeed(r *http.Request) bool {
	if r.URL.Query().Get("format") != "" || r.URL.Query().Get("feed") == "1" {
		return true
	}
	ua := r.UserAgent()
	// No bare "meta": Meta's in-app browsers name themselves "MetaIAB".
	return namesAny(ua, "v2ray", "hiddify", "happ", "streisand", "clash", "mihomo", "flclash", "stash", "shadowrocket",
		"sing-box", "singbox", "nekobox", "nekoray", "v2box", "quantumult", "surge", "loon", "karing", "okhttp", "curl", "wget",
		"go-http", "python", "dart", "cfnetwork") || !namesAny(ua, "mozilla")
}

// wantsClash: ?format=clash, or the client names itself a Clash family app.
func wantsClash(r *http.Request) bool {
	switch r.URL.Query().Get("format") {
	case "clash":
		return true
	case "":
	default:
		return false
	}
	return namesAny(r.UserAgent(), "clash", "mihomo", "flclash", "stash")
}

func (h *Handler) page(w http.ResponseWriter, r *http.Request) {
	svc, ok := h.lookup(w, r)
	if !ok {
		return
	}
	if wantsFeed(r) {
		h.serveFeed(w, r, svc)
		return
	}
	cfg, err := h.Store.SubPage(r.Context())
	if err != nil {
		h.Log.Warn("sub page settings failed", "err", err)
		http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
		return
	}
	nonce := newNonce()
	body, err := Render(h.view(r, svc, cfg, nonce))
	if err != nil {
		h.Log.Error("sub page render failed", "err", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	hd := w.Header()
	hd.Set("Content-Type", "text/html; charset=utf-8")
	hd.Set("Content-Security-Policy", "default-src 'none'; img-src 'self' data:; style-src 'unsafe-inline'; script-src 'nonce-"+nonce+"'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	hd.Set("X-Frame-Options", "DENY")
	_, _ = w.Write(body)
}

func (h *Handler) view(r *http.Request, svc store.Service, cfg store.SubPage, nonce string) View {
	code := h.pickLang(r)
	v := View{Style: Style{Brand: cfg.Brand, Look: cfg.Look, Accent: cfg.Accent, Background: cfg.Background,
		Foreground: cfg.Foreground, SupportURL: cfg.SupportURL},
		Lang: code, Title: svc.ProductTitle, Status: svc.Status, Used: svc.UsedBytes, Volume: svc.VolumeBytes,
		ExpiresAt: svc.ExpiresAt, Now: h.Now(), Loc: h.Loc, Link: h.pageURL(r.PathValue("token")), Nonce: nonce,
		LangSwitch: "?lang=" + next(code).Code}
	v.Configs, v.ShowConfigs = h.configs(r.Context(), svc)
	// The banner is decoration: unreadable settings only hide it.
	if stored, err := h.Store.Settings(r.Context()); err == nil {
		v.Banner = settings.ParseAnnouncement(stored).Shown(v.Now)
	}
	if len(cfg.Logo) > 0 {
		v.LogoSrc = template.URL("/s/" + url.PathEscape(r.PathValue("token")) + "/logo?v=" + strconv.FormatInt(cfg.UpdatedAt.Unix(), 10)) //nolint:gosec // a path on this host, the token is URL-safe
	}
	return v
}

// pickLang is the language the visitor switched to, else the bot's.
func (h *Handler) pickLang(r *http.Request) string {
	if code := r.URL.Query().Get("lang"); lang.Own.Bundle().Has(code) {
		return code
	}
	if h.Language != nil {
		return h.Language(r.Context())
	}
	return kitlang.Default
}

func newNonce() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	// URL alphabet: html/template writes a "+" as an entity.
	return base64.RawURLEncoding.EncodeToString(b)
}

func (h *Handler) logo(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.lookup(w, r); !ok {
		return
	}
	cfg, err := h.Store.SubPage(r.Context())
	if err != nil || len(cfg.Logo) == 0 {
		http.Error(w, "Not Found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_, _ = w.Write(cfg.Logo)
}

func (h *Handler) feed(w http.ResponseWriter, r *http.Request) {
	svc, ok := h.lookup(w, r)
	if !ok {
		return
	}
	h.serveFeed(w, r, svc)
}

// serveFeed answers an app: the panel's subscription for this service, with
// our own usage numbers in the standard headers, or the Clash/Meta profile.
func (h *Handler) serveFeed(w http.ResponseWriter, r *http.Request, svc store.Service) {
	body, err := h.customerBody(r.Context(), svc)
	if err != nil {
		w.Header().Set("Retry-After", "30")
		http.Error(w, "Service Unavailable", http.StatusServiceUnavailable)
		return
	}
	cfg, _ := h.Store.SubPage(r.Context())
	title := cfg.Brand
	if title == "" {
		title = svc.ProductTitle
	}
	h.feedHeaders(w.Header(), r, svc, cfg, title)
	if wantsClash(r) {
		// Always built from our final lines, never the panel's own profile
		// passed through (LAW-BOT-VPN-10).
		out := []byte(ClashProfile(ParseLinks(body)).YAML)
		w.Header().Set("Content-Type", "text/yaml; charset=utf-8")
		attachment(w.Header(), title+".yaml")
		_, _ = w.Write(out)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	attachment(w.Header(), title)
	_, _ = w.Write(body)
}

// customerBody is the subscription as the customer gets it, in the feed and on
// the page: always built by us (LAW-BOT-VPN-10). The panel's body is only
// read for its lines; it is never passed through as it came.
func (h *Handler) customerBody(ctx context.Context, svc store.Service) ([]byte, error) {
	body, composed, err := h.body(ctx, svc)
	if err != nil || composed {
		return body, err
	}
	p, err := h.Store.Panel(ctx, svc.PanelID)
	if err != nil {
		// Fail closed: without the panel record we cannot build our list,
		// and the panel's raw body is never the answer.
		h.Log.Warn("sub feed: panel record unreadable", "service", svc.ID)
		return nil, errors.New("panel record")
	}
	return h.shown(ctx, svc, p, body)
}

// body is what the feed is made from: the composed list of a sub, else the
// lines read from the panel's subscription.
func (h *Handler) body(ctx context.Context, svc store.Service) (body []byte, composed bool, err error) {
	if h.Sub != nil {
		lines, ok, err := h.Sub(ctx, svc)
		if err != nil {
			return nil, false, err // fail closed, never the panel raw
		}
		if ok {
			return []byte(base64.StdEncoding.EncodeToString([]byte(strings.Join(lines, "\n")))), true, nil
		}
	}
	body, err = h.upstream(ctx, svc)
	return body, false, err
}

// shown builds our list from the panel's lines: our hosts and display lines
// when a host is on, else the filtered lines with the replacement address.
// A body with no line of ours in it (a ready Clash profile, a comment page)
// is a temporary error, never passed through (LAW-BOT-VPN-10).
func (h *Handler) shown(ctx context.Context, svc store.Service, p store.Panel, body []byte) ([]byte, error) {
	links := shareOnly(ParseLinks(body))
	if len(links) == 0 {
		return nil, errors.New("no lines of ours")
	}
	if h.Lines != nil {
		lines, hosted, err := h.Lines(ctx, svc, p, links)
		if err != nil {
			return nil, err
		}
		if hosted {
			return []byte(base64.StdEncoding.EncodeToString([]byte(strings.Join(lines, "\n")))), nil
		}
		links = lines
	} else {
		links = p.LinkRules().Unless(h.BaseURL).Links(links)
	}
	return []byte(base64.StdEncoding.EncodeToString([]byte(strings.Join(links, "\n")))), nil
}

// shareOnly keeps the config lines of a body: no web addresses, no comments.
func shareOnly(links []string) []string {
	var out []string
	for _, l := range links {
		scheme, _, found := strings.Cut(l, "://")
		if !found {
			continue
		}
		switch strings.ToLower(scheme) {
		case "vless", "vmess", "trojan", "ss", "ssr", "hysteria", "hysteria2", "hy2", "tuic", "wireguard", "wg", "socks", "socks5":
			out = append(out, l)
		}
	}
	return out
}

func (h *Handler) feedHeaders(hd http.Header, r *http.Request, svc store.Service, cfg store.SubPage, title string) {
	hd.Set("Subscription-Userinfo", UserInfo(svc.UsedBytes, svc.VolumeBytes, svc.ExpiresAt))
	hd.Set("Profile-Title", "base64:"+base64.StdEncoding.EncodeToString([]byte(title)))
	hd.Set("Profile-Update-Interval", strconv.Itoa(updateInterval))
	hd.Set("Profile-Web-Page-URL", h.pageURL(r.PathValue("token")))
	if cfg.SupportURL != "" {
		hd.Set("Support-Url", cfg.SupportURL)
	}
}

// attachment names the download; the name is the owner's text, so it is encoded.
func attachment(hd http.Header, name string) {
	hd.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
}

// UserInfo is the value of the Subscription-Userinfo header every client
// reads: upload, download, total and expire (seconds). Unlimited volume and
// no end date leave total and expire out.
func UserInfo(used, total int64, expires *time.Time) string {
	s := fmt.Sprintf("upload=0; download=%d", used)
	if total > 0 {
		s += fmt.Sprintf("; total=%d", total)
	}
	if expires != nil {
		s += fmt.Sprintf("; expire=%d", expires.Unix())
	}
	return s
}

// upstream is the panel's subscription body for a service, cached briefly so
// many clients refreshing at once do not become many requests on the panel.
func (h *Handler) upstream(ctx context.Context, svc store.Service) ([]byte, error) {
	switch {
	case svc.SubURL == "", strings.HasPrefix(svc.SubURL, "/"):
		// A relative address could not be made absolute: it is not a config.
		return h.built(ctx, svc)
	case !strings.HasPrefix(svc.SubURL, "http://") && !strings.HasPrefix(svc.SubURL, "https://"):
		// A stock config: the stored text is the subscription.
		return []byte(svc.SubURL), nil
	}
	key, now := cacheKey{svc.ID, svc.SubURL}, h.Now()
	h.mu.Lock()
	c, ok := h.cache[key]
	h.mu.Unlock()
	if ok && now.Sub(c.at) < feedCacheTTL {
		return c.body, nil
	}
	// A fixed, neutral agent: a panel answers a browser with its own HTML page,
	// and the format a client wants is decided here, not by the panel.
	p, err := h.Store.Panel(ctx, svc.PanelID)
	var onPin func(string) error
	if err == nil && PinCapture(p, svc.SubURL) {
		onPin = func(fp string) error { return h.Store.SetPanelCertPin(ctx, p.ID, fp) }
	}
	body, err := Download(ctx, h.Fetch, svc.SubURL, err == nil && SelfSigned(p, svc.SubURL), PinFor(p, svc.SubURL), onPin)
	if err != nil {
		// The error may carry the panel's address: log nothing from it.
		h.Log.Warn("sub feed: panel did not answer", "service", svc.ID)
		return nil, errors.New("upstream")
	}
	h.remember(key, cached{body: body, at: now})
	return body, nil
}

// remember keeps a body, emptying the cache when it is full.
func (h *Handler) remember(key cacheKey, c cached) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.cache) >= feedCacheMax || h.cached+len(c.body) > feedCacheBytes {
		clear(h.cache)
		h.cached = 0
	}
	h.cached += len(c.body) - len(h.cache[key].body)
	h.cache[key] = c
}

// SelfSigned says the owner accepted a self-signed certificate for the panel
// that serves this subscription. The port does not matter: 3x-ui serves the
// feed on its own port with the panel's certificate. It never applies to
// another host.
func SelfSigned(p store.Panel, subURL string) bool {
	if !p.InsecureTLS {
		return false
	}
	u, err := url.Parse(subURL)
	if err != nil {
		return false
	}
	own := func(host string) bool { return host != "" && strings.EqualFold(u.Hostname(), host) }
	base, _ := url.Parse(p.SubBaseURL)
	return own((&url.URL{Host: p.Host}).Hostname()) || (base != nil && own(base.Hostname()))
}

// PinFor is the pinned fingerprint for this subscription host, or "" when
// the owner's self-signed choice does not cover it.
func PinFor(p store.Panel, subURL string) string {
	if SelfSigned(p, subURL) {
		return p.CertPin
	}
	return ""
}

// PinCapture says a first-use fingerprint from this feed may be stored as
// the panel pin: only when the feed host is the panel host itself, never a
// different subscription host whose certificate is not the panel's.
func PinCapture(p store.Panel, subURL string) bool {
	u, err := url.Parse(subURL)
	if err != nil || !p.InsecureTLS || p.CertPin != "" {
		return false
	}
	return strings.EqualFold(u.Hostname(), (&url.URL{Host: p.Host}).Hostname())
}

// Download reads a panel's subscription with the limits of this package. fetch
// nil is the default downloader. The fixed, neutral agent matters: a panel
// answers a browser with its own HTML page.
func Download(ctx context.Context, fetch Fetcher, rawURL string, insecure bool, certPin string, onPin func(string) error) ([]byte, error) {
	if fetch == nil {
		fetch = httpFetch
	}
	body, err := fetch(ctx, rawURL, fetchAgent, insecure, certPin, onPin)
	if err != nil {
		return nil, err
	}
	// An HTML answer is an error or login page of the panel: never pass it on.
	if bytes.HasPrefix(bytes.TrimSpace(body), []byte("<")) {
		return nil, errors.New("subpage: not a subscription")
	}
	return body, nil
}

// built is the feed made from the service's configs, in the usual base64 form.
func (h *Handler) built(ctx context.Context, svc store.Service) ([]byte, error) {
	key, now := cacheKey{id: svc.ID}, h.Now()
	h.mu.Lock()
	c, ok := h.cache[key]
	h.mu.Unlock()
	if ok && now.Sub(c.at) < feedCacheTTL {
		return c.body, nil
	}
	p, err := h.Store.Panel(ctx, svc.PanelID)
	if err != nil || h.Configs == nil {
		return nil, errors.New("no subscription")
	}
	links := h.Configs(ctx, svc, p)
	if len(links) == 0 {
		return nil, errors.New("no subscription")
	}
	// The lines only: customerBody builds our list from them, once.
	body := []byte(strings.Join(links, "\n"))
	h.remember(key, cached{body: body, at: now})
	return body, nil
}

// sameServer allows a redirect only to the host that was asked (also as the
// https upgrade of it), so a panel cannot send this process to another
// internal address.
func sameServer(from, to *url.URL) bool {
	if !strings.EqualFold(from.Hostname(), to.Hostname()) {
		return false
	}
	if from.Scheme == to.Scheme {
		return from.Port() == to.Port()
	}
	return from.Scheme == "http" && to.Scheme == "https" && from.Port() == "" && to.Port() == ""
}

// httpFetch downloads with a short timeout, a size cap and at most three
// redirects on the same server.
func httpFetch(ctx context.Context, rawURL, ua string, insecure bool, certPin string, onPin func(string) error) ([]byte, error) {
	tr := outgoing.Transport()
	tr.DisableKeepAlives = true
	tr.TLSClientConfig = panel.TLSConfig(insecure, certPin, onPin)
	cl := &http.Client{Transport: tr, Timeout: 12 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 3 || !sameServer(via[len(via)-1].URL, req.URL) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", ua)
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxFeedBytes+1))
	if err != nil || len(b) > maxFeedBytes {
		return nil, errors.New("bad body")
	}
	return b, nil
}
