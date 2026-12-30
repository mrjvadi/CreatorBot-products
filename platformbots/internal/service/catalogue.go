// Package service is platformbots: the switches and users of the platform's
// own bots, the bots' questions over NATS, and the operator's pages.
package service

import (
	"slices"

	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/lang"
)

// Catalogue is the switches of one bot as the page shows them. The keys and
// their defaults are the contract's: the bot uses the same ones.
func Catalogue(words *lang.Bundle, bot string) features.Catalogue {
	p := words.Printer(lang.Default)
	var out features.Catalogue
	for _, key := range pbotv1.Keys(bot) {
		group := "group.core"
		if key == pbotv1.KeyCustomEmoji || key == pbotv1.KeyRichPages {
			group = "group.messages"
		}
		f := features.Feature{Key: key, Group: p.T(group), GroupMsg: group, Default: pbotv1.Default(key),
			Fa: p.T("feature." + key), HelpFa: p.T("feature." + key + ".help")}
		if key == pbotv1.KeyActive {
			// A stopped wallet still takes withdrawals, and its text says so.
			own := ""
			if slices.Contains(pbotv1.Keys(bot), pbotv1.KeyWithdraw) {
				own = "." + bot
			}
			f.HelpFa, f.Warn = p.T("feature.active.help"+own), p.T("feature.active.warn"+own)
		}
		out = append(out, f)
	}
	return out
}
