package web

import (
	"net/http"
	"strings"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/kit/runreport"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// reportRoutes serves the reports with an ID, the archive and the switches.
func (h *Handler) reportRoutes(m *http.ServeMux) {
	features.Routes(m, features.HTTP{Service: h.Features, Words: h.Lang.Bundle,
		Allow: func(r *http.Request) bool { return adminOf(r).Can(admin.Settings) }})
	m.HandleFunc("GET /api/archive", h.archive)
	if h.Reports == nil {
		return
	}
	runreport.Routes(m, runreport.HTTP{Store: h.Reports.Runs, Settings: h.Store, NoLimits: true,
		Allow:   func(r *http.Request) bool { return adminOf(r).Can(admin.Stats) },
		Caller:  func(r *http.Request) int64 { return adminOf(r).TelegramID },
		Metrics: h.Reports.Metrics, Bot: func() string { return h.BotUsername }})
}

// archive lists what was removed; each entry names its report when it has one.
func (h *Handler) archive(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Stats) {
		return
	}
	list, err := h.Store.Archive(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	type entry struct {
		Kind   string `json:"kind"`
		ID     int32  `json:"id"`
		Name   string `json:"name"`
		At     int64  `json:"at"`
		Report string `json:"report,omitempty"`
	}
	out := make([]entry, 0, len(list))
	for _, a := range list {
		e := entry{Kind: a.Kind, ID: a.ID, Name: a.Name, At: a.At.UnixMilli()}
		if h.Reports != nil {
			e.Report = h.Reports.IDOf(r.Context(), a.Kind, a.ID)
		}
		out = append(out, e)
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out})
}

// featureOf is the switch a request needs, "" when it needs none. Reading and
// removing what exists stays possible: only making and changing is switched.
func featureOf(method, path string) []string {
	area, rest, _ := strings.Cut(strings.TrimPrefix(path, "/api/"), "/")
	switch {
	case area == "stats":
		return []string{texts.FeatureStats}
	case area == "runs" && strings.HasSuffix(rest, "/share"):
		return []string{texts.FeatureReportShare}
	}
	// Pausing and ending stop something, so they are never refused.
	stops := strings.HasSuffix(rest, "/pause") || strings.HasSuffix(rest, "/end")
	if method == http.MethodGet || method == http.MethodDelete || stops {
		return nil
	}
	key := featureOfChange(area, rest)
	if key == "" {
		return nil
	}
	if strings.HasSuffix(rest, "from-template") {
		return []string{key, texts.FeatureTemplates}
	}
	return []string{key}
}

// featureOfChange is the switch of making or changing something in area.
func featureOfChange(area, rest string) string {
	switch area {
	case "links":
		return texts.FeatureConnected
	case "ads":
		return texts.FeatureJoinButtons
	case "tags", "bots":
		return texts.FeatureBotTags
	case "templates":
		return texts.FeatureTemplates
	case "helper":
		return texts.FeatureHelper
	case "premium":
		return texts.FeaturePremium
	case "banners", "campaigns", "chat-tags":
		return texts.FeatureBanners
	case "chats":
		if strings.HasSuffix(rest, "/post-buttons") {
			return texts.FeatureChannelBtns
		}
		if strings.HasSuffix(rest, "/tags") {
			return texts.FeatureBanners
		}
	}
	return ""
}

// switched refuses a request whose feature is off.
func (h *Handler) switched(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, key := range featureOf(r.Method, r.URL.Path) {
			if !h.Features.On(r.Context(), key) {
				panelapi.Fail(w, http.StatusForbidden, "feature_off")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}
