package web

// The language of what the panel is told: the panel names its own in
// Accept-Language; without one the answer is Persian. What a request says is
// written with lang.M and turned into words where it leaves.

import (
	"context"
	"net/http"
	"strings"

	"github.com/mrjvadi/products/vpn/internal/lang"
)

// inPanelLang notes the panel's language on the reply.
func inPanelLang(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		code, _, _ := strings.Cut(r.Header.Get("Accept-Language"), ",")
		code, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(code)), "-")
		if lang.Own.Bundle().Has(code) {
			w.Header().Set("Content-Language", code)
		}
		next.ServeHTTP(w, r)
	})
}

// panelLang is the code inPanelLang noted, "" for Persian.
func panelLang(w http.ResponseWriter) string { return w.Header().Get("Content-Language") }

// say writes s in the panel's language.
func say(w http.ResponseWriter, s string) string { return lang.Say(panelLang(w), s) }

// panelCtx is ctx for names that are written once and kept, in the panel's
// language.
func panelCtx(w http.ResponseWriter, ctx context.Context) context.Context {
	return lang.Speaking(ctx, panelLang(w))
}
