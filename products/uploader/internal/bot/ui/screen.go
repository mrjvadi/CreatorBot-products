// Package ui is the frozen UI kit of the uploader bot (docs/bot-ux-spec.md
// section 8, step 0): every admin and user screen is built from it so the
// three work packages (A shell/settings/admins, B codes/upload/folders/locks,
// C user side/texts/broadcast/sales) look and behave like one product.
//
// It sits below package bot (bot imports ui, never the reverse), so it knows
// nothing about the store or Telegram I/O: it builds text and keyboards. The
// bot-side pieces that need the bot (rendering, pending text input, the
// stale-button answer) are in package bot (render.go, input.go, stale.go).
//
// Rules it enforces by construction come from rules/22-bot-ux.md: title with
// one icon, Latin digits, back and home in the last row,
// callback data within 64 bytes. docs/bot-screens.md is generated from real
// runs and checked by the shared harness (internal/bot/ui/uitest).
package ui

import (
	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

// Button styles (Bot API `style`). A screen has at most one coloured button.
const (
	StylePrimary = botkit.StylePrimary
	StyleSuccess = botkit.StyleSuccess
	StyleDanger  = botkit.StyleDanger
)

// Btn is one button. Exactly one of Data, URL, Copy is set.
type Btn struct {
	Text  string
	Data  string // callback data (<= MaxData bytes, see Data())
	URL   string // link button
	Copy  string // copy_text value (1..256 chars); also write it in <code> in the text
	Style string // "" or one of the Style constants
}

// Screen is one message: HTML text plus inline keyboard rows.
type Screen struct {
	Text string
	Rows [][]Btn
}

// Add appends a row (empty rows are ignored) and returns the screen for chaining.
func (s *Screen) Add(row ...Btn) *Screen {
	if len(row) > 0 {
		s.Rows = append(s.Rows, row)
	}
	return s
}

// AddRows appends several rows.
func (s *Screen) AddRows(rows ...[]Btn) *Screen {
	for _, r := range rows {
		s.Add(r...)
	}
	return s
}

// Markup converts the rows to the Telegram keyboard (nil when there are none).
// Buttons come from botkit so styles, CopyBtn's over-long fallback and the
// guide's wording stay in one place.
func (s Screen) Markup() *tg.InlineKeyboardMarkup {
	kb := botkit.NewKb()
	for _, row := range s.Rows {
		out := make([]tg.InlineKeyboardButton, 0, len(row))
		for _, b := range row {
			out = append(out, b.tg())
		}
		kb.Row(out...)
	}
	return kb.Markup()
}

func (b Btn) tg() tg.InlineKeyboardButton {
	var out tg.InlineKeyboardButton
	switch {
	case b.URL != "":
		out = botkit.URLBtn(b.Text, b.URL)
	case b.Copy != "":
		out = botkit.CopyBtn(b.Text, b.Copy)
	default:
		out = botkit.Btn(b.Text, b.Data)
	}
	out.Style = b.Style
	return out
}

// Cb is a plain callback button.
func Cb(text, data string) Btn { return Btn{Text: text, Data: data} }

// Primary is the page's main action (the one coloured button).
func Primary(text, data string) Btn { return Btn{Text: text, Data: data, Style: StylePrimary} }

// Success confirms a safe action («✅ ذخیره», «✅ ارسال برای همه»).
func Success(text, data string) Btn { return Btn{Text: text, Data: data, Style: StyleSuccess} }

// Danger is for deleting or stopping something that does not come back.
func Danger(text, data string) Btn { return Btn{Text: text, Data: data, Style: StyleDanger} }

// Link is a URL button («🌐 پنل وب», «📤 اشتراک‌گذاری»).
func Link(text, url string) Btn { return Btn{Text: text, URL: url} }

// CopyBtn copies value when tapped. The value must also be visible in the
// message text inside <code> (the guide's rule, checked by the harness).
func CopyBtn(text, value string) Btn { return Btn{Text: text, Copy: value} }

// Styled returns b with the given style.
func (b Btn) Styled(style string) Btn { b.Style = style; return b }
