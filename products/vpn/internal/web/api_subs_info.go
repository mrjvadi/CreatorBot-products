package web

// Display lines of a sub: what a customer's app would show for a text, drawn
// by the same code that draws it for the customer.

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/hostline"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// infoPreview is one text as the sample customer's app would list it, or why
// it cannot be saved.
type infoPreview struct {
	Name  string `json:"name"`
	Error string `json:"error"`
}

// sampleCustomer is who a preview speaks about.
func sampleCustomer(now time.Time) hostline.Account {
	end := now.Add(12*24*time.Hour + 5*time.Hour)
	return hostline.Account{Username: "ali_1234", Status: store.SvcActive, Used: 3435973836, Total: 10 << 30, Expires: &end, Now: now}
}

func (h *Handler) previewInfo(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Texts []string `json:"texts"`
	}
	if !h.require(w, r, admin.Panels) || !decode(w, r, &b) {
		return
	}
	out := []infoPreview{}
	for i, text := range b.Texts[:min(len(b.Texts), store.MaxInfoLines)] {
		var bad store.SubInfoError
		if errors.As(store.CheckInfo(text, i), &bad) {
			out = append(out, infoPreview{Error: infoRefusal(panelLang(w), bad)})
			continue
		}
		out = append(out, infoPreview{Name: hostline.InfoName(text, sampleCustomer(h.Now()))})
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"lines": out})
}

// infoRefusal says why a display line cannot be saved.
func infoRefusal(code string, e store.SubInfoError) string {
	say := lang.Own.Bundle().Printer(code)
	if e.Variable != "" {
		return say.T("web.subs.info.server", kitlang.V{"n": strconv.Itoa(e.Line), "name": "{" + e.Variable + "}"})
	}
	return say.T("web.subs.info.bad", kitlang.V{"n": strconv.Itoa(e.Line)})
}

// infoCount is how many display lines a save carries.
func infoCount(items []store.SubItem) int {
	return len(slices.DeleteFunc(slices.Clone(items), func(i store.SubItem) bool { return i.Info == nil }))
}
