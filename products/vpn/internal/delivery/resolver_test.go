package delivery_test

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/delivery"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/hiddify"
	"github.com/mrjvadi/products/vpn/internal/panel/marzneshin"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const feedLink = "vless://id@h.example.com:443#a"

// feed serves a base64 subscription and remembers what was asked.
func feed(asked *[]string) func(context.Context, string, string, bool, string, func(string) error) ([]byte, error) {
	return func(_ context.Context, u, _ string, _ bool, _ string, _ func(string) error) ([]byte, error) {
		*asked = append(*asked, u)
		return []byte(base64.StdEncoding.EncodeToString([]byte(feedLink + "\nhttps://not.a.config/\n"))), nil
	}
}

// Drivers that return no configs: they are read from the subscription feed.
func TestConfigsAreReadFromTheFeed(t *testing.T) {
	hid := httptest.NewServer(paneltest.NewHiddify("/p", "key").Handler())
	defer hid.Close()
	mzn := httptest.NewServer(paneltest.NewMarzneshin("a", "b").Handler())
	defer mzn.Close()
	drivers := map[string]func() (panel.Panel, error){
		"hiddify": func() (panel.Panel, error) {
			return hiddify.New(panel.Config{Kind: panel.KindHiddify, BaseURL: hid.URL + "/p", Token: "key", SubBaseURL: "http://203.0.113.5/u"})
		},
		"marzneshin": func() (panel.Panel, error) {
			return marzneshin.New(panel.Config{Kind: panel.KindMarzneshin, BaseURL: mzn.URL, Username: "a", Password: "b", Inbounds: []string{"1"}})
		},
	}
	for name, open := range drivers {
		drv, err := open()
		if err != nil {
			t.Fatal(name, err)
		}
		made, err := drv.CreateUser(t.Context(), panel.CreateRequest{Username: "carol_01", ExpiresAt: time.Now().Add(time.Hour)})
		if err != nil || made.SubURL == "" || len(made.Links) != 0 {
			t.Fatal(name, err, made)
		}
		var asked []string
		r := &delivery.Resolver{Fetch: feed(&asked), Open: func(context.Context, store.Panel) (panel.Panel, error) { return drv, nil }}
		got := r.For(t.Context(), store.Service{Username: "carol_01", SubURL: made.SubURL}, store.Panel{}, made)
		if got.Kind != delivery.Configs || !slices.Equal(got.Configs, []string{feedLink}) || !slices.Equal(asked, []string{made.SubURL}) {
			t.Fatal(name, got, asked)
		}
	}
}

// A 3x-ui panel without a domain: a bad certificate the owner accepted, the
// feed on another port than the panel. The customer gets the configs, not the
// address by IP.
func TestConfigsAreReadFromAFeedWithABadCertificateOnAnotherPort(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString([]byte(feedLink))))
	}))
	defer srv.Close()
	v := store.Service{SubURL: srv.URL + "/sub/x"}
	var pinned string
	r := &delivery.Resolver{PinStore: func(_ context.Context, _ int, fp string) error { pinned = fp; return nil }}
	got := r.For(t.Context(), v, store.Panel{InsecureTLS: true, Host: "127.0.0.1:1"}, nil)
	if pinned == "" {
		t.Fatal("first-use fingerprint was not pinned")
	}
	if got.Kind != delivery.Configs || !slices.Equal(got.Configs, []string{feedLink}) {
		t.Fatal(got)
	}
	if got := r.For(t.Context(), v, store.Panel{Host: "127.0.0.1:1"}, nil); got.Kind == delivery.Configs {
		t.Fatal("a bad certificate was accepted without the owner's choice")
	}
}

// A feed that cannot be read leaves nothing: the panel's own link, by IP or
// by domain, is never handed to the customer (LAW-BOT-VPN-10).
func TestAnUnreadableFeedNeverLeavesThePanelsLink(t *testing.T) {
	r := &delivery.Resolver{Fetch: func(context.Context, string, string, bool, string, func(string) error) ([]byte, error) {
		return nil, errors.New("down")
	}}
	v := store.Service{SubURL: "http://203.0.113.9/sub/x"}
	got := r.For(t.Context(), v, store.Panel{}, nil)
	if got.Kind != delivery.Nothing || got.URL != "" {
		t.Fatal(got)
	}
	if r.Address(t.Context(), v, store.Panel{}) != "" {
		t.Fatal("a card must not show it")
	}
}

type oneToken struct{}

func (oneToken) SubToken(context.Context, int64) (string, error) {
	return "abcdefghijklmnopqrstuvwxyz012345", nil
}

// The page is offered only while the server serves it and the owner's switch is
// on; a subscription address that is the bot's own host is never handed out.
func TestThePageFollowsTheSwitchAndTheBotsHostIsNoSubscription(t *testing.T) {
	on := true
	r := &delivery.Resolver{Tokens: oneToken{}, PageOn: true, PublicURL: "https://shop.example.com",
		PageSwitch: func(context.Context) bool { return on }}
	v := store.Service{ID: 1, SubURL: "https://panel.example.net/sub/x"}
	if got := r.For(t.Context(), v, store.Panel{}, nil); got.Kind != delivery.Page {
		t.Fatal(got)
	}
	on = false
	if got := r.For(t.Context(), v, store.Panel{}, nil); got.URL == v.SubURL {
		t.Fatal("the panel's link was handed out with the page off", got)
	}
	v.SubURL = "https://shop.example.com/sub/x"
	if got := r.For(t.Context(), v, store.Panel{Host: "127.0.0.1:1"}, nil); got.URL == v.SubURL {
		t.Fatal("the bot's own host was handed out as a subscription", got)
	}
}
