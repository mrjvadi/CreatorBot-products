package web

import (
	"context"
	"net/http"

	"github.com/mrjvadi/products/uploader/internal/archive"
	"github.com/mrjvadi/products/uploader/internal/code"
)

// ExtSharedArchive tells the panel whether the host configured an archive group.
const ExtSharedArchive = "shared_archive"

// ExtArchiveSync is the running catalog sync (an ArchiveSync).
const ExtArchiveSync = "archive_sync"

// ArchiveSync is what the card needs from the catalog sync.
type ArchiveSync interface {
	Status(ctx context.Context) archive.Status
	Trigger()
}

type archivePreferences struct {
	Available bool `json:"available"`
	Enabled   bool `json:"enabled"`
	// Sync is present only while the archive is available.
	Sync *archive.Status `json:"sync,omitempty"`
}

func init() {
	registrars = append(registrars, registerSharedArchive)
}

func registerSharedArchive(h *Handler, mux *http.ServeMux) {
	mux.HandleFunc("GET /api/shared-archive", h.sharedArchive)
	mux.HandleFunc("PUT /api/shared-archive", h.sharedArchive)
}

// archiveOpen is true while the host configured the archive and the owner
// switched it on: the one answer every panel path asks before showing or
// sending an archive code.
func (h *Handler) archiveOpen(ctx context.Context) bool {
	available, _ := h.ext[ExtSharedArchive].(bool)
	if !available {
		return false
	}
	v, err := h.store.Setting(ctx, code.SharedArchiveSetting)
	return err == nil && v == "1"
}

func (h *Handler) archiveView(ctx context.Context, enabled bool) archivePreferences {
	available, _ := h.ext[ExtSharedArchive].(bool)
	out := archivePreferences{Available: available, Enabled: enabled}
	if sync, ok := h.ext[ExtArchiveSync].(ArchiveSync); ok && available {
		st := sync.Status(ctx)
		out.Sync = &st
	}
	return out
}

func (h *Handler) sharedArchive(w http.ResponseWriter, r *http.Request) {
	if !adminOf(r).IsOwner {
		fail(w, http.StatusForbidden, "you do not have permission for this")
		return
	}
	available, _ := h.ext[ExtSharedArchive].(bool)
	ctx := r.Context()
	if r.Method == http.MethodGet {
		enabled, err := h.store.Setting(ctx, code.SharedArchiveSetting)
		if err != nil {
			fail(w, http.StatusInternalServerError, "could not load shared archive")
			return
		}
		reply(w, http.StatusOK, h.archiveView(ctx, enabled == "1"))
		return
	}
	var body struct {
		Enabled *bool `json:"enabled"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Enabled == nil {
		fail(w, http.StatusBadRequest, "enabled is required")
		return
	}
	if *body.Enabled && !available {
		fail(w, http.StatusConflict, "the shared archive is not configured")
		return
	}
	value := "0"
	if *body.Enabled {
		value = "1"
	}
	if err := h.store.SetSetting(ctx, code.SharedArchiveSetting, value); err != nil {
		fail(w, http.StatusInternalServerError, "could not save shared archive")
		return
	}
	if sync, ok := h.ext[ExtArchiveSync].(ArchiveSync); ok && *body.Enabled {
		sync.Trigger() // a late opt-in gets the whole catalog right away
	}
	reply(w, http.StatusOK, h.archiveView(ctx, *body.Enabled))
}
