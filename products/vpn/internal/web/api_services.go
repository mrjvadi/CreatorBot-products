package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"rsc.io/qr"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/delivery"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/registry"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Granter gives a customer a service without a sale (*sales.Sales implements it).
type Granter interface {
	Grant(ctx context.Context, r sales.GrantRequest) (store.Service, bool, error)
}

//nolint:gochecknoglobals // words read from the embedded files
var (
	msgNoOpen    = lang.M("web.services.no_panel_link")
	msgNoGrant   = lang.M("web.services.no_manual")
	msgBadSelect = lang.M("web.services.selection")
)

// panelView is what the list needs to know about a service's panel: its name
// and which power tools its software has.
type svcPanelView struct {
	ID   int        `json:"id"`
	Name string     `json:"name"`
	Kind string     `json:"kind"`
	Caps panel.Caps `json:"caps"`
}

func (h *Handler) panelViews(ctx context.Context) ([]svcPanelView, error) {
	ps, err := h.Store.Panels(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]svcPanelView, 0, len(ps))
	for _, p := range ps {
		out = append(out, svcPanelView{p.ID, p.Name, p.Kind, registry.CapsFor(p.Kind)})
	}
	return out, nil
}

// queryOf reads the list's filter, search and sort from the query string.
func (h *Handler) queryOf(r *http.Request) (store.ServiceQuery, bool) {
	q := r.URL.Query()
	user, _ := panelapi.PositiveInt(q.Get("user"))
	pn, _ := panelapi.PositiveInt(q.Get("panel"))
	page, _ := panelapi.PositiveInt(q.Get("page"))
	per, _ := panelapi.PositiveInt(q.Get("per"))
	sq := store.ServiceQuery{State: q.Get("state"), Q: q.Get("q"), PanelID: int(pn), User: user, Sort: q.Get("sort"),
		Page: int(page), PerPage: int(per), Now: h.Now()}
	return sq, store.ValidState(sq.State) && store.ValidSort(sq.Sort) && len(sq.Q) <= 100
}

func (h *Handler) listServices(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Users) {
		return
	}
	sq, ok := h.queryOf(r)
	if !ok {
		badField(w, "state", msgInvalid)
		return
	}
	list, total, err := h.Store.FindServices(r.Context(), sq)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	views := make([]serviceView, 0, len(list))
	for _, s := range list {
		views = append(views, viewService(s, h.Now()))
	}
	pv, err := h.panelViews(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := map[string]any{"items": views, "total": total, "page": max(sq.Page, 1), "per": clampPer(sq.PerPage), "panels": pv}
	if r.URL.Query().Get("counts") == "1" {
		counts, err := h.Store.ServiceCounts(r.Context(), h.Now())
		if err != nil {
			h.storeErr(w, err)
			return
		}
		out["counts"] = counts
	}
	panelapi.Reply(w, http.StatusOK, out)
}

func clampPer(n int) int {
	if n <= 0 || n > 100 {
		return 25
	}
	return n
}

// liveView is what the panel says about an account right now.
type liveView struct {
	OK          bool       `json:"ok"`
	Code        string     `json:"code"`
	Status      string     `json:"status"`
	UsedBytes   int64      `json:"used_bytes"`
	OnlineAt    *time.Time `json:"online_at"`
	Online      bool       `json:"online"`
	IPs         []string   `json:"ips"`
	DeviceLimit int        `json:"device_limit"`
}

// live reads the account from its panel; a panel that does not answer leaves
// the stored numbers and says so in Code.
func (s *session) live(v store.Service) liveView {
	out := liveView{IPs: []string{}}
	drv, err := s.driver(v.PanelID)
	if err != nil {
		out.Code = classify(err)
		return out
	}
	u, err := drv.GetUser(s.ctx, v.Username)
	if err != nil {
		out.Code = classify(err)
		return out
	}
	out.OK, out.Status, out.UsedBytes, out.DeviceLimit = true, serviceStatus(u.Status), u.UsedData, u.DeviceLimit
	if !u.OnlineAt.IsZero() {
		t := u.OnlineAt
		out.OnlineAt = &t
		out.Online = !t.Before(s.now.Add(-store.OnlineWindow))
	}
	if l, ok := drv.(panel.IPLister); ok && panel.CapsOf(drv).ConnectedIPs {
		if ips, err := l.ConnectedIPs(s.ctx, v.Username); err == nil {
			out.IPs = ips
		}
	}
	return out
}

func (h *Handler) getService(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Users) {
		return
	}
	id, ok := pathID64(w, r)
	if !ok {
		return
	}
	v, err := h.Store.Service(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	pn, err := h.Store.Panel(r.Context(), v.PanelID)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	hist, err := h.Store.AuditFor(r.Context(), id, 0, 50)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	reply := map[string]any{
		"service":    viewService(v, h.Now()),
		"panel":      svcPanelView{pn.ID, pn.Name, pn.Kind, registry.CapsFor(pn.Kind)},
		"activity":   hist,
		"revoked_at": v.SubRevokedAt,
	}
	h.connection(r, v, pn, reply)
	if v.Status != store.SvcRemoved {
		if tok, err := h.Store.SubToken(r.Context(), id); err == nil {
			reply["page_url"] = h.pageLink(r.Context(), tok)
		}
	}
	accounts, err := h.accountViews(r.Context(), v)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	reply["sub"] = accounts
	// a service with several accounts is shown by their stored state, not live
	if v.Status != store.SvcRemoved && r.URL.Query().Get("live") != "0" && len(accounts.Accounts) == 0 {
		reply["live"] = h.newSession(w, r).live(v)
	}
	panelapi.Reply(w, http.StatusOK, reply)
}

// connection puts into reply what the customer of v connects with, so support
// sees the same: a link, or the configs. live=0 asks no panel.
func (h *Handler) connection(r *http.Request, v store.Service, pn store.Panel, reply map[string]any) {
	var res delivery.Result
	switch {
	case v.Status == store.SvcRemoved:
	case r.URL.Query().Get("live") == "0":
		res.URL = h.links.Address(r.Context(), v, pn)
	default:
		res = h.links.For(r.Context(), v, pn, nil)
	}
	configs := append([]string{}, res.Configs...)
	reply["sub_url"], reply["configs"] = res.URL, configs
	reply["has_qr"] = res.URL != "" || len(configs) > 0
}

// serviceQR draws what the customer scans as a PNG: the link, or the first
// config. Only an admin of users sees it.
func (h *Handler) serviceQR(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Users) {
		return
	}
	id, ok := pathID64(w, r)
	if !ok {
		return
	}
	v, err := h.Store.Service(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	pn, err := h.Store.Panel(r.Context(), v.PanelID)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	var text string
	if v.Status != store.SvcRemoved {
		res := h.links.For(r.Context(), v, pn, nil)
		if text = res.URL; len(res.Configs) > 0 {
			text = res.Configs[0]
		}
	}
	code, err := qr.Encode(text, qr.M)
	if text == "" || err != nil { // nothing, or a config too long for a QR
		fail(w, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	code.Scale = 6
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(code.PNG())
}

func actionFail(w http.ResponseWriter, field string) {
	if field == "key" {
		badField(w, "key", lang.M("web.services.need_key"))
		return
	}
	badField(w, field, msgInvalid)
}

// serviceAction runs one action on one service. 200 with the result, even
// when the action was refused for a reason of the account (see Code).
func (h *Handler) serviceAction(w http.ResponseWriter, r *http.Request) {
	var a actionBody
	if !h.require(w, r, admin.Users) || !decode(w, r, &a) {
		return
	}
	id, ok := pathID64(w, r)
	if !ok {
		return
	}
	if f := a.validate(); f != "" {
		actionFail(w, f)
		return
	}
	v, err := h.Store.Service(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	if a.Type != actNote && a.Type != actMessage && h.Open == nil {
		fail(w, http.StatusServiceUnavailable, "unavailable", msgNoOpen)
		return
	}
	res := h.newSession(w, r).run(v, a)
	cur, err := h.Store.Service(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"result": res, "service": viewService(cur, h.Now())})
}

// bulkBody selects services by id or by the list's own filter, and says what to do.
type bulkBody struct {
	IDs    []int64    `json:"ids"`
	Match  *matchBody `json:"match"`
	Action actionBody `json:"action"`
	DryRun bool       `json:"dry_run"`
}

type matchBody struct {
	State   string `json:"state"`
	Q       string `json:"q"`
	PanelID int    `json:"panel"`
}

// bulkServices runs one action over a selection, one service at a time, and
// answers a summary. dry_run only counts: the preview before the real call.
func (h *Handler) bulkServices(w http.ResponseWriter, r *http.Request) {
	var b bulkBody
	if !h.require(w, r, admin.Users) || !decode(w, r, &b) {
		return
	}
	if !h.bulkValid(w, b) {
		return
	}
	list, more, ok := h.selectServices(w, r, b)
	if !ok {
		return
	}
	if b.DryRun {
		names := []string{}
		for _, v := range list[:min(len(list), 5)] {
			names = append(names, v.Username)
		}
		panelapi.Reply(w, http.StatusOK, map[string]any{"count": len(list), "more": more, "sample": names})
		return
	}
	sess := h.newSession(w, r)
	out := make([]result, 0, len(list))
	done, skipped, failed := 0, 0, 0
	for _, v := range list {
		if r.Context().Err() != nil {
			break
		}
		res := sess.run(v, b.Action)
		switch {
		case res.Code == codeUnchanged:
			skipped++
		case res.OK:
			done++
		default:
			failed++
		}
		out = append(out, res)
	}
	h.audit(r, "service.bulk", "bulk", map[string]any{"type": b.Action.Type, "count": len(list), "done": done, "skipped": skipped, "failed": failed})
	panelapi.Reply(w, http.StatusOK, map[string]any{"total": len(list), "done": done, "skipped": skipped, "failed": failed, "more": more, "items": out})
}

// selectServices resolves the selection to services; it has answered 400 when it fails.
func (h *Handler) selectServices(w http.ResponseWriter, r *http.Request, b bulkBody) (list []store.Service, more, ok bool) {
	var err error
	switch {
	case len(b.IDs) > 0 && b.Match == nil:
		if len(b.IDs) > store.MaxBulk {
			fail(w, http.StatusBadRequest, "too_many", msgBadSelect)
			return nil, false, false
		}
		list, err = h.Store.ServicesByID(r.Context(), b.IDs)
	case b.Match != nil && len(b.IDs) == 0:
		sq := store.ServiceQuery{State: b.Match.State, Q: b.Match.Q, PanelID: b.Match.PanelID, Now: h.Now()}
		if !store.ValidState(sq.State) {
			badField(w, "state", msgInvalid)
			return nil, false, false
		}
		list, more, err = h.Store.ServicesMatching(r.Context(), sq)
	default:
		fail(w, http.StatusBadRequest, "no_selection", msgBadSelect)
		return nil, false, false
	}
	if err != nil {
		h.storeErr(w, err)
		return nil, false, false
	}
	if len(list) == 0 {
		fail(w, http.StatusBadRequest, "no_selection", msgBadSelect)
		return nil, false, false
	}
	return list, more, true
}

// grantService gives a customer a service from a product, without a sale; the
// admin can make it start counting at the first connection.
func (h *Handler) grantService(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ProductID  int    `json:"product_id"`
		LocationID int    `json:"location_id"`
		OnHold     bool   `json:"on_hold"`
		Note       string `json:"note"`
		Key        string `json:"key"`
	}
	if !h.require(w, r, admin.Users) || !decode(w, r, &b) {
		return
	}
	id, ok := pathID64(w, r)
	if !ok {
		return
	}
	if !h.grantValid(w, b.Key, b.Note, b.ProductID, b.LocationID) {
		return
	}
	v, created, err := h.Grant.Grant(r.Context(), sales.GrantRequest{User: id, ProductID: b.ProductID, LocationID: b.LocationID,
		OnHold: b.OnHold, Note: strings.TrimSpace(b.Note), Key: b.Key, By: adminOf(r).TelegramID})
	switch {
	case errors.Is(err, sales.ErrOnHoldUnsupported):
		fail(w, http.StatusConflict, "unsupported", lang.M("web.services.no_on_hold"))
		return
	case errors.Is(err, sales.ErrNoStock):
		fail(w, http.StatusConflict, "no_panel", lang.M("web.services.no_panel"))
		return
	case errors.Is(err, panel.ErrUnavailable), errors.Is(err, panel.ErrAuth):
		fail(w, http.StatusBadGateway, "panel_unavailable", resultText(codeUnavailable))
		return
	case err != nil:
		h.Log.Warn("grant failed", "user", id, "err", err)
		h.storeErr(w, err)
		return
	}
	if created {
		h.audit(r, "service.grant", "service:"+strconv.FormatInt(v.ID, 10), map[string]any{"user": id, "account": v.Username, "product": b.ProductID, "on_hold": b.OnHold})
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"service": viewService(v, h.Now()), "created": created})
}

// bulkValid checks a bulk request before anything is selected; it has
// answered 400 or 503 when it returns false.
func (h *Handler) bulkValid(w http.ResponseWriter, b bulkBody) bool {
	if !isBulk(b.Action.Type) {
		badField(w, "type", msgInvalid)
		return false
	}
	if f := b.Action.validate(); f != "" && !(b.DryRun && f == "key") {
		actionFail(w, f)
		return false
	}
	if b.Action.Type != actMessage && h.Open == nil && !b.DryRun {
		fail(w, http.StatusServiceUnavailable, "unavailable", msgNoOpen)
		return false
	}
	return true
}

// grantValid checks a grant request; it has answered when it returns false.
func (h *Handler) grantValid(w http.ResponseWriter, key, note string, product, location int) bool {
	switch {
	case h.Grant == nil:
		fail(w, http.StatusServiceUnavailable, "unavailable", msgNoGrant)
	case len(key) < 8:
		actionFail(w, "key")
	case product <= 0:
		badField(w, "product_id", msgInvalid)
	case location <= 0:
		badField(w, "location_id", msgInvalid)
	case len([]rune(note)) > 500:
		badField(w, "note", msgInvalid)
	default:
		return true
	}
	return false
}
