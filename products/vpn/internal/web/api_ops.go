package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/backup"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/monitor"
	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// opsStore is what security and operations read and write.
type opsStore interface {
	CreateAPIToken(ctx context.Context, in store.NewAPIToken) (store.APIToken, error)
	APITokens(ctx context.Context) ([]store.APIToken, error)
	RevokeAPIToken(ctx context.Context, id int64, now time.Time) error
	UseAPIToken(ctx context.Context, hash []byte, now time.Time) (store.APIToken, error)
	BackupConfig(ctx context.Context) (store.BackupConfig, error)
	SetBackupConfig(ctx context.Context, everyHours int, passphrase string) error
	ShareAlerts(ctx context.Context, since time.Time) ([]store.ShareAlert, error)
	Setup(ctx context.Context) (store.Setup, error)
	SetSettings(ctx context.Context, values map[string]string) error
}

// Archiver makes the backup file; backup.Service is one.
type Archiver interface {
	Make(ctx context.Context) (name string, data []byte, err error)
}

// Monitor is the cached live status; *monitor.Monitor is one.
type Monitor interface {
	Snapshot(ctx context.Context) (monitor.Snapshot, error)
}

func (h *Handler) opsRoutes(m router) {
	m.HandleFunc("GET /api/tokens", h.listTokens)
	m.HandleFunc("POST /api/tokens", h.createToken)
	m.HandleFunc("DELETE /api/tokens/{id}", h.revokeToken)
	m.HandleFunc("GET /api/backup", h.getBackup)
	m.HandleFunc("PUT /api/backup", h.putBackup)
	m.HandleFunc("POST /api/backup/download", h.downloadBackup)
	m.HandleFunc("GET /api/monitor", h.monitorStatus)
	m.HandleFunc("GET /api/setup", h.setupStatus)
	m.HandleFunc("GET /api/announcement", h.getAnnouncement)
	m.HandleFunc("PUT /api/announcement", h.putAnnouncement)
}

// lastError is what the owner should know about the last automatic backup: an
// attempt that never came back (the process died) counts before anything else.
func lastError(c store.BackupConfig) string {
	switch {
	case c.Unfinished >= store.MaxUnfinished:
		return "stopped"
	case c.Unfinished > 0 && !backup.Running():
		return "interrupted"
	}
	return c.LastError
}

// ownerOnly answers 403 unless the renter asks: a backup is the whole shop.
func ownerOnly(w http.ResponseWriter, r *http.Request) bool {
	if adminOf(r).IsOwner {
		return true
	}
	fail(w, http.StatusForbidden, "owner_only", lang.M("web.backup.owner_only"))
	return false
}

func (h *Handler) replyBackup(w http.ResponseWriter, r *http.Request) {
	c, err := h.Store.BackupConfig(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"has_passphrase": c.HasPassphrase, "every_hours": c.EveryHours,
		"last_sent_at": c.LastSentAt, "last_error": lastError(c)})
}

func (h *Handler) getBackup(w http.ResponseWriter, r *http.Request) {
	if ownerOnly(w, r) {
		h.replyBackup(w, r)
	}
}

func (h *Handler) putBackup(w http.ResponseWriter, r *http.Request) {
	var b struct {
		EveryHours int    `json:"every_hours"`
		Passphrase string `json:"passphrase"` // "" keeps the stored one
	}
	if !ownerOnly(w, r) || !decode(w, r, &b) {
		return
	}
	if b.EveryHours < 0 || b.EveryHours > 168 {
		badField(w, "every_hours", lang.M("web.backup.interval"))
		return
	}
	if n := len([]rune(b.Passphrase)); n > 0 && (n < 10 || n > 128) {
		badField(w, "passphrase", lang.M("web.backup.passphrase_length"))
		return
	}
	err := h.Store.SetBackupConfig(r.Context(), b.EveryHours, b.Passphrase)
	if errors.Is(err, store.ErrInvalid) {
		badField(w, "passphrase", lang.M("web.backup.passphrase_first"))
		return
	}
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "backup.config", "backup", map[string]any{"every_hours": b.EveryHours, "passphrase_changed": b.Passphrase != ""})
	h.replyBackup(w, r)
}

func (h *Handler) downloadBackup(w http.ResponseWriter, r *http.Request) {
	if !ownerOnly(w, r) {
		return
	}
	if h.Backup == nil {
		fail(w, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	name, data, err := h.Backup.Make(r.Context())
	if errors.Is(err, backup.ErrNoPassphrase) {
		fail(w, http.StatusConflict, "no_passphrase", lang.M("web.backup.set_passphrase"))
		return
	}
	if errors.Is(err, backup.ErrBusy) {
		fail(w, http.StatusConflict, "backup_busy", lang.M("web.backup.busy"))
		return
	}
	if errors.Is(err, backup.ErrTooBig) {
		fail(w, http.StatusConflict, "backup_too_big", lang.M("web.backup.too_big"))
		return
	}
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "backup.download", "backup", nil)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

func (h *Handler) monitorStatus(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Stats) {
		return
	}
	if h.Monitor == nil {
		fail(w, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	s, err := h.Monitor.Snapshot(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	alerts := []store.ShareAlert{}
	// The alerts name customers, so they are for those who manage customers.
	if adminOf(r).Can(admin.Users) {
		if alerts, err = h.Store.ShareAlerts(r.Context(), h.Now().Add(-7*24*time.Hour)); err != nil {
			h.storeErr(w, err)
			return
		}
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"at": s.At, "panels": panelapi.List(s.Panels), "alerts": panelapi.List(alerts)})
}

func (h *Handler) setupStatus(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Stats) {
		return
	}
	s, err := h.Store.Setup(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"steps": s, "done": s.Done()})
}

type announcementBody struct {
	On    bool       `json:"on"`
	Text  string     `json:"text"`
	Until *time.Time `json:"until"`
}

func (h *Handler) replyAnnouncement(w http.ResponseWriter, r *http.Request) {
	stored, err := h.Store.Settings(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	a := settings.ParseAnnouncement(stored)
	var until *time.Time
	if !a.Until.IsZero() {
		until = &a.Until
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"on": a.On, "text": a.Text, "until": until, "shown": a.Shown(h.Now()) != ""})
}

func (h *Handler) getAnnouncement(w http.ResponseWriter, r *http.Request) {
	if h.require(w, r, admin.Settings) {
		h.replyAnnouncement(w, r)
	}
}

func (h *Handler) putAnnouncement(w http.ResponseWriter, r *http.Request) {
	var b announcementBody
	if !h.require(w, r, admin.Settings) || !decode(w, r, &b) {
		return
	}
	text := strings.TrimSpace(b.Text)
	if settings.Validate(settings.KeyAnnouncementText, text) != nil {
		badField(w, "text", lang.M("web.announcement.too_long"))
		return
	}
	if b.On && text == "" {
		badField(w, "text", lang.M("web.announcement.empty"))
		return
	}
	values := map[string]string{settings.KeyAnnouncementOn: "0", settings.KeyAnnouncementText: text, settings.KeyAnnouncementUntil: ""}
	if b.On {
		values[settings.KeyAnnouncementOn] = "1"
	}
	if b.Until != nil {
		if b.On && !b.Until.After(h.Now()) {
			badField(w, "until", lang.M("web.announcement.past"))
			return
		}
		values[settings.KeyAnnouncementUntil] = strconv.FormatInt(b.Until.Unix(), 10)
	}
	if err := h.Store.SetSettings(r.Context(), values); err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "announcement.update", "announcement", map[string]any{"on": b.On})
	h.replyAnnouncement(w, r)
}
