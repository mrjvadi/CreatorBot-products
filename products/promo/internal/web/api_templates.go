package web

import (
	"bytes"
	"encoding/json"
	"net/http"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/store"
)

type templateView struct {
	ID   int32           `json:"id"`
	Kind string          `json:"kind"`
	Name string          `json:"name"`
	Data json.RawMessage `json:"data"`
}

func (h *Handler) listTemplates(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Banners) {
		return
	}
	list, err := h.Store.Templates(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := make([]templateView, len(list))
	for i, t := range list {
		out[i] = viewTemplate(t)
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out})
}

// strictJSON decodes data into v refusing unknown fields.
func strictJSON(data json.RawMessage, v any) bool {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(v) == nil
}

// checkTemplate normalises a template's data of the given kind, or says why not.
func checkTemplate(kind string, data json.RawMessage) (json.RawMessage, error) {
	var v interface {
		Validate() error
		NonNil()
	}
	switch kind {
	case "banner":
		v = &banner.Template{}
	case "campaign":
		v = &banner.CampaignTemplate{}
	default:
		return nil, &banner.FieldError{Field: "kind", Why: "banner or campaign"}
	}
	if !strictJSON(data, v) {
		return nil, &banner.FieldError{Field: "data", Why: "not a " + kind + " template"}
	}
	if err := v.Validate(); err != nil {
		return nil, err
	}
	v.NonNil()
	return json.Marshal(v)
}

// viewTemplate shows a saved template with its lists present, also for one
// saved before they were always written.
func viewTemplate(t store.Template) templateView {
	data := t.Data
	if fixed, err := checkTemplate(t.Kind, t.Data); err == nil {
		data = fixed
	}
	return templateView{t.ID, t.Kind, t.Name, data}
}

func (h *Handler) createTemplate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind string          `json:"kind"`
		Name string          `json:"name"`
		Data json.RawMessage `json:"data"`
	}
	if !h.require(w, r, admin.Banners) || !panelapi.Decode(w, r, &in) {
		return
	}
	data, err := checkTemplate(in.Kind, in.Data)
	if err == nil && (in.Name == "" || len([]rune(in.Name)) > banner.MaxName) {
		err = &banner.FieldError{Field: "name", Why: "1 to 64 characters"}
	}
	if err != nil {
		h.storeErr(w, err)
		return
	}
	t, err := h.Store.CreateTemplate(r.Context(), in.Kind, in.Name, data, adminOf(r).TelegramID)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusCreated, map[string]any{"template": viewTemplate(t)})
}

func (h *Handler) deleteTemplate(w http.ResponseWriter, r *http.Request) {
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Banners) {
		return
	}
	if err := h.Store.DeleteTemplate(r.Context(), id); err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]bool{"ok": true})
}

// template reads the template named in the body and checks its kind.
func (h *Handler) template(w http.ResponseWriter, r *http.Request, id int32, kind string) (store.Template, bool) {
	t, err := h.Store.Template(r.Context(), id)
	if err != nil || t.Kind != kind {
		h.storeErr(w, firstErr(err, store.ErrNotFound))
		return t, false
	}
	return t, true
}

func firstErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// bannerFromTemplate puts a banner template's flags and buttons on a banner
// and gives its replies the template's minutes, in order.
func (h *Handler) bannerFromTemplate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Template int32 `json:"template_id"`
		Version  int64 `json:"version"`
	}
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Banners) || !panelapi.Decode(w, r, &in) {
		return
	}
	t, ok := h.template(w, r, in.Template, "banner")
	if !ok {
		return
	}
	var tpl banner.Template
	cur, err := h.Store.Banner(r.Context(), id)
	if err != nil || !strictJSON(t.Data, &tpl) {
		h.storeErr(w, firstErr(err, store.ErrInvalid))
		return
	}
	sp := tpl.Apply(banner.Spec{Name: cur.Name})
	for i, rp := range cur.Replies {
		mins := int(rp.Duration.Minutes())
		if i < len(tpl.ReplyMinutes) {
			mins = tpl.ReplyMinutes[i]
		}
		sp.Replies = append(sp.Replies, banner.ReplySpec{Message: rp.Message, Minutes: mins})
	}
	b, err := h.Store.UpdateBanner(r.Context(), id, in.Version, sp)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"banner": viewBanner(b)})
}

// campaignFromTemplate makes a campaign with a template's timing and the
// banners and targets the editor names.
func (h *Handler) campaignFromTemplate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Template int32   `json:"template_id"`
		Name     string  `json:"name"`
		Banners  []int32 `json:"banners"`
		Tags     []int32 `json:"tags"`
		Chats    []int64 `json:"chats"`
	}
	if !h.require(w, r, admin.Banners) || !panelapi.Decode(w, r, &in) {
		return
	}
	t, ok := h.template(w, r, in.Template, "campaign")
	if !ok {
		return
	}
	var tpl banner.CampaignTemplate
	if !strictJSON(t.Data, &tpl) {
		h.storeErr(w, store.ErrInvalid)
		return
	}
	h.makeCampaign(w, r, tpl.Apply(banner.CampaignSpec{Name: in.Name, Banners: in.Banners, Tags: in.Tags, Chats: in.Chats}))
}
