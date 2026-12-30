package xui

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	"github.com/mrjvadi/products/kit/outgoing"
	"github.com/mrjvadi/products/vpn/internal/panel"
)

// Diagnosis codes of Probe: the one reason a 3x-ui connection does not work,
// or CodeOK.
const (
	CodeOK         = "ok"
	CodeBadAddress = "bad_address" // nothing answers there (DNS, refused, timeout, not http)
	CodeTLS        = "tls"         // https certificate rejected, or http/https mixed up
	CodeBadPath    = "bad_path"    // the host answers but this is not the panel's web path
	CodeAuth       = "auth"        // wrong token, or wrong username/password
	CodeNoInbounds = "no_inbounds" // connected, but the panel has no inbound to sell from
	CodeUnexpected = "unexpected"  // the panel answered in a way we cannot read
	CodeNoExit     = "no_exit"     // no outgoing server could carry the request
)

// Inbound is one inbound as the picker shows it.
type Inbound struct {
	ID       int    `json:"id"`
	Remark   string `json:"remark"`
	Protocol string `json:"protocol"`
	Port     int    `json:"port"`
	Enable   bool   `json:"enable"`
	Clients  int    `json:"clients"`
}

// Diagnosis is the result of Probe. It carries codes and inbound facts only,
// never a reply body or an error text, so it cannot echo a credential.
type Diagnosis struct {
	Code     string
	Inbounds []Inbound
	// SubURL and SubState say what the panel reports about its subscription
	// address; empty unless the code is CodeOK.
	SubURL   string
	Configs  bool // the panel hands out an account's configs
	SubState panel.SubState
}

// Probe logs in (or uses the token) and lists the inbounds of the panel in cfg,
// using only what cfg holds: Inbounds is not needed. It never changes anything.
func Probe(ctx context.Context, cfg panel.Config) Diagnosis {
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if u, err := url.Parse(cfg.BaseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Diagnosis{Code: CodeBadAddress}
	}
	jar, _ := cookiejar.New(nil)
	tr := outgoing.Transport()
	tr.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: cfg.InsecureTLS} //nolint:gosec // the owner opts in per panel for self-signed certificates
	pr := &prober{root: cfg.Root(), token: cfg.Token, hc: &http.Client{Transport: tr, Jar: jar, Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	defer tr.CloseIdleConnections()
	if cfg.Token == "" {
		if code := pr.login(ctx, cfg.Username, cfg.Password); code != "" {
			return Diagnosis{Code: code}
		}
	}
	d := pr.list(ctx)
	if d.Code == CodeOK {
		d.SubURL, d.SubState, d.Configs = subscriptionOf(ctx, cfg)
	}
	return d
}

// subscriptionOf asks fresh (never from the cache), ignoring a typed address:
// the owner wants to see what the panel itself says.
func subscriptionOf(ctx context.Context, cfg panel.Config) (string, panel.SubState, bool) {
	cfg.Inbounds, cfg.SubBaseURL = []string{"1"}, ""
	p, err := New(cfg)
	if err != nil {
		return "", panel.SubUnknown, false
	}
	address, state := p.askSubscription(ctx)
	return address, state, p.ServesConfigs(ctx)
}

type prober struct {
	root  string
	token string
	hc    *http.Client
}

// do sends one request; a transport failure is already a diagnosis code.
func (p *prober) do(ctx context.Context, method, path, ctype, body string) (status int, data []byte, code string) {
	req, err := http.NewRequestWithContext(ctx, method, p.root+path, strings.NewReader(body))
	if err != nil {
		return 0, nil, CodeBadAddress
	}
	req.Header.Set("Accept", "application/json")
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	if p.token != "" {
		req.Header.Set("Authorization", "Bearer "+p.token)
	}
	resp, err := p.hc.Do(req)
	if err != nil {
		return 0, nil, transportCode(err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err = io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return 0, nil, CodeBadAddress
	}
	return resp.StatusCode, data, ""
}

// transportCode sorts a connection failure: certificate and http/https
// mix-ups are "tls"; everything else (DNS, refused, timeout) "bad_address".
func transportCode(err error) string {
	var (
		unknown  x509.UnknownAuthorityError
		hostname x509.HostnameError
		invalid  x509.CertificateInvalidError
		record   tls.RecordHeaderError
	)
	switch {
	case errors.Is(err, panel.ErrOutgoing):
		return CodeNoExit
	case errors.As(err, &unknown), errors.As(err, &hostname), errors.As(err, &invalid), errors.As(err, &record),
		strings.Contains(err.Error(), "server gave HTTP response to HTTPS client"),
		strings.Contains(err.Error(), "tls:"), strings.Contains(err.Error(), "x509:"):
		return CodeTLS
	}
	return CodeBadAddress
}

func (p *prober) login(ctx context.Context, user, pass string) string {
	form := url.Values{"username": {user}, "password": {pass}}.Encode()
	status, data, code := p.do(ctx, http.MethodPost, "/login", "application/x-www-form-urlencoded", form)
	if code != "" {
		return code
	}
	if status == http.StatusBadRequest || status == http.StatusUnsupportedMediaType {
		body, _ := json.Marshal(map[string]string{"username": user, "password": pass})
		if status, data, code = p.do(ctx, http.MethodPost, "/login", "application/json", string(body)); code != "" {
			return code
		}
	}
	if status == http.StatusNotFound {
		return CodeBadPath
	}
	var env envelope
	if status >= 300 || json.Unmarshal(data, &env) != nil {
		return CodeBadPath // an html page or a redirect: not the panel's API
	}
	if !env.Success {
		return CodeAuth
	}
	return ""
}

func (p *prober) list(ctx context.Context) Diagnosis {
	status, data, code := p.do(ctx, http.MethodGet, "/panel/api/inbounds/list", "", "")
	if code != "" {
		return Diagnosis{Code: code}
	}
	switch {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return Diagnosis{Code: CodeAuth}
	case status == http.StatusNotFound:
		// 3x-ui hides its API from a caller it does not know, so a 404 is
		// either a wrong path or a wrong token: the login page tells which.
		if st, _, c := p.do(ctx, http.MethodGet, "/", "", ""); c == "" && st >= 200 && st < 400 && p.token != "" {
			return Diagnosis{Code: CodeAuth}
		}
		return Diagnosis{Code: CodeBadPath}
	case status >= 300:
		return Diagnosis{Code: CodeUnexpected}
	}
	return readInbounds(data)
}

// readInbounds turns the list reply into the diagnosis.
func readInbounds(data []byte) Diagnosis {
	var env envelope
	if json.Unmarshal(data, &env) != nil {
		return Diagnosis{Code: CodeBadPath}
	}
	if !env.Success {
		return Diagnosis{Code: CodeAuth}
	}
	var all []inboundDoc
	if json.Unmarshal(env.Obj, &all) != nil {
		return Diagnosis{Code: CodeUnexpected}
	}
	if len(all) == 0 {
		return Diagnosis{Code: CodeNoInbounds, Inbounds: []Inbound{}}
	}
	out := make([]Inbound, 0, len(all))
	for _, in := range all {
		out = append(out, Inbound{ID: in.ID, Remark: in.Remark, Protocol: in.Protocol, Port: in.Port, Enable: in.Enable,
			Clients: len(in.clients())})
	}
	return Diagnosis{Code: CodeOK, Inbounds: out}
}
