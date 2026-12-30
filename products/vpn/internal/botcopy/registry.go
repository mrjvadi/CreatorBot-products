// Package botcopy is every word and button a customer of the VPN bot reads:
// the declaration the panel edits and the bot sends through (kit/bottext).
// What only an admin sees stays out.
package botcopy

import (
	"slices"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/vpn/internal/lang"
)

// The groups of the panel's list: catalogue keys.
const (
	groupStart   = "group.start"
	groupBuy     = "group.buy"
	groupPay     = "group.pay"
	groupWallet  = "group.wallet" //nolint:gosec // a heading, not a secret
	groupService = "group.service"
	groupConnect = "group.connect"
	groupNotice  = "group.notice"
)

// LinkMax is the longest subscription link a text may hold; a longer one is
// sent on its own, so a link is never cut.
const LinkMax = 2048

// filed is a text whose words are in internal/lang.
func filed(group, key string, vars ...bottext.Var) bottext.Text {
	m := "text." + key
	return bottext.Text{Key: key, Group: lang.Own.FA(group), GroupMsg: group, Title: lang.Own.FA(m + ".title"), When: lang.Own.FA(m + ".when"),
		Default: lang.Own.FA(m), Vars: vars}
}

func require(t bottext.Text, names ...string) bottext.Text { t.Required = names; return t }

// naming gives a text the buttons its words name.
func naming(t bottext.Text, buttons ...string) bottext.Text { t.Buttons = buttons; return t }

// value is a value named in internal/lang: its label and sample are var.<id>.
func value(name, id string, kind bottext.Kind, limit int) bottext.Var {
	return bottext.Var{Name: name, Label: lang.Own.FA("var." + id + ".label"), Sample: lang.Own.FA("var." + id + ".sample"),
		Kind: kind, Max: limit}
}

func words(name string, limit int) bottext.Var { return value(name, name, bottext.KindText, limit) }

func money(name string) bottext.Var { return value(name, name, bottext.KindMoney, 128) }

func number(name string) bottext.Var { return value(name, name, bottext.KindNumber, 0) }

func code(name string, limit int) bottext.Var { return value(name, name, bottext.KindCode, limit) }

// serviceVars are what is known about one service.
func serviceVars() []bottext.Var {
	return []bottext.Var{
		words("service", 128), words("status", 64), words("location", 64), words("usage", 96),
		words("volume", 64), words("days_left", 64), words("days", 64), code("account", 64),
	}
}

// Registry is the whole declaration.
func Registry() bottext.Registry {
	var texts []bottext.Text
	for _, group := range [][]bottext.Text{
		startTexts(), buyTexts(), orderTexts(), payTexts(), codeTexts(), walletTexts(),
		serviceTexts(), connectTexts(), noticeTexts(), proofTexts(), joinTexts(),
	} {
		texts = append(texts, group...)
	}
	return bottext.Registry{
		Texts:   texts,
		Screens: slices.Concat(screens(), proofScreens(), joinScreens()),
		Start:   "home",
		Globals: append(bottext.UserVars(), money("balance")),
	}
}
