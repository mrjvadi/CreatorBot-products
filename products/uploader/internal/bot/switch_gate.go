package bot

import (
	"context"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/lang"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

// The switches at the bot's two doors, commands and button presses. What a
// switch owns is in switches.Surfaces; what a switch changes in the middle of
// something else (a delivery, the join wall, the menu) is asked there with
// switchedOn.

// gatedElsewhere are the switches whose commands are answered where they act:
// /start still takes codes while the welcome is off, and the pause, help,
// search and referral have their own answers.
var gatedElsewhere = map[string]bool{
	switches.Bot: true, switches.Welcome: true, switches.Help: true, switches.Referral: true,
}

// switchOff is whether the command or press belongs to a switch that is off.
func (b *Bot) switchOff(ctx context.Context, kind, name string) bool {
	key := switches.FeatureOf(strings.Join([]string{kind, name}, ":"))
	return key != "" && !gatedElsewhere[key] && !b.switchedOn(ctx, key)
}

// commandOff answers a command of a switched-off capability. A stranger typing
// an admin command still gets "unknown command" from the usual path.
func (b *Bot) commandOff(ctx context.Context, m *tg.Message, text string) bool {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return false
	}
	name, _, _ := strings.Cut(strings.ToLower(strings.TrimPrefix(fields[0], "/")), "@")
	if !b.switchOff(ctx, "command", name) {
		return false
	}
	if !commandTable[name].Public {
		if _, err := b.store.Admin(ctx, m.From.ID); err != nil {
			return false
		}
	}
	b.reply(ctx, m.Chat.ID, 0, lang.Own.FA("bot.feature_off"), nil)
	return true
}

// codeFields are the parts of a code's page that have a switch of their own,
// by the field name in their button.
var codeFields = map[string]string{
	"pw": switches.Password, "cp": switches.CodeLimits, "lm": switches.CodeLimits, "ex": switches.CodeLimits,
	"cv": switches.Cover, "pr": switches.Protect, "lk": switches.Lock, "lka": switches.Lock,
	"pl": switches.Paywall, "fo": switches.Folders, "ad": switches.AutoDelete,
}

// pressOff is whether a button press belongs to a switched-off capability.
// Taking a setting away ("off") stays possible.
func (b *Bot) pressOff(ctx context.Context, data string) bool {
	domain, _, _ := strings.Cut(data, ":")
	if b.switchOff(ctx, "callback", domain) {
		return true
	}
	p, ok := ui.Parse(data)
	if !ok || p.Domain != "c" || len(p.Args) < 2 {
		return false
	}
	switch p.Verb {
	case "i", "p", "s", "t":
	default:
		return false
	}
	if len(p.Args) > 2 && (p.Args[2] == "off" || p.Args[2] == "-") {
		return false
	}
	key := codeFields[p.Args[1]]
	return key != "" && !b.switchedOn(ctx, key)
}
