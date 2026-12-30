package ui

import (
	"strings"

	"github.com/mrjvadi/platform-sdk-go/botkit"
)

// Esc escapes user-supplied text for Telegram HTML.
func Esc(s string) string { return botkit.Esc(s) }

// Code wraps an exact value (a code, a link, a number the user must copy) in
// <code>. It is escaped; digits inside stay Latin by design.
func Code(s string) string { return "<code>" + Esc(s) + "</code>" }

// Bold and Italic wrap already-escaped text.
func Bold(s string) string   { return "<b>" + s + "</b>" }
func Italic(s string) string { return "<i>" + s + "</i>" }

// Page builds the message text in the guide's shape (rules/22 section 2):
//
//	<b>{icon} {title}</b>
//
//	{a few lines}
//	{label}: {value}
//
//	<i>{next step}</i>
//
// Every method returns the page for chaining. Methods ending in Text escape
// their argument; the others take HTML you built with Esc/Code/Bold.
type Page struct {
	icon, title string
	lines       []string
}

// NewPage starts a page. icon is the single emoji of the button that led here.
func NewPage(icon, title string) *Page { return &Page{icon: icon, title: title} }

// Line adds a line of HTML.
func (p *Page) Line(html string) *Page { p.lines = append(p.lines, html); return p }

// Text adds a line of plain text (escaped).
func (p *Page) Text(plain string) *Page { return p.Line(Esc(plain)) }

// Blank adds an empty line (ignored at the start, never doubled).
func (p *Page) Blank() *Page {
	if n := len(p.lines); n > 0 && p.lines[n-1] != "" {
		p.lines = append(p.lines, "")
	}
	return p
}

// Field adds «label: value» where value is HTML.
func (p *Page) Field(label, valueHTML string) *Page { return p.Line(Esc(label) + ": " + valueHTML) }

// FieldText adds «label: value» with a plain-text value.
func (p *Page) FieldText(label, plain string) *Page { return p.Field(label, Esc(plain)) }

// Hint adds the closing «what next» line, italic, after a blank line.
func (p *Page) Hint(plain string) *Page { return p.Blank().Line(Italic(Esc(plain))) }

// String is the finished HTML.
func (p *Page) String() string {
	var b strings.Builder
	b.WriteString(botkit.Title(p.icon, p.title))
	if len(p.lines) > 0 {
		b.WriteString("\n")
		for _, l := range p.lines {
			b.WriteString("\n")
			b.WriteString(l)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

// Screen is the page with its keyboard rows.
func (p *Page) Screen(rows ...[]Btn) Screen { return Screen{Text: p.String(), Rows: rows} }

// Warn is the guide's one-line problem: «⚠️ {what happened}. {what to do}.»
// The argument is HTML (use Esc for user text).
func Warn(html string) string { return "⚠️ " + html }

// WithNote puts a «⚠️ …» line under the title of s, for «wrong input, same
// prompt» (spec section 4): the prompt is not repeated, only the problem shown.
func (s Screen) WithNote(noteHTML string) Screen {
	head, rest, found := strings.Cut(s.Text, "\n\n")
	note := Warn(noteHTML)
	if !found {
		s.Text = head + "\n\n" + note
		return s
	}
	s.Text = head + "\n\n" + note + "\n\n" + rest
	return s
}
