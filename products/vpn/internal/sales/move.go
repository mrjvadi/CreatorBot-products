package sales

import (
	"context"
	"errors"
	"time"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// fulfilMove creates the account on the new location's panel, switches the
// service over, then removes the old account (best effort: an old account
// that cannot be removed is reported, the customer is already on the new one).
func (s *Sales) fulfilMove(ctx context.Context, o store.Order) (Outcome, error) {
	v, err := s.st.Service(ctx, o.ServiceID)
	if err != nil {
		return Outcome{}, err
	}
	if err := s.movable(ctx, v.ID); err != nil {
		return Outcome{}, err
	}
	if o, err = s.pickUsername(ctx, o, func(d *store.OrderDetail) *string { return &d.ToUsername }); err != nil {
		return Outcome{}, err
	}
	oldPanel, err := s.st.Panel(ctx, v.PanelID)
	if err != nil {
		return Outcome{}, err
	}
	remaining := s.remainingVolume(ctx, oldPanel, v)
	var exp time.Time
	if v.ExpiresAt != nil {
		exp = *v.ExpiresAt
	}
	category, err := s.categoryOfService(ctx, v)
	if err != nil {
		return Outcome{}, err
	}
	cands, err := s.choose(ctx, want{location: o.Detail.ToLocationID, category: category}, o.Detail.ToPanelID)
	if err != nil {
		return Outcome{}, err
	}
	if len(cands) == 0 {
		return Outcome{}, &panelFailure{class: "no_panel", err: ErrNoStock}
	}
	req := panel.CreateRequest{Username: o.Detail.ToUsername, DataLimit: remaining, ExpiresAt: exp}
	var lastErr error
	for _, t := range cands {
		req.Inbounds = t.refs()
		acct, err := s.createOn(ctx, t.Panel, req)
		if errors.Is(err, panel.ErrOutgoing) {
			return Outcome{}, err
		}
		if err != nil {
			lastErr = err
			if derr := s.discard(ctx, t.Panel, req.Username, err); errors.Is(derr, panel.ErrOutgoing) {
				return Outcome{}, derr
			}
			continue
		}
		return s.switchOver(ctx, o, v, oldPanel, t, acct, remaining)
	}
	return Outcome{}, failed(lastErr)
}

// remainingVolume is what is left of a service's volume as bytes (0 stays
// unlimited; a used-up volume stays above zero, because zero means unlimited
// on a panel).
func (s *Sales) remainingVolume(ctx context.Context, p store.Panel, v store.Service) int64 {
	if v.VolumeBytes == 0 {
		return 0
	}
	used := v.UsedBytes
	if u, ok := s.liveAccount(ctx, p, v.Username); ok {
		used = max(used, u.UsedData)
	}
	return max(v.VolumeBytes-used, gib/1024)
}

// switchOver points the service at its new account and closes the order in one
// transaction; only then does the old account go.
func (s *Sales) switchOver(ctx context.Context, o store.Order, v store.Service, oldPanel store.Panel, to target, acct *panel.User, remaining int64) (Outcome, error) {
	zero := time.Time{}
	change := store.ServiceChange{PanelID: to.Panel.ID, ConfigIDs: to.ids(), LocationID: o.Detail.ToLocationID, Username: o.Detail.ToUsername,
		SubURL: acct.SubURL, VolumeBytes: &remaining, UsedBytes: new(int64), ExpiresAt: &zero, Status: store.SvcActive, ResetReminders: true}
	if v.ExpiresAt != nil {
		change.ExpiresAt = v.ExpiresAt
	}
	if _, err := s.st.UpdateOrderDetail(ctx, o.ID, func(d *store.OrderDetail) { d.ToPanelID = to.Panel.ID }); err != nil {
		return Outcome{}, err
	}
	changed, err := s.st.FulfillOrder(ctx, o.ID, v.ID, change)
	if err != nil {
		return Outcome{}, err
	}
	if changed {
		if od, err := s.open(ctx, oldPanel); err != nil || od.DeleteUser(ctx, v.Username) != nil {
			s.note.NotifyAdmins(ctx, func(ctx context.Context) string {
				return lang.T(ctx, "admin.old_account", kitlang.V{"account": texts.Esc(v.Username), "panel": texts.Esc(oldPanel.Name)})
			})
		}
	}
	nv, err := s.st.Service(ctx, v.ID)
	o.Status = store.OrderFulfilled
	return Outcome{Order: o, Service: nv, Links: acct.Links, SubURL: acct.SubURL, Changed: changed}, err
}
