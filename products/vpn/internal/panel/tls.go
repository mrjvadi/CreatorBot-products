package panel

import (
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrCertPin means the panel presented a certificate other than the one the
// owner pinned for it: the connection is refused, never retried insecurely.
var ErrCertPin = errors.New("panel: certificate does not match the pinned fingerprint")

// CertFingerprint is the SHA-256 fingerprint of a leaf certificate, hex.
func CertFingerprint(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// TLSConfig builds the TLS settings for one panel (LAW-BOT-VPN-08).
//
// Default is full verification. The owner's per-panel self-signed choice
// never means "accept anything": once a fingerprint is pinned, only that
// exact leaf certificate is accepted (and only inside its validity window);
// before the first pin, the presented fingerprint is reported through
// onPin so the caller stores it (trust on first use, then pinned forever).
// A changed certificate after pinning is refused until the owner re-accepts.
func TLSConfig(insecure bool, pin string, onPin func(string) error) *tls.Config {
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if !insecure {
		// The owner's choice is off: full verification, pin ignored.
		return cfg
	}
	// Verification is replaced by the pin check below; without a pin yet
	// this is the single first-use connection the owner opted into.
	cfg.InsecureSkipVerify = true //nolint:gosec // replaced by VerifyPeerCertificate pin check
	cfg.VerifyPeerCertificate = func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
		if len(rawCerts) == 0 {
			return ErrCertPin
		}
		leaf, err := x509.ParseCertificate(rawCerts[0])
		if err != nil {
			return ErrCertPin
		}
		now := time.Now()
		if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
			return ErrCertPin
		}
		fp := CertFingerprint(rawCerts[0])
		if pin == "" {
			if onPin == nil {
				// No way to pin this first use (e.g. a subscription host
				// that is not the panel host): fail closed instead of
				// accepting any certificate forever.
				return ErrCertPin
			}
			if err := onPin(fp); err != nil {
				// A pin that cannot be stored must not become
				// accept-anything forever: refuse the connection.
				return ErrCertPin
			}
			return nil
		}
		if subtle.ConstantTimeCompare([]byte(strings.ToLower(pin)), []byte(fp)) != 1 {
			return ErrCertPin
		}
		return nil
	}
	return cfg
}

// CheckRedirect is the redirect policy for every panel client: at most 5
// hops, same host and port only, never https down to http. A panel (or a man in the
// middle of an http/insecure connection) must not replay the login form or
// a custom API-key header to another host.
func CheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("panel: too many redirects")
	}
	from, to := via[len(via)-1].URL, req.URL
	upgrade := from.Scheme == "http" && to.Scheme == "https" && from.Port() == "" && to.Port() == ""
	if !strings.EqualFold(from.Hostname(), to.Hostname()) || (effectivePort(from) != effectivePort(to) && !upgrade) {
		return errors.New("panel: redirect to another host or port refused")
	}
	if from.Scheme == "https" && to.Scheme != "https" {
		return errors.New("panel: redirect from https to http refused")
	}
	if to.Scheme != "http" && to.Scheme != "https" {
		return errors.New("panel: redirect scheme refused")
	}
	return nil
}

// SameHostRedirect is CheckRedirect for a URL pair, for tests and callers
// that follow redirects by hand.
func effectivePort(u *url.URL) string {
	if u.Port() != "" {
		return u.Port()
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

func SameHostRedirect(from, to *url.URL) bool {
	return CheckRedirect(&http.Request{URL: to}, []*http.Request{{URL: from}}) == nil
}
