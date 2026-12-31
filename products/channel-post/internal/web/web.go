// Package web is the per-bot web panel: a JSON API plus the main pages
// (dashboard, channels, compose, queue, templates, stats, ads, inbox,
// settings). In production it sits behind the hub proxy with signed
// identity (kit/panelapi); v1 uses a panel token exchanged for an
// expiring session. Every handler is scoped to the configured instance
// and checks the acting admin's permission through the service layer.
package web

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/app"
	"github.com/mrjvadi/products/channel-post/internal/domain"
)

// Server serves one instance's panel.
type Server struct {
	Svc        *app.Service
	InstanceID string
	OwnerID    int64
	// PanelToken is the login secret from the instance environment.
	// Empty token = panel disabled (fail closed), never open.
	PanelToken string
	SessionTTL time.Duration

	mu       sync.Mutex
	sessions map[string]time.Time
}

// New builds a panel server.
func New(svc *app.Service, instanceID string, ownerID int64, panelToken string) *Server {
	return &Server{Svc: svc, InstanceID: instanceID, OwnerID: ownerID,
		PanelToken: panelToken, SessionTTL: 12 * time.Hour, sessions: map[string]time.Time{}}
}

// Handler returns the panel mux.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("GET /api/dashboard", s.auth(s.dashboard))
	mux.HandleFunc("GET /api/channels", s.auth(s.channels))
	mux.HandleFunc("DELETE /api/channels/{id}", s.auth(s.deleteChannel))
	mux.HandleFunc("POST /api/posts", s.auth(s.createPost))
	mux.HandleFunc("GET /api/queue", s.auth(s.queue))
	mux.HandleFunc("POST /api/queue/{id}/cancel", s.auth(s.cancelPost))
	mux.HandleFunc("GET /api/templates", s.auth(s.templates))
	mux.HandleFunc("POST /api/templates", s.auth(s.createTemplate))
	mux.HandleFunc("GET /api/stats", s.auth(s.stats))
	mux.HandleFunc("GET /api/ads", s.auth(s.ads))
	mux.HandleFunc("POST /api/ads/{id}/decide", s.auth(s.decideAd))
	mux.HandleFunc("GET /api/inbox", s.auth(s.inbox))
	mux.HandleFunc("POST /api/inbox/{id}/reply", s.auth(s.replyInbox))
	mux.HandleFunc("POST /api/inbox/{id}/block", s.auth(s.blockInbox))
	mux.HandleFunc("GET /api/settings", s.auth(s.getSettings))
	mux.HandleFunc("PUT /api/settings", s.auth(s.putSettings))
	mux.HandleFunc("GET /", s.page)
	return mux
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	switch err {
	case app.ErrForbidden:
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
	case app.ErrLimit:
		writeJSON(w, http.StatusPaymentRequired, map[string]string{"error": "plan_limit"})
	case app.ErrRateLimit:
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "rate_limited"})
	case app.ErrNotFound:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not_found"})
	default:
		if strings.Contains(err.Error(), "invalid") {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
			return
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "internal"})
	}
}

// login exchanges the panel token for an expiring session token.
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if s.PanelToken == "" {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "panel_disabled"})
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil ||
		subtle.ConstantTimeCompare([]byte(body.Token), []byte(s.PanelToken)) != 1 {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	var b [24]byte
	_, _ = rand.Read(b[:])
	tok := hex.EncodeToString(b[:])
	s.mu.Lock()
	s.sessions[tok] = time.Now().Add(s.SessionTTL)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"session": tok, "expires_in_sec": int(s.SessionTTL.Seconds())})
}

// auth requires a live session; expired sessions are rejected and dropped.
func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		s.mu.Lock()
		exp, ok := s.sessions[tok]
		if ok && time.Now().After(exp) {
			delete(s.sessions, tok)
			ok = false
		}
		s.mu.Unlock()
		if !ok || tok == "" {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		next(w, r)
	}
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	channels := s.Svc.Store.Channels(s.InstanceID)
	ok := 0
	for _, ch := range channels {
		if ch.State == domain.ChannelOK {
			ok++
		}
	}
	queued := 0
	for _, p := range s.Svc.Store.Publications(s.InstanceID) {
		if p.State == domain.PubQueued {
			queued++
		}
	}
	stats := s.Svc.StatsSince(s.InstanceID, time.Now().AddDate(0, 0, -7))
	writeJSON(w, http.StatusOK, map[string]any{
		"plan": s.Svc.Plan(ctx, s.InstanceID), "limits": s.Svc.Limits(ctx, s.InstanceID),
		"channels_ok": ok, "channels_total": len(channels), "queued": queued,
		"stats_7d": stats})
}

func (s *Server) channels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Svc.Store.Channels(s.InstanceID))
}

func (s *Server) deleteChannel(w http.ResponseWriter, r *http.Request) {
	if err := s.Svc.DisconnectChannel(s.InstanceID, s.OwnerID, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type postBody struct {
	Text           string             `json:"text"`
	Media          []domain.MediaItem `json:"media"`
	Buttons        [][]domain.Button  `json:"buttons"`
	ChannelIDs     []string           `json:"channel_ids"`
	ScheduledAt    *time.Time         `json:"scheduled_at"`
	DeleteAfterSec int64              `json:"delete_after_sec"`
	IdempotencyKey string             `json:"idempotency_key"`
	SaveTemplate   string             `json:"save_template"`
}

func (s *Server) createPost(w http.ResponseWriter, r *http.Request) {
	var body postBody
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
		return
	}
	ctx := r.Context()
	content, err := s.Svc.CreateContent(ctx, s.InstanceID, s.OwnerID, domain.Content{
		Text: body.Text, Media: body.Media, Buttons: body.Buttons})
	if err != nil {
		writeErr(w, err)
		return
	}
	if body.SaveTemplate != "" {
		if _, err := s.Svc.SaveTemplate(ctx, s.InstanceID, s.OwnerID, body.SaveTemplate, content.ID); err != nil {
			writeErr(w, err)
			return
		}
	}
	pub, err := s.Svc.Publish(ctx, s.InstanceID, s.OwnerID, app.PublishRequest{
		ContentID: content.ID, ChannelIDs: body.ChannelIDs, ScheduledAt: body.ScheduledAt,
		DeleteAfterSec: body.DeleteAfterSec, IdempotencyKey: body.IdempotencyKey})
	if err != nil {
		writeErr(w, err)
		return
	}
	if body.ScheduledAt == nil {
		s.Svc.DeliverPending(ctx, s.InstanceID)
		pub, _ = s.Svc.Store.Publication(s.InstanceID, pub.ID)
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"publication": pub, "deliveries": s.Svc.Store.DeliveriesOf(s.InstanceID, pub.ID)})
}

func (s *Server) queue(w http.ResponseWriter, r *http.Request) {
	var out []domain.Publication
	for _, p := range s.Svc.Store.Publications(s.InstanceID) {
		if p.State == domain.PubQueued || p.State == domain.PubSending {
			out = append(out, p)
		}
	}
	if out == nil {
		out = []domain.Publication{}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) cancelPost(w http.ResponseWriter, r *http.Request) {
	if err := s.Svc.CancelPublication(s.InstanceID, s.OwnerID, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) templates(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Svc.Store.Templates(s.InstanceID))
}

func (s *Server) createTemplate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name      string `json:"name"`
		ContentID string `json:"content_id"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
		return
	}
	t, err := s.Svc.SaveTemplate(r.Context(), s.InstanceID, s.OwnerID, body.Name, body.ContentID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	days := 7
	if r.URL.Query().Get("days") == "30" {
		days = 30
	}
	writeJSON(w, http.StatusOK, s.Svc.StatsSince(s.InstanceID, time.Now().AddDate(0, 0, -days)))
}

func (s *Server) ads(w http.ResponseWriter, r *http.Request) {
	// Free plan: no approval queue, no opt-out control — empty list plus
	// plan, and the UI explains how ads work.
	writeJSON(w, http.StatusOK, map[string]any{
		"plan":       s.Svc.Plan(r.Context(), s.InstanceID),
		"placements": s.Svc.Store.AdPlacements(s.InstanceID)})
}

func (s *Server) decideAd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Approve bool `json:"approve"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
		return
	}
	a, err := s.Svc.DecideAd(r.Context(), s.InstanceID, s.OwnerID, r.PathValue("id"), body.Approve)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) inbox(w http.ResponseWriter, r *http.Request) {
	msgs, err := s.Svc.InboxList(s.InstanceID, s.OwnerID)
	if err != nil {
		writeErr(w, err)
		return
	}
	if msgs == nil {
		msgs = []domain.InboxMessage{}
	}
	writeJSON(w, http.StatusOK, msgs)
}

func (s *Server) replyInbox(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
		return
	}
	if err := s.Svc.ReplyInbox(r.Context(), s.InstanceID, s.OwnerID, r.PathValue("id"), body.Text); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) blockInbox(w http.ResponseWriter, r *http.Request) {
	if err := s.Svc.BlockInboxSender(s.InstanceID, s.OwnerID, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	st, err := s.Svc.Store.Settings(s.InstanceID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Lang         *string `json:"lang"`
		Timezone     *string `json:"timezone"`
		Signature    *string `json:"signature"`
		InboxEnabled *bool   `json:"inbox_enabled"`
		MissedPolicy *string `json:"missed_policy"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid"})
		return
	}
	st, err := s.Svc.UpdateSettings(s.InstanceID, s.OwnerID, func(st *domain.Settings) {
		if body.Lang != nil {
			st.Lang = *body.Lang
		}
		if body.Timezone != nil {
			st.Timezone = *body.Timezone
		}
		if body.Signature != nil {
			st.Signature = *body.Signature
		}
		if body.InboxEnabled != nil {
			st.InboxEnabled = *body.InboxEnabled
		}
		if body.MissedPolicy != nil {
			st.MissedPolicy = *body.MissedPolicy
		}
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

var _ = context.Background
