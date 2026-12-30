package web

import (
	"net/http"

	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/banner"
)

// Reading a banner's content back, for the panel to edit and preview it.

type contentView struct {
	Text     string          `json:"text"`
	Entities []banner.Entity `json:"entities"`
	// MediaKind is "" for a text post.
	MediaKind string `json:"media_kind"`
}

// viewContent is nil for a banner whose content was never recorded.
func viewContent(c banner.Content) *contentView {
	if c.Text == "" && c.Media == nil {
		return nil
	}
	v := &contentView{Text: c.Text, Entities: panelapi.List(c.Entities)}
	if c.Media != nil {
		v.MediaKind = c.Media.Kind
	}
	return v
}

// fileType is what the browser is told. The bytes are an upload, so it is
// never a type the browser would run.
func fileType(kind string) string {
	switch kind {
	case "photo":
		return "image/jpeg"
	case "video", "animation":
		return "video/mp4"
	}
	return "application/octet-stream"
}

func (h *Handler) bannerFile(w http.ResponseWriter, r *http.Request) {
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Banners) {
		return
	}
	b, err := h.Store.Banner(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	if h.Composer == nil || b.Content.Media == nil {
		panelapi.Fail(w, http.StatusNotFound, "not_found")
		return
	}
	data, err := h.Composer.DownloadFile(r.Context(), b.Content.Media.FileID, posterv1.MaxMediaSize)
	if err != nil {
		h.Log.Info("reading a banner's file", "banner", id, "err", err)
		panelapi.Fail(w, http.StatusBadGateway, "unavailable")
		return
	}
	w.Header().Set("Content-Type", fileType(b.Content.Media.Kind))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	w.Header().Set("Cache-Control", "private, max-age=300")
	_, _ = w.Write(data) // the client went away; there is nobody to tell
}
