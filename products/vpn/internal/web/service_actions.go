package web

import (
	"context"
	"errors"
	"fmt"
	"html"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Opener builds the driver of a stored panel.
type Opener func(ctx context.Context, p store.Panel) (panel.Panel, error)

// Notifier tells a customer something through the bot.
type Notifier interface {
	Notify(ctx context.Context, user int64, text string)
}

const gib = int64(1) << 30

// The actions an admin can run on a service, one or in bulk.
const (
	actEnable      = "enable"
	actDisable     = "disable"
	actAddGB       = "add_gb"
	actReduceGB    = "reduce_gb"
	actAddDays     = "add_days"
	actResetUsage  = "reset_usage"
	actRevokeSub   = "revoke_sub"
	actClearIPs    = "clear_ips"
	actDeviceLimit = "device_limit"
	actNote        = "note"
	actDelete      = "delete"
	actMessage     = "message"
	actRenew       = "renew"
)

// isBulk: the actions that make sense on many services at once.
func isBulk(t string) bool {
	switch t {
	case actEnable, actDisable, actAddGB, actReduceGB, actAddDays, actResetUsage, actDelete, actMessage:
		return true
	}
	return false
}

// isKeyed: these actions move a limit by an amount, so a retry with the same
// key must not move it twice.
func isKeyed(t string) bool {
	switch t {
	case actAddGB, actReduceGB, actAddDays, actRenew:
		return true
	}
	return false
}

// extends: the actions that would give a free trial more than it was made with.
func extends(t string) bool {
	switch t {
	case actAddGB, actAddDays, actRenew, actResetUsage:
		return true
	}
	return false
}

// actionBody is one action and what it needs.
type actionBody struct {
	Type      string  `json:"type"`
	Key       string  `json:"key"`
	GB        float64 `json:"gb"`
	Days      int     `json:"days"`
	Limit     *int    `json:"limit"`
	Note      *string `json:"note"`
	Text      string  `json:"text"`
	OnPanel   bool    `json:"on_panel"`
	ProductID int     `json:"product_id"`
}

// Result codes of one action on one service. "" is done; the rest say why not.
const (
	codeDone        = ""
	codeUnchanged   = "unchanged" // already so, or the same key was used before
	codeUnsupported = "unsupported"
	codeUnavailable = "panel_unavailable"
	codeMissing     = "panel_missing"
	codeRejected    = "rejected"
	codeInvalid     = "invalid"
	codeUnlimited   = "unlimited"
	codeNeverEnds   = "never_expires"
	codeTooLow      = "too_low"
	codeGone        = "gone"
	codeTrial       = "trial"
	codeNoNotify    = "no_notifier"
	codeStore       = "store"
)

// resultText is the Persian sentence of a result code.
func resultText(code string) string {
	switch code {
	case codeUnchanged:
		return lang.M("web.action.unchanged")
	case codeUnsupported:
		return lang.M("web.action.unsupported")
	case codeUnavailable:
		return lang.M("web.action.panel_down")
	case codeMissing:
		return lang.M("web.action.no_account")
	case codeRejected:
		return lang.M("web.action.rejected")
	case codeInvalid:
		return lang.M("web.errors.bad_value")
	case codeUnlimited:
		return lang.M("web.action.unlimited")
	case codeNeverEnds:
		return lang.M("web.action.no_expiry")
	case codeTooLow:
		return lang.M("web.action.too_little_left")
	case codeGone:
		return lang.M("web.action.removed")
	case codeNoNotify:
		return lang.M("web.action.no_messages")
	case codeStore:
		return lang.M("web.action.not_saved")
	}
	return trialText(code)
}

// trialText is the sentence of the one code only a free trial meets.
func trialText(code string) string {
	if code == codeTrial {
		return lang.M("web.action.trial")
	}
	return ""
}

// result is the outcome of one action on one service.
type result struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Changed bool   `json:"changed"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// session carries what one request opens: panels and their drivers once each.
type session struct {
	h       *Handler
	ctx     context.Context
	actor   int64
	now     time.Time
	panels  map[int]store.Panel
	drivers map[int]panel.Panel
	prods   map[int]store.Product
	lang    string // the panel's, "" for Persian
}

func (h *Handler) newSession(w http.ResponseWriter, r *http.Request) *session {
	return &session{h: h, ctx: r.Context(), lang: panelLang(w), actor: adminOf(r).TelegramID, now: h.Now(),
		panels: map[int]store.Panel{}, drivers: map[int]panel.Panel{}, prods: map[int]store.Product{}}
}

func (s *session) driver(panelID int) (panel.Panel, error) {
	if d, ok := s.drivers[panelID]; ok {
		return d, nil
	}
	if s.h.Open == nil {
		return nil, fmt.Errorf("%w: no panel connector", panel.ErrUnavailable)
	}
	p, ok := s.panels[panelID]
	if !ok {
		var err error
		if p, err = s.h.Store.Panel(s.ctx, panelID); err != nil {
			return nil, err
		}
		s.panels[panelID] = p
	}
	d, err := s.h.Open(s.ctx, p)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", panel.ErrUnavailable, err)
	}
	s.drivers[panelID] = d
	return d, nil
}

func (s *session) product(id int) (store.Product, error) {
	if p, ok := s.prods[id]; ok {
		return p, nil
	}
	p, err := s.h.Store.Product(s.ctx, id)
	if err == nil {
		s.prods[id] = p
	}
	return p, err
}

// classify turns a failure into a result code.
func classify(err error) string {
	switch {
	case err == nil:
		return codeDone
	case errors.Is(err, panel.ErrUnsupported):
		return codeUnsupported
	case errors.Is(err, panel.ErrNotFound):
		return codeMissing
	case errors.Is(err, panel.ErrUnavailable), errors.Is(err, panel.ErrAuth):
		return codeUnavailable
	case errors.Is(err, panel.ErrRejected), errors.Is(err, store.ErrInvalid):
		return codeRejected
	default:
		return codeStore
	}
}

func serviceStatus(st panel.Status) string {
	switch st {
	case panel.StatusActive:
		return store.SvcActive
	case panel.StatusLimited:
		return store.SvcLimited
	case panel.StatusExpired:
		return store.SvcExpired
	case panel.StatusOnHold:
		return store.SvcOnHold
	}
	return store.SvcDisabled
}

func latestOf(a time.Time, b *time.Time) time.Time {
	if b != nil && b.After(a) {
		return *b
	}
	return a
}

func limitBytes(gb float64) int64 { return int64(math.Round(gb * float64(gib))) }

// validate checks the fields an action needs before anything is touched; it
// returns the name of the first bad field, or "".
func (a actionBody) validate() string {
	if f := a.badField(); f != "" {
		return f
	}
	if isKeyed(a.Type) && len(a.Key) < 8 {
		return "key"
	}
	return ""
}

func (a actionBody) badField() string {
	switch a.Type {
	case actAddGB, actReduceGB, actAddDays, actDeviceLimit:
		return a.badNumber()
	case actNote, actMessage, actRenew:
		return a.badText()
	case actEnable, actDisable, actResetUsage, actRevokeSub, actClearIPs, actDelete:
		return ""
	}
	return "type"
}

func (a actionBody) badNumber() string {
	switch {
	case (a.Type == actAddGB || a.Type == actReduceGB) && !(a.GB > 0 && a.GB <= 100000):
		return "gb"
	case a.Type == actAddDays && (a.Days < 1 || a.Days > 3650):
		return "days"
	case a.Type == actDeviceLimit && (a.Limit == nil || *a.Limit < 0 || *a.Limit > 1000):
		return "limit"
	}
	return ""
}

func (a actionBody) badText() string {
	switch a.Type {
	case actNote:
		if a.Note == nil || utf8.RuneCountInString(*a.Note) > 500 {
			return "note"
		}
	case actMessage:
		if n := utf8.RuneCountInString(strings.TrimSpace(a.Text)); n == 0 || n > 1000 {
			return "text"
		}
	case actRenew:
		if a.ProductID <= 0 {
			return "product_id"
		}
	}
	return ""
}

// resultCode maps what do returned to the code of the result and whether it
// counts as done (a repeat of a finished action is done, not failed).
func resultCode(err error) (code string, ok bool) {
	switch {
	case err == nil:
		return codeDone, true
	case errors.Is(err, errUnchanged):
		return codeUnchanged, true
	case errors.Is(err, errUnlimited):
		return codeUnlimited, false
	case errors.Is(err, errNeverEnds):
		return codeNeverEnds, false
	case errors.Is(err, errTooLow):
		return codeTooLow, false
	case errors.Is(err, errGone):
		return codeGone, false
	case errors.Is(err, errTrial):
		return codeTrial, false
	case errors.Is(err, errNoNotify):
		return codeNoNotify, false
	case errors.Is(err, errInvalid):
		return codeInvalid, false
	}
	return classify(err), false
}

// auditDetail is what the audit line of an action says: names and numbers, never a secret.
func auditDetail(v store.Service, a actionBody, res result) map[string]any {
	detail := map[string]any{"user": v.UserID, "account": v.Username, "ok": res.OK}
	if res.Code != "" {
		detail["code"] = res.Code
	}
	switch a.Type {
	case actAddGB, actReduceGB:
		detail["gb"] = a.GB
	case actAddDays:
		detail["days"] = a.Days
	case actDeviceLimit:
		detail["limit"] = *a.Limit
	case actDelete:
		detail["on_panel"] = a.OnPanel
	case actRenew:
		detail["product"] = a.ProductID
	case actMessage:
		detail["chars"] = utf8.RuneCountInString(a.Text)
	}
	return detail
}

// run does the action on one service and audits it. It never panics on a
// panel failure: the result says what happened.
func (s *session) run(v store.Service, a actionBody) result {
	res := result{ID: v.ID, Name: v.Username}
	changed, err := s.do(v, a)
	res.Code, res.OK = resultCode(err)
	if res.Code == codeStore && !errors.Is(err, errStoreAfterPanel) {
		s.h.Log.Warn("service action failed", "service", v.ID, "action", a.Type, "err", err)
	}
	res.Changed = changed && res.Code == codeDone
	res.Message = lang.Say(s.lang, resultText(res.Code))
	if changed || res.Code == codeStore {
		s.h.audit2(s.ctx, s.actor, "service."+a.Type, fmt.Sprintf("service:%d", v.ID), auditDetail(v, a, res))
	}
	return res
}

var (
	errUnchanged       = errors.New("unchanged")
	errUnlimited       = errors.New("unlimited")
	errNeverEnds       = errors.New("never expires")
	errTooLow          = errors.New("too low")
	errGone            = errors.New("gone")
	errTrial           = errors.New("free trial")
	errNoNotify        = errors.New("no notifier")
	errInvalid         = errors.New("invalid")
	errStoreAfterPanel = errors.New("store failed after the panel changed")
)

// do runs the action; changed says whether something moved. A keyed action
// claims its key first and gives the claim back if it fails, so a retry runs
// it again; a claim that was already there is errUnchanged.
func (s *session) do(v store.Service, a actionBody) (changed bool, err error) {
	if v.Status == store.SvcRemoved {
		return false, errGone
	}
	if v.Trial && extends(a.Type) {
		return false, errTrial
	}
	release, err := s.claim(v, a)
	if err != nil {
		return false, err
	}
	defer func() {
		if !changed {
			release()
		}
	}()
	switch a.Type {
	case actNote:
		return true, s.h.Store.SetServiceNote(s.ctx, v.ID, strings.TrimSpace(*a.Note))
	case actMessage:
		if s.h.Notify == nil {
			return false, errNoNotify
		}
		s.h.Notify.Notify(s.ctx, v.UserID, html.EscapeString(strings.TrimSpace(a.Text)))
		return true, nil
	}
	if changed, ok, err := s.shared(v, a); ok {
		return changed, err
	}
	drv, err := s.driver(v.PanelID)
	if err != nil {
		return false, err
	}
	return s.onPanel(drv, v, a)
}

// onPanel runs the actions that go through the panel's driver.
func (s *session) onPanel(drv panel.Panel, v store.Service, a actionBody) (bool, error) {
	switch a.Type {
	case actEnable, actDisable:
		return s.toggle(drv, v, a.Type == actEnable)
	case actAddGB, actReduceGB, actAddDays:
		return s.limits(drv, v, a)
	case actResetUsage:
		if err := drv.ResetUsage(s.ctx, v.Username); err != nil {
			return false, err
		}
		zero := int64(0)
		return true, s.write(v, store.ServiceChange{UsedBytes: &zero, ResetReminders: true})
	case actRevokeSub, actClearIPs, actDeviceLimit:
		return s.tool(drv, v, a)
	case actRenew:
		return s.renew(drv, v, a)
	case actDelete:
		if a.OnPanel {
			if err := drv.DeleteUser(s.ctx, v.Username); err != nil && !errors.Is(err, panel.ErrNotFound) {
				return false, err
			}
		}
		return true, s.write(v, store.ServiceChange{Status: store.SvcRemoved})
	}
	return false, errInvalid
}

// tool runs the optional power tools; a driver without the method answers
// panel.ErrUnsupported.
func (s *session) tool(drv panel.Panel, v store.Service, a actionBody) (bool, error) {
	switch a.Type {
	case actRevokeSub:
		rev, ok := drv.(panel.SubRevoker)
		if !ok {
			return false, panel.ErrUnsupported
		}
		u, err := rev.RevokeSub(s.ctx, v.Username)
		if err != nil {
			return false, err
		}
		return true, wrapStore(s.h.Store.RecordRevoked(s.ctx, v.ID, u.SubURL, s.now))
	case actClearIPs:
		c, ok := drv.(panel.IPClearer)
		if !ok {
			return false, panel.ErrUnsupported
		}
		return true, c.ClearIPs(s.ctx, v.Username)
	}
	l, ok := drv.(panel.DeviceLimiter)
	if !ok {
		return false, panel.ErrUnsupported
	}
	if err := l.SetDeviceLimit(s.ctx, v.Username, *a.Limit); err != nil {
		return false, err
	}
	return true, wrapStore(s.h.Store.SetServiceDeviceLimit(s.ctx, v.ID, *a.Limit))
}

// wrapStore marks a store failure that follows a panel change: the panel is
// already right and the next usage sync repairs our copy.
func wrapStore(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%w: %w", errStoreAfterPanel, err)
}

func (s *session) write(v store.Service, ch store.ServiceChange) error {
	return wrapStore(s.h.Store.ApplyServiceChange(s.ctx, v.ID, ch))
}

func (s *session) toggle(drv panel.Panel, v store.Service, on bool) (bool, error) {
	if on && v.Status != store.SvcDisabled && v.Status != store.SvcExpired {
		return false, errUnchanged
	}
	if !on && v.Status == store.SvcDisabled {
		return false, errUnchanged
	}
	var err error
	if on {
		err = drv.EnableUser(s.ctx, v.Username)
	} else {
		err = drv.DisableUser(s.ctx, v.Username)
	}
	if err != nil {
		return false, err
	}
	next := store.SvcDisabled
	if on {
		next = store.SvcActive
		if u, gerr := drv.GetUser(s.ctx, v.Username); gerr == nil {
			next = serviceStatus(u.Status)
		}
	}
	return true, s.write(v, store.ServiceChange{Status: next})
}

// newLimits are the volume or end date add GB, reduce GB and add days give.
func (s *session) newLimits(v store.Service, a actionBody) (store.ServiceChange, panel.UpdateRequest, error) {
	upd := panel.UpdateRequest{}
	ch := store.ServiceChange{ResetReminders: true}
	switch a.Type {
	case actAddGB, actReduceGB:
		if v.VolumeBytes == 0 {
			return ch, upd, errUnlimited
		}
		vol := v.VolumeBytes + limitBytes(a.GB)
		if a.Type == actReduceGB {
			vol = v.VolumeBytes - limitBytes(a.GB)
			if vol < 1<<20 {
				return ch, upd, errTooLow
			}
		}
		upd.DataLimit, ch.VolumeBytes = &vol, &vol
	case actAddDays:
		if v.ExpiresAt == nil {
			return ch, upd, errNeverEnds
		}
		t := latestOf(s.now, v.ExpiresAt).AddDate(0, 0, a.Days)
		upd.ExpiresAt, ch.ExpiresAt = &t, &t
	}
	return ch, upd, nil
}

// limits is add GB, reduce GB and add days: the new absolute value goes to the
// panel first (a lowered limit on our side first would be raised back by the
// usage sync), then into our record, which can only follow.
func (s *session) limits(drv panel.Panel, v store.Service, a actionBody) (bool, error) {
	ch, upd, err := s.newLimits(v, a)
	if err != nil {
		return false, err
	}
	u, err := drv.UpdateUser(s.ctx, v.Username, upd)
	if err != nil {
		return false, err
	}
	if v.Status == store.SvcLimited || v.Status == store.SvcExpired {
		ch.Status = serviceStatus(u.Status)
	}
	return true, s.write(v, ch)
}

// packageOf is the volume and end date a renewal with prod gives.
func (s *session) packageOf(v store.Service, prod store.Product) (vol int64, exp time.Time) {
	if prod.VolumeGB != nil {
		vol = int64(*prod.VolumeGB) * gib
	}
	if prod.Days > 0 {
		exp = latestOf(s.now, v.ExpiresAt).AddDate(0, 0, prod.Days)
	}
	return vol, exp
}

// renew is «تمدید با پلن»: the plan's volume and days, the usage back to zero,
// the account switched on; no money moves (the admin gives it).
func (s *session) renew(drv panel.Panel, v store.Service, a actionBody) (bool, error) {
	prod, err := s.product(a.ProductID)
	if err != nil {
		return false, err
	}
	vol, exp := s.packageOf(v, prod)
	if err := drv.ResetUsage(s.ctx, v.Username); err != nil {
		return false, err
	}
	if _, err := drv.UpdateUser(s.ctx, v.Username, panel.UpdateRequest{DataLimit: &vol, ExpiresAt: &exp}); err != nil {
		return false, err
	}
	if err := drv.EnableUser(s.ctx, v.Username); err != nil {
		return false, err
	}
	zero := int64(0)
	return true, s.write(v, store.ServiceChange{VolumeBytes: &vol, UsedBytes: &zero, ExpiresAt: &exp, Status: store.SvcActive, ResetReminders: true})
}

// claim takes the action's key for the service when the action is keyed. The
// returned function gives it back; it does nothing for an action without a key.
func (s *session) claim(v store.Service, a actionBody) (release func(), err error) {
	if !isKeyed(a.Type) {
		return func() {}, nil
	}
	claimed, err := s.h.Store.ClaimAction(s.ctx, a.Key, v.ID, a.Type, s.actor)
	if err != nil {
		return nil, err
	}
	if !claimed {
		return nil, errUnchanged
	}
	return func() {
		if rerr := s.h.Store.ReleaseAction(s.ctx, a.Key, v.ID); rerr != nil {
			s.h.Log.Error("action claim not released", "service", v.ID, "err", rerr)
		}
	}, nil
}
