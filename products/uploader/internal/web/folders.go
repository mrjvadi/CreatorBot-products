package web

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Lane F: the folder tree's API. Every action is also a bot command
// (/folder, internal/bot/cmd_folders.go); both use the same store methods.
//
//	GET    /api/folders                the tree: every folder with its code count
//	POST   /api/folders                {title, parent_id}                 create
//	PUT    /api/folders/order          {parent_id, order: [ids]}          reorder one level
//	PUT    /api/folders/{id}           {title?, parent_id?}               rename / move ("" = top)
//	DELETE /api/folders/{id}?mode=     forbid (default) | parent | cascade
//	GET    /api/folders/{id}/codes     codes directly in it ("root" = in no folder)
//	POST   /api/folders/move-codes     {slugs, folder_id}                 put codes in a folder
//	GET    /api/codes/{slug}/folder    {folder_id, path}
//	PUT    /api/codes/{slug}/folder    {folder_id}                        "" takes it out
//
// Reading needs codes or stats; changing needs manage_codes. A code is never
// deleted with its folder. Errors are fixed English sentences the panel
// translates.

type folderWebStore interface {
	FolderTree(ctx context.Context) (store.FolderTreeView, error)
	CreateFolder(ctx context.Context, title, parent string) (store.FolderRow, error)
	RenameFolder(ctx context.Context, id, title string) (store.FolderRow, error)
	MoveFolder(ctx context.Context, id, parent string) (store.FolderRow, error)
	ReorderFolders(ctx context.Context, parent string, order []string) error
	DeleteFolder(ctx context.Context, id string, mode code.DeleteMode) (store.DeleteResult, error)
	MoveCodes(ctx context.Context, ids []code.ID, folder string) (int, error)
	FolderCodes(ctx context.Context, folder string) ([]store.FolderCode, error)
}

func init() { registrars = append(registrars, registerFolders) }

type folderView struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	ParentID  string    `json:"parent_id"`
	SortOrder int       `json:"sort_order"`
	Codes     int       `json:"codes"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

func viewFolder(r store.FolderRow) folderView {
	return folderView{ID: r.ID, Title: r.Title, ParentID: r.ParentID, SortOrder: r.SortOrder, Codes: r.Codes, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt}
}

type folderTreeView struct {
	Folders   []folderView `json:"folders"`
	RootCodes int          `json:"root_codes"`
	MaxDepth  int          `json:"max_depth"`
	MaxTitle  int          `json:"max_title"`
}

type folderCodeView struct {
	Slug    string `json:"slug"`
	Title   string `json:"title"`
	Items   int    `json:"items"`
	Enabled bool   `json:"enabled"`
}

type pathItem struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

func registerFolders(h *Handler, mux *http.ServeMux) {
	fs, ok := storeAs[folderWebStore](h)
	if !ok {
		return
	}
	read := func(w http.ResponseWriter, r *http.Request) bool {
		return h.requireAny(w, r, admin.ManageCodes, admin.ViewStats)
	}
	write := func(w http.ResponseWriter, r *http.Request) bool { return h.require(w, r, admin.ManageCodes) }

	mux.HandleFunc("GET /api/folders", func(w http.ResponseWriter, r *http.Request) {
		if !read(w, r) {
			return
		}
		v, err := fs.FolderTree(r.Context())
		if err != nil {
			h.folderError(w, err)
			return
		}
		out := folderTreeView{Folders: make([]folderView, 0, len(v.Folders)), RootCodes: v.RootCodes, MaxDepth: code.MaxFolderDepth, MaxTitle: code.MaxFolderTitle}
		for _, f := range v.Folders {
			out.Folders = append(out.Folders, viewFolder(f))
		}
		reply(w, http.StatusOK, out)
	})

	mux.HandleFunc("POST /api/folders", func(w http.ResponseWriter, r *http.Request) {
		if !write(w, r) {
			return
		}
		var in struct {
			Title    string `json:"title"`
			ParentID string `json:"parent_id"`
		}
		if !decode(w, r, &in) {
			return
		}
		f, err := fs.CreateFolder(r.Context(), in.Title, in.ParentID)
		if err != nil {
			h.folderError(w, err)
			return
		}
		reply(w, http.StatusCreated, viewFolder(f))
	})

	mux.HandleFunc("PUT /api/folders/order", func(w http.ResponseWriter, r *http.Request) {
		if !write(w, r) {
			return
		}
		var in struct {
			ParentID string   `json:"parent_id"`
			Order    []string `json:"order"`
		}
		if !decode(w, r, &in) {
			return
		}
		if err := fs.ReorderFolders(r.Context(), in.ParentID, in.Order); err != nil {
			h.folderError(w, err)
			return
		}
		reply(w, http.StatusOK, map[string]bool{"ok": true})
	})

	mux.HandleFunc("PUT /api/folders/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !write(w, r) {
			return
		}
		var in struct {
			Title    *string `json:"title"`
			ParentID *string `json:"parent_id"`
		}
		if !decode(w, r, &in) {
			return
		}
		if in.Title == nil && in.ParentID == nil {
			fail(w, http.StatusBadRequest, "nothing to change")
			return
		}
		id := r.PathValue("id")
		var (
			f   store.FolderRow
			err error
		)
		if in.ParentID != nil {
			if f, err = fs.MoveFolder(r.Context(), id, *in.ParentID); err != nil {
				h.folderError(w, err)
				return
			}
		}
		if in.Title != nil {
			if f, err = fs.RenameFolder(r.Context(), id, *in.Title); err != nil {
				h.folderError(w, err)
				return
			}
		}
		reply(w, http.StatusOK, viewFolder(f))
	})

	mux.HandleFunc("DELETE /api/folders/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !write(w, r) {
			return
		}
		mode, err := code.ParseDeleteMode(r.URL.Query().Get("mode"))
		if err != nil {
			fail(w, http.StatusBadRequest, "mode is forbid, parent or cascade")
			return
		}
		res, err := fs.DeleteFolder(r.Context(), r.PathValue("id"), mode)
		if err != nil {
			h.folderError(w, err)
			return
		}
		reply(w, http.StatusOK, map[string]int{"removed_folders": res.RemovedFolders, "moved_folders": res.MovedFolders, "moved_codes": res.MovedCodes})
	})

	mux.HandleFunc("GET /api/folders/{id}/codes", func(w http.ResponseWriter, r *http.Request) {
		if !read(w, r) {
			return
		}
		id := r.PathValue("id")
		if id == "root" {
			id = ""
		}
		list, err := fs.FolderCodes(r.Context(), id)
		if err != nil {
			h.folderError(w, err)
			return
		}
		out := make([]folderCodeView, 0, len(list))
		for _, c := range list {
			out = append(out, folderCodeView{Slug: string(c.Slug), Title: c.Title, Items: c.Items, Enabled: c.Enabled})
		}
		reply(w, http.StatusOK, out)
	})

	mux.HandleFunc("POST /api/folders/move-codes", func(w http.ResponseWriter, r *http.Request) {
		if !write(w, r) {
			return
		}
		var in struct {
			Slugs    []string `json:"slugs"`
			FolderID string   `json:"folder_id"`
		}
		if !decode(w, r, &in) {
			return
		}
		if len(in.Slugs) == 0 || len(in.Slugs) > 200 {
			fail(w, http.StatusBadRequest, "pick between 1 and 200 codes")
			return
		}
		ids := make([]code.ID, 0, len(in.Slugs))
		for _, raw := range in.Slugs {
			slug, err := code.ParseSlug(raw)
			if err != nil {
				fail(w, http.StatusNotFound, "no such code")
				return
			}
			c, err := h.store.CodeBySlug(r.Context(), slug)
			if err != nil {
				h.folderError(w, err)
				return
			}
			ids = append(ids, c.ID)
		}
		n, err := fs.MoveCodes(r.Context(), ids, in.FolderID)
		if err != nil {
			h.folderError(w, err)
			return
		}
		reply(w, http.StatusOK, map[string]int{"moved": n})
	})

	mux.HandleFunc("GET /api/codes/{slug}/folder", func(w http.ResponseWriter, r *http.Request) {
		if !read(w, r) {
			return
		}
		c, ok := h.loadCode(w, r)
		if !ok {
			return
		}
		out := struct {
			FolderID string     `json:"folder_id"`
			Path     []pathItem `json:"path"`
		}{FolderID: c.Folder, Path: []pathItem{}}
		if c.Folder != "" {
			v, err := fs.FolderTree(r.Context())
			if err != nil {
				h.folderError(w, err)
				return
			}
			fl := make([]code.Folder, len(v.Folders))
			for i, f := range v.Folders {
				fl[i] = f.Folder
			}
			for _, f := range code.NewTree(fl).Path(c.Folder) {
				out.Path = append(out.Path, pathItem{ID: f.ID, Title: f.Title})
			}
		}
		reply(w, http.StatusOK, out)
	})

	mux.HandleFunc("PUT /api/codes/{slug}/folder", func(w http.ResponseWriter, r *http.Request) {
		if !write(w, r) {
			return
		}
		var in struct {
			FolderID string `json:"folder_id"`
		}
		if !decode(w, r, &in) {
			return
		}
		c, ok := h.loadCode(w, r)
		if !ok {
			return
		}
		if _, err := fs.MoveCodes(r.Context(), []code.ID{c.ID}, in.FolderID); err != nil {
			h.folderError(w, err)
			return
		}
		reply(w, http.StatusOK, map[string]string{"folder_id": in.FolderID})
	})
}

func (h *Handler) folderError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrFolderNotEmpty):
		fail(w, http.StatusConflict, "the folder is not empty")
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "not found")
	case errors.Is(err, store.ErrInvalid):
		fail(w, http.StatusBadRequest, strings.TrimSuffix(err.Error(), ": invalid"))
	case errors.Is(err, store.ErrConflict):
		fail(w, http.StatusConflict, "conflicts with what is already there")
	default:
		h.log.Error("folders", "err", err)
		fail(w, http.StatusInternalServerError, "could not complete this")
	}
}
