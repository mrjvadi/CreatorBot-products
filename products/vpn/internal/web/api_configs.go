package web

import (
	"context"
	"net/http"
	"time"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/inventory"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// configStore is what the configs page needs of the store.
type configStore interface {
	Configs(ctx context.Context) ([]store.Config, error)
	Config(ctx context.Context, id int) (store.Config, error)
	UpdateConfigs(ctx context.Context, ids []int, p store.ConfigPatch) error
	SyncConfigs(ctx context.Context, panelID int, inv panel.Inventory, now time.Time) error
	hostStore
}

const (
	syncTimeout = 15 * time.Second
	maxBulk     = 1000
)

type configPanelView struct {
	ID       int        `json:"id"`
	Name     string     `json:"name"`
	Kind     string     `json:"kind"`
	Health   string     `json:"health"`
	Enabled  bool       `json:"enabled"`
	OneOnly  bool       `json:"one_only"` // an account takes one config per sale
	SyncedAt *time.Time `json:"synced_at"`
}

type inboundView struct {
	panel.Inbound
	Hosts int `json:"hosts"`
}

type configView struct {
	ID          int           `json:"id"`
	PanelID     int           `json:"panel_id"`
	Ref         string        `json:"ref"`
	Title       string        `json:"title"`
	Detail      string        `json:"detail"`
	Protocol    string        `json:"protocol"`
	Network     string        `json:"network"`
	Security    string        `json:"security"`
	Port        int           `json:"port"`
	Enabled     bool          `json:"enabled"`
	Missing     bool          `json:"missing"`
	LocationIDs []int         `json:"location_ids"`
	CategoryIDs []int         `json:"category_ids"`
	Inbounds    []inboundView `json:"inbounds"`
}

type soldView struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	CategoryID  *int   `json:"category_id"`
	LocationIDs []int  `json:"location_ids"`
	Visible     bool   `json:"visible"`
}

// configsReply is everything the page shows; no list is ever null.
type configsReply struct {
	Panels     []configPanelView `json:"panels"`
	Configs    []configView      `json:"configs"`
	Locations  []locationView    `json:"locations"`
	Categories []categoryView    `json:"categories"`
	Products   []soldView        `json:"products"`
}

// requireConfigs lets in whoever manages panels or the catalog.
func (h *Handler) requireConfigs(w http.ResponseWriter, r *http.Request) bool {
	if adminOf(r).Can(admin.Catalog) {
		return true
	}
	return h.require(w, r, admin.Panels)
}

func (h *Handler) listConfigs(w http.ResponseWriter, r *http.Request) {
	if !h.requireConfigs(w, r) {
		return
	}
	out, err := h.configsPage(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, out)
}

func (h *Handler) configsPage(ctx context.Context) (configsReply, error) {
	out := configsReply{Panels: []configPanelView{}, Configs: []configView{}, Locations: []locationView{},
		Categories: []categoryView{}, Products: []soldView{}}
	for _, add := range []func(context.Context, *configsReply) error{h.addPanels, h.addConfigs, h.addCatalog} {
		if err := add(ctx, &out); err != nil {
			return out, err
		}
	}
	return out, nil
}

func (h *Handler) addPanels(ctx context.Context, out *configsReply) error {
	panels, err := h.Store.Panels(ctx)
	for _, p := range panels {
		out.Panels = append(out.Panels, configPanelView{ID: p.ID, Name: p.Name, Kind: p.Kind, Health: p.Health, Enabled: p.Enabled,
			OneOnly: p.Kind == panel.KindXUI && !p.MultiInbound, SyncedAt: p.ConfigsSyncedAt})
	}
	return err
}

func (h *Handler) addConfigs(ctx context.Context, out *configsReply) error {
	configs, err := h.Store.Configs(ctx)
	if err != nil {
		return err
	}
	hosts, err := h.Store.HostCounts(ctx)
	if err != nil {
		return err
	}
	for _, c := range configs {
		v := configView{ID: c.ID, PanelID: c.PanelID, Ref: c.Ref, Title: c.Title, Detail: c.Detail, Protocol: c.Protocol,
			Network: c.Network, Security: c.Security, Port: c.Port, Enabled: c.Enabled, Missing: c.Missing(),
			LocationIDs: ints(c.LocationIDs), CategoryIDs: ints(c.CategoryIDs), Inbounds: []inboundView{}}
		for _, in := range c.Listeners() {
			v.Inbounds = append(v.Inbounds, inboundView{in, hosts[store.HostKey{ConfigID: c.ID, Inbound: in.Key}]})
		}
		out.Configs = append(out.Configs, v)
	}
	return nil
}

func (h *Handler) addCatalog(ctx context.Context, out *configsReply) error {
	locations, err := h.Store.Locations(ctx)
	if err != nil {
		return err
	}
	for _, l := range locations {
		out.Locations = append(out.Locations, viewLocation(l))
	}
	categories, err := h.Store.Categories(ctx)
	if err != nil {
		return err
	}
	for _, c := range categories {
		out.Categories = append(out.Categories, categoryView(c))
	}
	products, err := h.Store.Products(ctx)
	for _, p := range products {
		out.Products = append(out.Products, soldView{p.ID, p.Title, p.CategoryID, ints(p.LocationIDs), p.Visible})
	}
	return err
}

type configPatchBody struct {
	IDs              []int `json:"ids"`
	Enabled          *bool `json:"enabled"`
	SetLocations     []int `json:"set_locations"`
	AddLocations     []int `json:"add_locations"`
	RemoveLocations  []int `json:"remove_locations"`
	SetCategories    []int `json:"set_categories"`
	AddCategories    []int `json:"add_categories"`
	RemoveCategories []int `json:"remove_categories"`
}

func (h *Handler) updateConfigs(w http.ResponseWriter, r *http.Request) {
	var b configPatchBody
	if !h.requireConfigs(w, r) || !decode(w, r, &b) {
		return
	}
	if len(b.IDs) == 0 || len(b.IDs) > maxBulk {
		badField(w, "ids", lang.M("web.configs.pick"))
		return
	}
	err := h.Store.UpdateConfigs(r.Context(), b.IDs, store.ConfigPatch{Enabled: b.Enabled, SetLocations: b.SetLocations,
		AddLocations: b.AddLocations, Remove: b.RemoveLocations, SetCategories: b.SetCategories,
		AddCategories: b.AddCategories, RemoveCategories: b.RemoveCategories})
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "config.update", "configs", map[string]any{"ids": b.IDs, "enabled": b.Enabled})
	h.listConfigs(w, r)
}

// readConfigs asks a panel what it has. False: it could not be asked.
func (h *Handler) readConfigs(ctx context.Context, p store.Panel) bool {
	if h.Open == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, syncTimeout)
	defer cancel()
	drv, err := h.Open(ctx, p)
	if err == nil {
		err = inventory.Sync(ctx, h.Store, p.ID, drv, h.Now())
	}
	if err != nil {
		// The panel's own words may carry its address.
		h.Log.Info("configs not read", "panel", p.ID)
	}
	return err == nil
}

func (h *Handler) syncPanel(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Panels) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := h.Store.Panel(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	if !h.readConfigs(r.Context(), p) {
		fail(w, http.StatusBadGateway, "panel_unreachable", lang.M("web.panel.no_answer"))
		return
	}
	h.audit(r, "panel.sync", idTarget("panel", id), nil)
	h.listConfigs(w, r)
}
