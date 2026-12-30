package web

import (
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/mrjvadi/products/guardian/internal/admin"
	"github.com/mrjvadi/products/guardian/internal/store"
)

type codeView struct {
	ID        int64     `json:"id"`
	Code      string    `json:"code"`
	Link      string    `json:"link"`
	TargetID  int64     `json:"target_id"`
	Slug      string    `json:"slug"`
	Title     string    `json:"title"`
	Entered   int64     `json:"entered"`
	Sent      int64     `json:"sent"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	Created   *bool     `json:"created,omitempty"`
}

func (h *Handler) viewCode(c store.Code) codeView {
	link := ""
	if h.BotUsername != "" {
		link = "https://t.me/" + h.BotUsername + "?start=" + url.QueryEscape(c.Code)
	}
	return codeView{c.ID, c.Code, link, c.TargetID, c.Slug, c.Title, c.Entered, c.Sent, c.CreatedAt, c.UpdatedAt, nil}
}

func intParam(r *http.Request, name string, def, max int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil || n < 0 {
		return def
	}
	if n > max {
		return max
	}
	return n
}

func (h *Handler) listCodes(w http.ResponseWriter, r *http.Request) {
	tid, _ := strconv.ParseInt(r.URL.Query().Get("target"), 10, 64)
	cs, total, err := h.Store.ListCodes(r.Context(), store.CodeFilter{TargetID: tid, Q: r.URL.Query().Get("q"),
		Limit: intParam(r, "limit", 50, 200), Offset: intParam(r, "offset", 0, 1<<20)})
	if err != nil {
		storeErr(w, err)
		return
	}
	out := make([]codeView, 0, len(cs))
	for _, c := range cs {
		out = append(out, h.viewCode(c))
	}
	reply(w, http.StatusOK, map[string]any{"items": out, "total": total})
}

// addCodes makes one guardian code per picked uploader code (K2). A single
// item may carry a custom guardian code.
func (h *Handler) addCodes(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageTargets) {
		return
	}
	var body struct {
		TargetID int64 `json:"target_id"`
		Items    []struct {
			Slug  string `json:"slug"`
			Title string `json:"title"`
		} `json:"items"`
		Code string `json:"code"`
	}
	if !decode(w, r, &body) {
		return
	}
	if len(body.Items) == 0 || (body.Code != "" && len(body.Items) != 1) {
		fail(w, http.StatusBadRequest, "invalid")
		return
	}
	var out []codeView
	if body.Code != "" {
		c, err := h.Store.AddCode(r.Context(), body.TargetID, body.Items[0].Slug, body.Items[0].Title, body.Code)
		if err != nil {
			storeErr(w, err)
			return
		}
		t := true
		v := h.viewCode(c)
		v.Created = &t
		out = append(out, v)
	} else {
		items := make([]store.BulkItem, len(body.Items))
		for i, it := range body.Items {
			items[i] = store.BulkItem{Slug: it.Slug, Title: it.Title}
		}
		cs, created, err := h.Store.AddCodes(r.Context(), body.TargetID, items)
		if err != nil {
			storeErr(w, err)
			return
		}
		for i, c := range cs {
			v := h.viewCode(c)
			cr := created[i]
			v.Created = &cr
			out = append(out, v)
		}
	}
	reply(w, http.StatusCreated, map[string]any{"items": out})
}

func (h *Handler) patchCode(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageTargets) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		TargetID *int64  `json:"target_id"`
		Slug     *string `json:"slug"`
		Title    *string `json:"title"`
	}
	if !decode(w, r, &body) {
		return
	}
	c, err := h.Store.PatchCode(r.Context(), id, store.CodePatch{TargetID: body.TargetID, Slug: body.Slug, Title: body.Title})
	if err != nil {
		storeErr(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"code": h.viewCode(c)})
}

func (h *Handler) deleteCode(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageTargets) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.Store.DeleteCode(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]bool{"ok": true})
}
