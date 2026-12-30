package main

import (
	"context"
	"net/http"
	"strings"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/run"
	"github.com/mrjvadi/products/vpn/internal/bot"
	"github.com/mrjvadi/products/vpn/internal/delivery"
	"github.com/mrjvadi/products/vpn/internal/linkaddr"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/switches"
	"github.com/mrjvadi/products/vpn/internal/web"
	"github.com/mrjvadi/products/vpn/internal/webapp"
)

// appBase is the address of the customer web app, "" when this instance cannot
// have one: it needs the platform's public address and a public URL that is
// https on a domain, which Telegram demands of a Mini App. No flag of its own.
func appBase(publicAddr, publicURL string) string {
	base := returnBase(publicAddr, publicURL)
	if base == "" {
		return ""
	}
	return base + bot.AppPath
}

// returnBase is the https domain the bot answers on, "" when it has none.
func returnBase(publicAddr, publicURL string) string {
	if publicAddr == "" || !strings.HasPrefix(publicURL, "https://") || !linkaddr.DomainURL(publicURL) {
		return ""
	}
	return strings.TrimRight(publicURL, "/")
}

// webAppAddress is where the bot's buttons point, "" while the owner's switch
// is off; nil when there is no app at all.
func webAppAddress(p *run.Process, sw *features.Service) func(context.Context) string {
	url := appBase(p.Inst.PublicAddr, p.Inst.PublicURL)
	if url == "" {
		return nil
	}
	return func(ctx context.Context) string {
		if !sw.On(ctx, switches.WebApp) {
			return ""
		}
		return url
	}
}

// newWebApp builds the app's handler, nil when the instance cannot have one.
func newWebApp(p *run.Process, st *store.Store, links *delivery.Resolver, live talk, token string) (http.Handler, error) {
	if appBase(p.Inst.PublicAddr, p.Inst.PublicURL) == "" {
		p.Log.Info("no public https address: the customer web app is not offered")
		return nil, nil
	}
	return webapp.New(webapp.Options{Store: st, Sales: live.sell, Links: links, Bot: live.chat, Words: live.words,
		Files: live.client.files, Invoices: live.client.stars, On: live.switches.On, Language: live.speech.Code,
		BotToken: token, Username: live.me.Username, Title: live.me.FirstName, Log: p.Log})
}

// openPublic builds the web app and serves it with the rest of what is public.
func openPublic(p *run.Process, st *store.Store, h *web.Handler, links *delivery.Resolver, live talk, token string,
	pageOn, apiOn bool,
) error {
	app, err := newWebApp(p, st, links, live, token)
	if err != nil {
		return err
	}
	return servePublic(p, st, h, app, links, live, pageOn, apiOn)
}

// whileOn serves h only while the owner's switch is on.
func whileOn(on func(context.Context) bool, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !on(r.Context()) {
			http.NotFound(w, r)
			return
		}
		h.ServeHTTP(w, r)
	})
}
