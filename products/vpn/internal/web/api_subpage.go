package web

import (
	"context"
	"encoding/base64"
	"errors"
	"html/template"
	"io"
	"net/http"
	"strconv"
	"time"

	"rsc.io/qr"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/subpage"
	"github.com/mrjvadi/products/vpn/internal/switches"
)

// styleBody is the page's look as the panel sends and reads it.
type styleBody struct {
	Brand      string `json:"brand"`
	Look       string `json:"look"`
	Accent     string `json:"accent"`
	Background string `json:"background"`
	Foreground string `json:"foreground"`
	SupportURL string `json:"support_url"`
}

func (b styleBody) style() subpage.Style {
	return subpage.Style{Brand: b.Brand, Look: b.Look, Accent: b.Accent, Background: b.Background,
		Foreground: b.Foreground, SupportURL: b.SupportURL}
}

func viewStyle(p store.SubPage) styleBody {
	return styleBody{p.Brand, p.Look, p.Accent, p.Background, p.Foreground, p.SupportURL}
}

var msgBadLogo = lang.M("web.subpage.bad_image") //nolint:gochecknoglobals // words read from the embedded files

// pageServed says whether customers can open the page: the server serves it
// and the owner has not switched it off.
func (h *Handler) pageServed(ctx context.Context) bool {
	return h.PageOn && h.PublicURL != "" && (h.PageSwitch == nil || h.PageSwitch(ctx))
}

// pageLink is the public URL of a service's page, or "" when the page is off.
func (h *Handler) pageLink(ctx context.Context, token string) string {
	if !h.pageServed(ctx) {
		return ""
	}
	return subpage.Link(h.PublicURL, token)
}

func (h *Handler) subPageReply(w http.ResponseWriter, r *http.Request) {
	p, err := h.Store.SubPage(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{
		"style": viewStyle(p), "has_logo": len(p.Logo) > 0, "looks": subpage.Looks(),
		"enabled": h.pageServed(r.Context()), "public_url": h.PublicURL, "max_logo_bytes": subpage.MaxLogoUpload,
		"apps": appNames(),
	})
}

func appNames() []string {
	var out []string
	for _, a := range subpage.Apps() {
		out = append(out, a.Name)
	}
	return out
}

func (h *Handler) getSubPage(w http.ResponseWriter, r *http.Request) {
	if h.require(w, r, admin.Settings) {
		h.subPageReply(w, r)
	}
}

// putSubPage saves the look; the stored logo stays.
func (h *Handler) putSubPage(w http.ResponseWriter, r *http.Request) {
	var b styleBody
	if !h.require(w, r, admin.Settings) || !decode(w, r, &b) {
		return
	}
	if err := b.style().Validate(); err != nil {
		badField(w, subpage.Field(err), lang.M("web.subpage.bad_field"))
		return
	}
	if err := h.Store.SaveSubPage(r.Context(), store.SubPage{Brand: b.Brand, Look: b.Look, Accent: b.Accent,
		Background: b.Background, Foreground: b.Foreground, SupportURL: b.SupportURL}, true); err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "subpage.update", "subpage", map[string]any{"look": b.Look})
	h.subPageReply(w, r)
}

// putLogo takes the picture as the raw request body, checks it and stores it re-encoded.
func (h *Handler) putLogo(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Settings) {
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, subpage.MaxLogoUpload+1))
	if err != nil {
		fail(w, http.StatusBadRequest, "bad_body", msgBadBody)
		return
	}
	png, err := subpage.ProcessLogo(data)
	if err != nil {
		badField(w, "logo", msgBadLogo)
		return
	}
	cur, err := h.Store.SubPage(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	cur.Logo = png
	if err := h.Store.SaveSubPage(r.Context(), cur, false); err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "subpage.logo", "subpage", map[string]any{"bytes": len(png)})
	h.subPageReply(w, r)
}

// getLogo shows the stored (re-encoded) logo to the designer.
func (h *Handler) getLogo(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Settings) {
		return
	}
	p, err := h.Store.SubPage(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	if len(p.Logo) == 0 {
		fail(w, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(p.Logo)
}

func (h *Handler) deleteLogo(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Settings) {
		return
	}
	cur, err := h.Store.SubPage(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	cur.Logo = nil
	if err := h.Store.SaveSubPage(r.Context(), cur, false); err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "subpage.logo_removed", "subpage", nil)
	h.subPageReply(w, r)
}

// previewBody is a draft look to draw with sample numbers; nothing is stored.
type previewBody struct {
	styleBody
	Lang   string `json:"lang"`
	Status string `json:"status"`
}

// previewSubPage renders the real page with sample data, so what the admin
// sees is what customers get. The picture is the stored one, as a data URI.
func (h *Handler) previewSubPage(w http.ResponseWriter, r *http.Request) {
	var b previewBody
	if !h.require(w, r, admin.Settings) || !decode(w, r, &b) {
		return
	}
	if err := b.style().Validate(); err != nil {
		badField(w, subpage.Field(err), lang.M("web.subpage.bad_field"))
		return
	}
	if !lang.Own.Bundle().Has(b.Lang) {
		b.Lang = "fa"
	}
	cur, err := h.Store.SubPage(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	sw, err := switches.New(h.Store, h.Log)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	now := h.Now()
	exp := now.Add(18*24*time.Hour + time.Hour)
	v := subpage.View{Style: b.style(), Lang: b.Lang, Title: say(w, lang.M("web.subpage.sample_plan")), Status: "active",
		Used: 18 << 30, Volume: 50 << 30, ExpiresAt: &exp, Now: now, Link: "https://example.com/s/sample", Preview: true,
		ShowConfigs: sw.On(r.Context(), switches.SubPageConfigs), Configs: subpage.SampleConfigs()}
	switch b.Status {
	case "expired":
		past := now.Add(-48 * time.Hour)
		v.Status, v.ExpiresAt = "expired", &past
	case "limited":
		v.Status, v.Used = "limited", 50<<30
	}
	if len(cur.Logo) > 0 {
		v.LogoSrc = template.URL("data:image/png;base64," + base64.StdEncoding.EncodeToString(cur.Logo)) //nolint:gosec // our own re-encoded PNG
	}
	html, err := subpage.Render(v)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"html": string(html)})
}

// pageQR draws the page link of a service as a PNG.
func (h *Handler) pageQR(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Users) {
		return
	}
	id, ok := pathID64(w, r)
	if !ok {
		return
	}
	tok, err := h.Store.SubToken(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	link := h.pageLink(r.Context(), tok)
	if link == "" {
		fail(w, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	code, err := qr.Encode(link, qr.M)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	code.Scale = 6
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(code.PNG())
}

// rotatePageToken replaces the page's token; the old link answers 404 at once.
func (h *Handler) rotatePageToken(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Users) {
		return
	}
	id, ok := pathID64(w, r)
	if !ok {
		return
	}
	tok, err := h.Store.RotateSubToken(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fail(w, http.StatusNotFound, "not_found", msgNotFound)
			return
		}
		h.storeErr(w, err)
		return
	}
	h.audit(r, "service.page_token", "service:"+strconv.FormatInt(id, 10), nil)
	panelapi.Reply(w, http.StatusOK, map[string]any{"page_url": h.pageLink(r.Context(), tok)})
}
