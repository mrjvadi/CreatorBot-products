package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// subStore is what the subs routes need.
type subStore interface {
	Subs(ctx context.Context) ([]store.Sub, error)
	SaveSub(ctx context.Context, id int64, in store.SubInput) (int64, error)
	DeleteSub(ctx context.Context, id int64) error
	SetServiceSub(ctx context.Context, serviceID int64, subID *int64) error
	ServiceSubChoice(ctx context.Context, serviceID int64) (*int64, error)
	ProductSubs(ctx context.Context) (map[int]int64, error)
	Accounts(ctx context.Context, serviceID int64) ([]store.Account, error)
	DeleteAccount(ctx context.Context, serviceID int64, panelID int) error
	MarkRevoke(ctx context.Context, serviceID int64, panelID int, due bool) error
	SettleUsage(ctx context.Context, serviceID int64, onlineAt, now time.Time) error
	ConfigHosts(ctx context.Context, configID int) ([]store.ConfigHost, error)
}

func (h *Handler) subRoutes(m router) {
	m.HandleFunc("GET /api/subs", h.listSubs)
	m.HandleFunc("POST /api/subs", h.saveSub)
	m.HandleFunc("PUT /api/subs/{id}", h.saveSub)
	m.HandleFunc("POST /api/subs/info", h.previewInfo)
	m.HandleFunc("DELETE /api/subs/{id}", h.deleteSub)
	m.HandleFunc("PUT /api/services/{id}/sub", h.setServiceSub)
}

type subView struct {
	ID         int64           `json:"id"`
	Name       string          `json:"name"`
	Enabled    bool            `json:"enabled"`
	Items      []store.SubItem `json:"items"`
	ProductIDs []int           `json:"product_ids"`
	Services   int             `json:"services"`
}

// subChoice is one line that can be put in a sub: a host, or the inbound's own.
type subChoice struct {
	store.SubItem
	PanelID  int    `json:"panel_id"`
	Panel    string `json:"panel"`
	Inbound  string `json:"inbound_name"`
	Remark   string `json:"remark"` // empty: the panel's own line
	Address  string `json:"address"`
	Protocol string `json:"protocol"`
	Off      bool   `json:"off"`      // the host is switched off, or the inbound is gone
	OneOnly  bool   `json:"one_only"` // the panel holds an account in one inbound
}

type subProduct struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
	SubID int64  `json:"sub_id"`
}

type subsData struct {
	Subs     []subView    `json:"subs"`
	Choices  []subChoice  `json:"choices"`
	Products []subProduct `json:"products"`
	On       bool         `json:"on"`
	InfoOn   bool         `json:"info_on"`
}

func (h *Handler) subsData(ctx context.Context) (subsData, error) {
	out := subsData{Subs: []subView{}, Choices: []subChoice{}, Products: []subProduct{}}
	list, err := h.Store.Subs(ctx)
	if err != nil {
		return out, err
	}
	for _, s := range list {
		out.Subs = append(out.Subs, subView{ID: s.ID, Name: s.Name, Enabled: s.Enabled, Items: s.Items,
			ProductIDs: append([]int{}, s.ProductIDs...), Services: s.Services})
	}
	if out.Choices, err = h.subChoices(ctx); err != nil {
		return out, err
	}
	products, err := h.Store.Products(ctx)
	if err != nil {
		return out, err
	}
	of, err := h.Store.ProductSubs(ctx)
	if err != nil {
		return out, err
	}
	for _, p := range products {
		out.Products = append(out.Products, subProduct{ID: p.ID, Title: p.Title, SubID: of[p.ID]})
	}
	return out, nil
}

// subChoices are the lines of every panel that can serve a sub.
func (h *Handler) subChoices(ctx context.Context) ([]subChoice, error) {
	panels, err := h.Store.Panels(ctx)
	if err != nil {
		return nil, err
	}
	configs, err := h.Store.Configs(ctx)
	if err != nil {
		return nil, err
	}
	out := []subChoice{}
	for _, p := range panels {
		if p.Kind == panel.KindManual {
			continue
		}
		for _, c := range configs {
			if c.PanelID != p.ID {
				continue
			}
			hosts, err := h.Store.ConfigHosts(ctx, c.ID)
			if err != nil {
				return nil, err
			}
			out = append(out, configChoices(p, c, hosts)...)
		}
	}
	return out, nil
}

// configChoices are one config's inbounds, each followed by its hosts.
func configChoices(p store.Panel, c store.Config, hosts []store.ConfigHost) []subChoice {
	var out []subChoice
	for _, in := range c.Listeners() {
		name := in.Name
		if name == "" {
			name = c.Title
		}
		base := subChoice{SubItem: store.SubItem{ConfigID: c.ID, Inbound: in.Key}, PanelID: p.ID, Panel: p.Name,
			Inbound: name, Protocol: in.Protocol, Off: c.Missing(), OneOnly: p.Kind == panel.KindXUI && !p.MultiInbound}
		out = append(out, base)
		for _, host := range hosts {
			if host.Inbound != in.Key {
				continue
			}
			line := base
			id := host.ID
			line.HostID, line.Remark, line.Off = &id, host.Remark, c.Missing() || !host.Enabled
			if len(host.Address) > 0 {
				line.Address = host.Address[0]
			}
			out = append(out, line)
		}
	}
	return out
}

func (h *Handler) listSubs(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Panels) {
		return
	}
	h.replySubs(w, r)
}

func (h *Handler) replySubs(w http.ResponseWriter, r *http.Request) {
	data, err := h.subsData(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	stored, err := h.Store.Settings(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	data.On = stored["feature.subs"] != "0"
	data.InfoOn = stored["feature.subs_info"] != "0"
	panelapi.Reply(w, http.StatusOK, data)
}

func (h *Handler) saveSub(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name       string          `json:"name"`
		Enabled    bool            `json:"enabled"`
		Items      []store.SubItem `json:"items"`
		ProductIDs []int           `json:"product_ids"`
	}
	if !h.require(w, r, admin.Panels) || !decode(w, r, &b) {
		return
	}
	id := int64(0)
	if r.Method == http.MethodPut {
		var ok bool
		if id, ok = pathID64(w, r); !ok {
			return
		}
	}
	id, err := h.Store.SaveSub(r.Context(), id, store.SubInput{Name: b.Name, Enabled: b.Enabled, Items: b.Items, ProductIDs: b.ProductIDs})
	if err != nil {
		h.subErr(w, err)
		return
	}
	h.audit(r, "sub.save", "sub:"+strconv.FormatInt(id, 10), map[string]any{"name": b.Name, "lines": len(b.Items), "shown": infoCount(b.Items), "products": len(b.ProductIDs)})
	h.replySubs(w, r)
}

func (h *Handler) subErr(w http.ResponseWriter, err error) {
	var line store.SubInfoError
	switch {
	case errors.As(err, &line):
		badField(w, "items", infoRefusal(panelLang(w), line))
	case errors.Is(err, store.ErrSubInfoMany):
		badField(w, "items", lang.Own.Bundle().Printer(panelLang(w)).T("web.subs.info.many", kitlang.V{"n": strconv.Itoa(store.MaxInfoLines)}))
	case errors.Is(err, store.ErrSubName):
		badField(w, "name", lang.M("web.subs.bad_name"))
	case errors.Is(err, store.ErrSubItem):
		badField(w, "items", lang.M("web.subs.bad_line"))
	case errors.Is(err, store.ErrSubManual):
		badField(w, "items", lang.M("web.subs.no_manual"))
	case errors.Is(err, store.ErrSubSingle):
		badField(w, "items", lang.M("web.subs.one_inbound"))
	case errors.Is(err, store.ErrConflict):
		fail(w, http.StatusConflict, "conflict", lang.M("web.subs.conflict"))
	default:
		h.storeErr(w, err)
	}
}

func (h *Handler) deleteSub(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Panels) {
		return
	}
	id, ok := pathID64(w, r)
	if !ok {
		return
	}
	if err := h.Store.DeleteSub(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrConflict) {
			fail(w, http.StatusConflict, "in_use", lang.M("web.subs.in_use"))
			return
		}
		h.storeErr(w, err)
		return
	}
	h.audit(r, "sub.delete", "sub:"+strconv.FormatInt(id, 10), nil)
	h.replySubs(w, r)
}
