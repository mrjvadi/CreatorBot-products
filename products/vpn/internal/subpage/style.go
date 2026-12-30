package subpage

import (
	"errors"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ErrStyle says a style value is not acceptable; the message names the field.
var ErrStyle = errors.New("subpage: bad style")

// Validate checks what the owner typed. Colors are #rrggbb; the support link
// is an https URL (the page links to it from a customer's phone, so nothing
// that runs code or opens an app is allowed).
func (s Style) Validate() error {
	if !validBrand(s.Brand) {
		return badStyle("brand")
	}
	switch s.Look {
	case LookLight, LookGlass, LookNight, LookCustom:
	default:
		return badStyle("look")
	}
	for name, c := range map[string]string{"accent": s.Accent, "background": s.Background, "foreground": s.Foreground} {
		if c != "" && !ValidColor(c) {
			return badStyle(name)
		}
	}
	if s.SupportURL != "" && !validSupport(s.SupportURL) {
		return badStyle("support_url")
	}
	return nil
}

func badStyle(field string) error { return errors.Join(ErrStyle, errors.New(field)) }

func validBrand(b string) bool {
	return utf8.RuneCountInString(b) <= 40 && strings.IndexFunc(b, unicode.IsControl) < 0
}

func validSupport(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && len(raw) <= 200
}

// Field names the field a Validate error is about.
func Field(err error) string {
	if !errors.Is(err, ErrStyle) {
		return ""
	}
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		if l := j.Unwrap(); len(l) == 2 {
			return l[1].Error()
		}
	}
	return ""
}
