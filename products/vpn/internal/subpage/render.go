package subpage

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"html/template"
	"math"
	"slices"
	"strings"
	"time"

	"rsc.io/qr"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/vpn/internal/lang"
)

// Looks of the page; "custom" uses the owner's colors.
const (
	LookLight  = "light"
	LookGlass  = "glass"
	LookNight  = "night"
	LookCustom = "custom"
)

// Looks lists the ready looks and custom, as the panel offers them.
func Looks() []string { return []string{LookLight, LookGlass, LookNight, LookCustom} }

// Style is how the page looks: the owner's choices.
type Style struct {
	Brand      string
	Look       string
	Accent     string // #rrggbb or ""
	Background string
	Foreground string
	SupportURL string
}

// View is everything one rendering of the page needs. It is built from the
// store and carries nothing that came from the panel but numbers, a link of
// our own and the customer's configs as the feed gives them.
type View struct {
	Style
	Lang       string // a language of the bundle
	LogoSrc    template.URL
	Title      string // the product the customer bought
	Status     string // active, expired, limited, disabled, on_hold
	Used       int64
	Volume     int64 // 0 = unlimited
	ExpiresAt  *time.Time
	Now        time.Time
	Loc        *time.Location
	Link       string // the public subscription URL (this page's own)
	Nonce      string
	Preview    bool
	LangSwitch string // href of the next language, "" in a preview
	Banner     string // the owner's announcement, "" for none
	// ShowConfigs lists Configs; an empty list then says it is not available.
	ShowConfigs bool
	Configs     []ConfigLine
}

type appView struct {
	ID, Name, Platform string
	Steps              []string
	Deep               template.URL
}

type pageData struct {
	View
	Dir        string
	T          map[string]string
	BrandName  string
	StatusText string
	StatusKind string
	UsedText   string
	TotalText  string
	LeftText   string
	Percent    int
	HasVolume  bool
	DaysText   string
	ExpiryText string
	QR         template.URL
	Apps       []appView
	Vars       template.CSS
}

// words are the keys (under "sub.") of every text of the page.
func words() []string {
	return []string{"traffic", "unlimited", "left", "days", "expires", "never", "onhold", "link", "copy", "copied", "scan", "connect", "pick", "add", "support", "active", "expired", "limited", "disabled", "on_hold", "hint", "preview", "usagebar", "daysunit", "expirestoday", "of", "configs", "configs_down", "copy_one", "copy_all"}
}

// printer writes the view's language.
func (v View) printer() kitlang.Printer { return lang.Own.Bundle().Printer(v.Lang) }

func (v View) t(key string) string { return v.printer().T("sub." + key) }

// next is the language after code: where the page's switch leads.
func next(code string) kitlang.Lang {
	all := lang.Own.Bundle().Languages()
	i := slices.IndexFunc(all, func(l kitlang.Lang) bool { return l.Code == code })
	return all[(i+1)%len(all)]
}

// Bytes writes a size as «1.5 GB» in the language code.
func Bytes(n int64, code string) string {
	p := lang.Own.Bundle().Printer(code)
	const k = 1024.0
	f := float64(n)
	unit := []string{"B", "KB", "MB", "GB", "TB"}
	i := 0
	for f >= k && i < len(unit)-1 {
		f /= k
		i++
	}
	s := fmt.Sprintf("%.0f", f)
	if i >= 2 && f < 10 {
		s = strings.TrimSuffix(fmt.Sprintf("%.1f", f), ".0")
	}
	return p.Digits(strings.Replace(s, ".", p.Lang.Decimal, 1)) + " " + unit[i]
}

// ValidColor reports whether s is #rrggbb.
func ValidColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	_, err := hex.DecodeString(s[1:])
	return err == nil
}

// pickColor keeps only values that passed ValidColor out of what the owner typed.
func pickColor(c, def string) string {
	if ValidColor(c) {
		return c
	}
	return def
}

// onColor is the text color that reads on a #rrggbb background: white or
// near-black, whichever has the higher WCAG contrast.
func onColor(c string) string {
	rgb, err := hex.DecodeString(strings.TrimPrefix(c, "#"))
	if err != nil || len(rgb) != 3 {
		return "#ffffff"
	}
	lin := func(b byte) float64 {
		v := float64(b) / 255
		if v <= 0.04045 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	l := 0.2126*lin(rgb[0]) + 0.7152*lin(rgb[1]) + 0.0722*lin(rgb[2])
	if 1.05/(l+0.05) >= (l+0.05)/0.0564 { // 0.0564: luminance of #0b1220 + 0.05
		return "#ffffff"
	}
	return "#0b1220"
}

type palette struct{ page, fg, card, muted, accent, border string }

func (v View) palette() palette {
	switch v.Look {
	case LookNight:
		return palette{"#0b1220", "#e8edf7", "#141d30", "#93a0b8", pickColor(v.Accent, "#4f9cff"), "#243049"}
	case LookGlass:
		return palette{"linear-gradient(135deg,#7f6bff 0%,#38b6ff 55%,#66e0c2 100%)", "#10162b", "rgba(255,255,255,.72)",
			"#3f4766", pickColor(v.Accent, "#5b4bff"), "rgba(255,255,255,.55)"}
	case LookCustom:
		bg, fg := pickColor(v.Background, "#f4f6fb"), pickColor(v.Foreground, "#111827")
		mix := func(p int) string { return fmt.Sprintf("color-mix(in srgb, %s %d%%, %s)", fg, p, bg) }
		return palette{bg, fg, mix(6), mix(72), pickColor(v.Accent, "#2563eb"), mix(16)}
	}
	return palette{"#f4f6fb", "#111827", "#ffffff", "#5b6478", pickColor(v.Accent, "#2563eb"), "#e3e7f0"}
}

func (v View) vars() template.CSS {
	p := v.palette()
	return template.CSS(fmt.Sprintf("--page:%s;--fg:%s;--card:%s;--muted:%s;--accent:%s;--on-accent:%s;--border:%s", //nolint:gosec // every value is a constant or passed ValidColor
		p.page, p.fg, p.card, p.muted, p.accent, onColor(p.accent), p.border))
}

func (v View) statusKind() string {
	now := v.Now
	switch {
	case v.Status == "disabled" || v.Status == "removed":
		return "disabled"
	case v.Status == "on_hold":
		return "on_hold"
	case v.ExpiresAt != nil && !v.ExpiresAt.After(now):
		return "expired"
	case v.Status == "expired" || v.Status == "limited":
		return v.Status
	case v.Volume > 0 && v.Used >= v.Volume:
		return "limited"
	}
	return "active"
}

func (v View) build() pageData {
	p := v.printer()
	v.Lang = p.Lang.Code
	d := pageData{View: v, Dir: p.Lang.Dir, T: map[string]string{"other": next(v.Lang).Name}}
	for _, k := range words() {
		d.T[k] = v.t(k)
	}
	d.BrandName = v.Brand
	if d.BrandName == "" {
		d.BrandName = "VPN"
	}
	d.StatusKind = v.statusKind()
	d.StatusText = v.t(d.StatusKind)
	d.usage()
	d.time()
	d.connect()
	d.Vars = v.vars()
	return d
}

func (d *pageData) usage() {
	d.HasVolume = d.Volume > 0
	d.UsedText = Bytes(d.Used, d.Lang)
	if !d.HasVolume {
		d.TotalText = d.View.t("unlimited")
		return
	}
	d.TotalText = Bytes(d.Volume, d.Lang)
	d.Percent = int(math.Min(100, math.Round(float64(d.Used)*100/float64(d.Volume))))
	d.LeftText = Bytes(max(0, d.Volume-d.Used), d.Lang)
}

func (d *pageData) time() {
	v := d.View
	loc := v.Loc
	if loc == nil {
		loc = time.UTC
	}
	switch {
	case v.Status == "on_hold" && v.ExpiresAt == nil:
		d.DaysText = v.t("onhold")
	case v.ExpiresAt == nil:
		d.DaysText = v.t("never")
	default:
		left := v.ExpiresAt.Sub(v.Now)
		days := int(math.Ceil(left.Hours() / 24))
		switch {
		case left <= 0:
			d.DaysText = v.printer().Digits("0") + " " + v.t("daysunit")
		case days == 1 && v.ExpiresAt.In(loc).YearDay() == v.Now.In(loc).YearDay():
			d.DaysText = v.t("expirestoday")
		default:
			d.DaysText = v.printer().Digits(fmt.Sprint(days)) + " " + v.t("daysunit")
		}
		d.ExpiryText = FormatDate(*v.ExpiresAt, loc, v.Lang)
	}
}

// connect fills the link, its QR and the per-app steps.
func (d *pageData) connect() {
	if d.Link == "" {
		return
	}
	if c, err := qr.Encode(d.Link, qr.M); err == nil {
		c.Scale = 6
		d.QR = template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(c.PNG())) //nolint:gosec // our own PNG
	}
	for _, a := range Apps() {
		d.Apps = append(d.Apps, appView{ID: a.ID, Name: a.Name, Platform: a.Platform(d.Lang), Steps: a.Steps(d.Lang), Deep: a.DeepLink(d.Link, d.BrandName)})
	}
}

// Render writes the page as one self-contained HTML document.
func Render(v View) ([]byte, error) {
	var b bytes.Buffer
	// Parsed per render: a page is small, rate limited and never cached.
	tpl, err := template.New("page").Parse(pageHTML)
	if err != nil {
		return nil, fmt.Errorf("subpage: template: %w", err)
	}
	if err := tpl.Execute(&b, v.build()); err != nil {
		return nil, fmt.Errorf("subpage: render: %w", err)
	}
	return b.Bytes(), nil
}
