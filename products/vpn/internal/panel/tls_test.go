package panel

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestPinnedCertificateOnly(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	leaf := srv.Certificate()
	pin := CertFingerprint(leaf.Raw)

	get := func(cfg *tls.Config) error {
		tr := &http.Transport{TLSClientConfig: cfg}
		res, err := (&http.Client{Transport: tr}).Get(srv.URL)
		if err != nil {
			return err
		}
		_ = res.Body.Close()
		return nil
	}
	// Default verification refuses the self-signed certificate: no fallback.
	if err := get(TLSConfig(false, "", nil)); err == nil {
		t.Fatal("self-signed accepted by default")
	}
	// First use with the owner's choice reports the fingerprint to pin.
	var reported string
	if err := get(TLSConfig(true, "", func(fp string) error { reported = fp; return nil })); err != nil || reported != pin {
		t.Fatalf("first use: %v reported %q want %q", err, reported, pin)
	}
	// The pinned certificate is accepted; any other is refused.
	if err := get(TLSConfig(true, pin, nil)); err != nil {
		t.Fatalf("pinned: %v", err)
	}
	other := CertFingerprint([]byte("another certificate"))
	if err := get(TLSConfig(true, other, nil)); err == nil {
		t.Fatal("different certificate accepted under a pin")
	}
	// Owner choice off: a stored pin does not keep the exception alive.
	if err := get(TLSConfig(false, pin, nil)); err == nil {
		t.Fatal("self-signed accepted with the owner's choice off but a pin present")
	}
	// Insecure with no pin and nowhere to store one fails closed.
	if err := get(TLSConfig(true, "", nil)); err == nil {
		t.Fatal("accepted any certificate with no pin and no pin store")
	}
	// A pin that cannot be stored refuses the connection.
	if err := get(TLSConfig(true, "", func(string) error { return errPinStore })); err == nil {
		t.Fatal("accepted although the pin could not be stored")
	}
	// An expired leaf is refused even under the owner's choice.
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "panel"},
		NotBefore: time.Now().Add(-48 * time.Hour), NotAfter: time.Now().Add(-24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cfg := TLSConfig(true, CertFingerprint(der), nil)
	if err := cfg.VerifyPeerCertificate([][]byte{der}, nil); err == nil {
		t.Fatal("expired certificate accepted under its own pin")
	}
}

func TestRedirectPolicy(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		ok       bool
	}{
		{"https://panel.example/login", "https://panel.example/home", true},
		{"http://panel.example/login", "https://panel.example/login", true},
		{"https://panel.example/login", "http://panel.example/login", false},
		{"https://panel.example/login", "https://evil.example/login", false},
		{"http://panel.example/login", "http://127.0.0.1/admin", false},
		{"https://panel.example:8443/login", "https://panel.example:9443/login", false},
		{"https://panel.example/login", "https://panel.example:443/home", true},
	} {
		from, _ := url.Parse(tc.from)
		to, _ := url.Parse(tc.to)
		if got := SameHostRedirect(from, to); got != tc.ok {
			t.Errorf("%s -> %s: %v want %v", tc.from, tc.to, got, tc.ok)
		}
	}
}

var errPinStore = errors.New("pin store failed")
