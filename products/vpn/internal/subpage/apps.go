package subpage

import (
	"encoding/base64"
	"html/template"
	"net/url"
	"strconv"

	"github.com/mrjvadi/products/vpn/internal/lang"
)

// App is one client the page explains. The steps are written for this
// product; the deep links follow the import schemes the apps publish (see the
// README of this package for the sources).
type App struct {
	ID   string
	Name string
	deep func(link, name string) string
}

// Platform is where the app runs, in the language code.
func (a App) Platform(code string) string {
	return lang.Own.Bundle().Printer(code).T("sub.app." + a.ID + ".platform")
}

// Steps are how to add the subscription in the app, in the language code.
func (a App) Steps(code string) []string {
	p, bundle := lang.Own.Bundle().Printer(code), lang.Own.Bundle()
	var out []string
	for n := 1; ; n++ {
		key := "sub.app." + a.ID + ".step." + strconv.Itoa(n)
		if _, ok := bundle.Find(p.Lang.Code, key); !ok {
			return out
		}
		out = append(out, p.T(key))
	}
}

// Apps lists the clients, in the order the page shows them.
func Apps() []App {
	return []App{v2rayngApp(), hiddifyApp(), happApp(), streisandApp(), clashApp(), shadowrocketApp()}
}

func v2rayngApp() App {
	return App{ID: "v2rayng", Name: "v2rayNG", deep: func(l, n string) string {
		return "v2rayng://install-sub/?url=" + url.QueryEscape(l) + "#" + url.PathEscape(n)
	}}
}

func hiddifyApp() App {
	return App{ID: "hiddify", Name: "Hiddify", deep: func(l, n string) string { return "hiddify://import/" + l + "#" + url.PathEscape(n) }}
}

func happApp() App {
	return App{ID: "happ", Name: "Happ", deep: func(l, _ string) string { return "happ://add/" + l }}
}

func streisandApp() App {
	return App{ID: "streisand", Name: "Streisand", deep: func(l, n string) string { return "streisand://import/" + l + "#" + url.PathEscape(n) }}
}

func clashApp() App {
	return App{ID: "clash", Name: "FlClash / Clash Verge", deep: func(l, n string) string {
		return "clash://install-config?url=" + url.QueryEscape(l) + "&name=" + url.QueryEscape(n)
	}}
}

func shadowrocketApp() App {
	return App{ID: "shadowrocket", Name: "Shadowrocket", deep: func(l, n string) string {
		return "sub://" + base64.StdEncoding.EncodeToString([]byte(l)) + "#" + url.PathEscape(n)
	}}
}

// DeepLink is the import link of an app for a subscription URL.
func (a App) DeepLink(link, name string) template.URL { return template.URL(a.deep(link, name)) } //nolint:gosec // app schemes around our own link; the name is escaped
