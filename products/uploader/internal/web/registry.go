package web

import (
	"context"
	"net/http"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
)

// How a lane adds API routes without editing web.go:
//
//	// internal/web/folders.go
//	type folderStore interface {                // the lane's own, narrow
//		Folders(ctx context.Context) ([]store.Folder, error)
//	}
//	func init() { registrars = append(registrars, registerFolders) }
//	func registerFolders(h *Handler, mux *http.ServeMux) {
//		fs, ok := storeAs[folderStore](h)
//		if !ok {
//			return // a fake store without folders: the routes simply do not exist
//		}
//		mux.HandleFunc("GET /api/folders", func(w http.ResponseWriter, r *http.Request) {
//			...fs.Folders(r.Context())...
//		})
//	}
//
// The central Store interface in web.go does not change. *store.Store
// satisfies every lane's interface, and a test fake implements only the
// interfaces its test uses. Helpers available to a lane file because it is in
// this package: h.require (permission), h.loadCode, h.detail, h.log, h.now,
// reply, fail, decode, adminOf.

// registrars are run by New, in registration order (file-name order of the
// init functions), against the handler's mux. Routes are matched by Go's
// ServeMux patterns, so a lane's pattern must not collide with another's;
// ServeMux panics on a conflicting pair, at start-up and in `go test`.
var registrars []func(h *Handler, mux *http.ServeMux)

// storeAs asserts that the wired store also implements a lane's narrow
// interface.
func storeAs[T any](h *Handler) (T, bool) {
	t, ok := h.store.(T)
	return t, ok
}

// ext returns a dependency the host wired into Options.Ext under key, as T.
// It is how a lane gets something that is not the store (a Redis-backed
// pending-state writer for Lane A, a payment gateway client for Lane P)
// without adding a field to Options. ok is false when the host did not wire
// it, and the lane degrades instead of panicking.
func ext[T any](h *Handler, key string) (T, bool) {
	v, ok := h.ext[key].(T)
	return v, ok
}

// FileSender sends a stored file to a chat, as the bot. Optional: the
// "send this code to me" button needs it (Lane A). *tg.Client implements it.
type FileSender interface {
	SendFile(ctx context.Context, chatID int64, kind, fileID, caption string) (tg.Message, error)
}

// fileSender returns the Messenger as a FileSender when it is one.
func (h *Handler) fileSender() (FileSender, bool) {
	fs, ok := h.msg.(FileSender)
	return fs, ok
}

// requireAny answers 403 unless the admin holds at least one of the
// permissions. Handy for a route a lane shares between two roles.
func (h *Handler) requireAny(w http.ResponseWriter, r *http.Request, ps ...admin.Permission) bool {
	for _, p := range ps {
		if adminOf(r).Can(p) {
			return true
		}
	}
	fail(w, http.StatusForbidden, "you do not have permission for this")
	return false
}
