// Package botcopy declares every text and button a person using a guardian bot
// sees, and builds the kit/bottext Book they are sent through. The admin's
// /panel message is not here. The bot speaks only in private chats.
package botcopy

import (
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/guardian/internal/texts"
)

// The groups of the panel, in its order: catalogue keys.
const (
	groupStart = "group.start"
	groupCheck = "group.check"
	groupDone  = "group.done"
	groupError = "group.error"
)

// Screens of the demo whose keyboards the bot builds from the declaration.
const (
	ScreenWelcome     = "welcome"
	ScreenRobot       = "robot"
	ScreenReady       = "ready"
	ScreenJoin        = "join"
	ScreenCannotCheck = "cannot_verify"
	ScreenRate        = "rate"
	ScreenTryLater    = "try_later"
)

// The words of every declaration are in internal/lang.
func msg(group, key string, vars ...bottext.Var) bottext.Text {
	return bottext.Text{Key: key, GroupMsg: group, Vars: vars}
}

// withButtons is t naming buttons that are not on its own screen.
func withButtons(t bottext.Text, keys ...string) bottext.Text {
	t.Buttons = keys
	return t
}

func declaredTexts() []bottext.Text {
	// The owner names the link, so it may carry an address or a mention.
	title := bottext.Var{Name: "title", Kind: bottext.KindText, Max: 200, Clickable: true}
	channels := bottext.Var{Name: "channels", Kind: bottext.KindText, Max: 200}
	return []bottext.Text{
		msg(groupStart, texts.KeyWelcome),
		withButtons(msg(groupStart, texts.KeyHelp), texts.KeyBtnGet),
		msg(groupStart, texts.KeyLanguage),
		msg(groupCheck, texts.KeyJoin),
		msg(groupCheck, texts.KeyJoinMissing, channels),
		msg(groupCheck, texts.KeyCannotCheck),
		msg(groupCheck, texts.KeyRobot),
		msg(groupCheck, texts.KeyBanned),
		msg(groupDone, texts.KeyReady, title),
		msg(groupError, texts.KeyRate),
		msg(groupError, texts.KeyUnknown),
		msg(groupError, texts.KeyUnavailable),
		msg(groupError, texts.KeyTryLater),
		msg(groupError, texts.KeyFeatureOff),
		msg(groupError, texts.KeyPaused),
	}
}

// Buttons keep their callback data and address in the bot; here are only their
// words, their colour and where a press leads in the demo. The owner may take
// them off.
func button(key, style, to string) bottext.Button {
	return bottext.Button{Key: key, Style: style, To: to}
}

// locked is a button its flow cannot work without, and why.
func locked(key, style, to string, why bottext.LockReason) bottext.Button {
	b := button(key, style, to)
	b.Fixed, b.Why = true, why
	return b
}

// open lets an owner's button lead to a screen.
func open(s bottext.Screen) bottext.Screen {
	s.Target = "target." + s.ID
	return s
}

// sample is a row the bot fills at run time (a channel, an ad, a language).
func sample(msg string) bottext.Button { return bottext.Button{Msg: msg, Data: true} }

func screen(id, text string, rows ...[]bottext.Button) bottext.Screen {
	return bottext.Screen{ID: id, Text: text, Rows: rows}
}

func screens() []bottext.Screen {
	retry := []bottext.Button{locked(texts.KeyBtnRetry, "primary", ScreenReady, bottext.LockBack)}
	// The row of a channel: the bot writes the channel's own name on it.
	channel := []bottext.Button{locked(texts.KeyBtnJoinDef, "", "", bottext.LockJoin)}
	joined := []bottext.Button{locked(texts.KeyBtnJoined, "success", ScreenReady, bottext.LockJoin)}
	return []bottext.Screen{
		// The language button shows only while users may choose.
		open(screen(ScreenWelcome, texts.KeyWelcome, []bottext.Button{button(texts.KeyBtnLanguage, "", "language")})),
		open(screen("help", texts.KeyHelp)),
		open(screen("language", texts.KeyLanguage, []bottext.Button{sample("button.sample.language")})),
		screen(ScreenJoin, texts.KeyJoin, channel, joined),
		screen("join_missing", texts.KeyJoinMissing, channel, joined),
		screen(ScreenRobot, texts.KeyRobot, []bottext.Button{locked(texts.KeyBtnRobot, "primary", ScreenJoin, bottext.LockJoin)}),
		// The file is what the user came for.
		screen(ScreenReady, texts.KeyReady, []bottext.Button{locked(texts.KeyBtnGet, "primary", "", "")},
			[]bottext.Button{sample("button.sample.ad")}),
		screen(ScreenCannotCheck, texts.KeyCannotCheck, retry),
		screen(ScreenRate, texts.KeyRate, retry),
		screen(ScreenTryLater, texts.KeyTryLater, retry),
		screen("unknown", texts.KeyUnknown),
		screen("unavailable", texts.KeyUnavailable),
		screen("banned", texts.KeyBanned),
		screen("feature_off", texts.KeyFeatureOff),
		screen("paused", texts.KeyPaused),
	}
}

// Registry is everything the guardian declares.
func Registry() bottext.Registry {
	return bottext.Registry{Texts: declaredTexts(), Screens: screens(), Start: ScreenWelcome, Globals: bottext.UserVars()}
}
