package webapp

import (
	"errors"
	"net/http"

	"github.com/mrjvadi/products/vpn/internal/delivery"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/subpage"
)

type configView struct {
	Name string `json:"name"`
	Link string `json:"link"`
}

type appView struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Platform string   `json:"platform"`
	Steps    []string `json:"steps"`
	Link     string   `json:"link"`
}

type connectView struct {
	Kind       string       `json:"kind"`
	Link       string       `json:"link"`
	LastResort bool         `json:"last_resort"`
	Configs    []configView `json:"configs"`
	Apps       []appView    `json:"apps"`
}

var kinds = map[delivery.Kind]string{ //nolint:gochecknoglobals // a fixed table
	delivery.Nothing: "none", delivery.Page: "page", delivery.Subscription: "subscription", delivery.Configs: "configs",
}

// connect is what «connect» sends in the chat, chosen by the same rules.
func (a *app) connect(c *call) {
	v, ok := a.own(c)
	if !ok {
		return
	}
	out, err := a.Sales.Links(c.ctx, c.user, v.ID)
	switch {
	case errors.Is(err, sales.ErrNotYours):
		a.fail(c, http.StatusNotFound, "not_found")
		return
	case err != nil:
		a.broken(c, "links", err)
		return
	}
	// An unreadable panel record fails closed, as in the chat.
	p, err := a.Store.Panel(c.ctx, out.Service.PanelID)
	if err != nil {
		a.Log.Warn("connect: panel unreadable", "panel", v.PanelID, "err", err)
		a.broken(c, "panel", err)
		return
	}
	res := a.Links.For(c.ctx, out.Service, p, &panel.User{SubURL: out.SubURL, Links: out.Links})
	lines := res.Configs
	if res.Kind != delivery.Configs {
		lines = a.Links.Extra(res, p, out.Links)
	}
	a.ok(c, connectView{Kind: kinds[res.Kind], Link: res.URL, LastResort: res.LastResort,
		Configs: configViews(lines), Apps: a.apps(c, res.URL)})
}

func configViews(lines []string) []configView {
	out := []configView{}
	for _, l := range lines {
		name := ""
		if named := subpage.ConfigLines([]string{l}); len(named) == 1 {
			name = named[0].Name
		}
		out = append(out, configView{Name: name, Link: l})
	}
	return out
}

func (a *app) apps(c *call, link string) []appView {
	code := a.spoken(c.ctx)
	out := []appView{}
	for _, app := range subpage.Apps() {
		v := appView{ID: app.ID, Name: app.Name, Platform: app.Platform(code), Steps: app.Steps(code)}
		if v.Steps == nil {
			v.Steps = []string{}
		}
		if link != "" {
			v.Link = string(app.DeepLink(link, a.Title))
		}
		out = append(out, v)
	}
	return out
}
