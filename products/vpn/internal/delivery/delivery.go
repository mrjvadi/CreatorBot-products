// Package delivery is the one place that decides what a customer is given to
// connect with. The rule: a domain gets a subscription link, no domain gets
// the configs themselves.
//
//  1. The instance's own public address with the page switched on: the
//     service's page link (apps read the feed from the same URL).
//  2. Otherwise the panel's subscription link, when its host is a domain name.
//  3. Otherwise every config. Only when none can be had is an address-by-IP
//     subscription link better than nothing.
//
// Stored links are judged when they are shown; nothing is rewritten in the
// database.
package delivery

import (
	"strings"

	"github.com/mrjvadi/products/vpn/internal/linkaddr"
)

// Kind is what a customer receives.
type Kind int

// The answers of Decide.
const (
	Nothing      Kind = iota // there is nothing to connect with yet
	Page                     // the instance's own page link
	Subscription             // the panel's subscription link
	Configs                  // the configs themselves
)

// Result is what to hand over. URL is set for Page and Subscription, Configs
// for Configs.
type Result struct {
	Kind    Kind
	URL     string
	Configs []string
	// LastResort: the link is by IP address and is sent only because no
	// config could be had. It is never shown on a service card.
	LastResort bool
}

// Source is what is known about one service.
type Source struct {
	PageURL string   // the instance's page of the service, "" when there is none
	SubURL  string   // the panel's subscription link, or a stock config
	Links   []string // the account's configs, as far as they are known
}

// Decide applies the rule. rules are the panel's replacement address; a
// replacement domain counts only where it was applied.
func Decide(rules linkaddr.Rules, in Source) Result {
	if linkaddr.DomainURL(in.PageURL) {
		return Result{Kind: Page, URL: in.PageURL}
	}
	sub := rules.Link(in.SubURL)
	if linkaddr.DomainURL(sub) {
		return Result{Kind: Subscription, URL: sub}
	}
	configs := rules.Links(in.Links)
	if len(configs) == 0 && stock(sub) {
		configs = []string{sub}
	}
	switch {
	case len(configs) > 0:
		return Result{Kind: Configs, Configs: configs}
	case linkaddr.IsWeb(sub) && !linkaddr.LocalURL(sub):
		return Result{Kind: Subscription, URL: sub, LastResort: true}
	}
	return Result{}
}

// stock reports whether the stored text is itself a config (a sold stock
// line), not an address. A relative address is neither.
func stock(sub string) bool {
	return sub != "" && !strings.HasPrefix(sub, "/") && !linkaddr.IsWeb(sub)
}
