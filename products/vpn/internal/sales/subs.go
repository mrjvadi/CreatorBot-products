package sales

// A product with a sub is made on the panels of its sub instead of the
// location's (package legs keeps the other accounts).

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/legs"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// UseKeeper shares the process's keeper of accounts.
func (s *Sales) UseKeeper(k *legs.Keeper) { s.legs = k }

// subTargets are the healthy panels of a sub in its order, the one an earlier
// try settled on first.
func (s *Sales) subTargets(ctx context.Context, plan []store.SubEntry, first int) ([]target, error) {
	var out []target
	for _, e := range plan {
		i := slices.IndexFunc(out, func(t target) bool { return t.Panel.ID == e.Config.PanelID })
		if i < 0 {
			p, err := s.st.Panel(ctx, e.Config.PanelID)
			if err != nil {
				return nil, err
			}
			out, i = append(out, target{Panel: p}), len(out)
		}
		if !slices.ContainsFunc(out[i].Configs, func(c store.Config) bool { return c.ID == e.Config.ID }) {
			out[i].Configs = append(out[i].Configs, e.Config)
		}
	}
	out = slices.DeleteFunc(out, func(t target) bool { return !t.Panel.Enabled || t.Panel.Health != store.HealthHealthy })
	for i, t := range out {
		if t.Panel.Kind == panel.KindXUI && !t.Panel.MultiInbound {
			out[i].Configs = t.Configs[:1]
		}
		if t.Panel.ID == first {
			out = append([]target{out[i]}, slices.Delete(slices.Clone(out), i, i+1)...)
			break
		}
	}
	return out, nil
}

// targetsFor lists where a product's account may be made.
func (s *Sales) targetsFor(ctx context.Context, prod store.Product, w want, first int) ([]target, error) {
	if prod.ID != 0 {
		plan, err := s.st.ProductSub(ctx, prod.ID)
		if err != nil {
			return nil, err
		}
		if len(plan) > 0 {
			return s.subTargets(ctx, plan, first)
		}
	}
	return s.choose(ctx, w, first)
}

// sellable reports whether a product can be made now: on its sub's panels, or
// else on the location's offers.
func (s *Sales) sellable(ctx context.Context, p store.Product, offers []store.Offer) (bool, error) {
	plan, err := s.st.ProductSub(ctx, p.ID)
	if err != nil {
		return false, err
	}
	if len(plan) == 0 {
		return len(pick(offers, want{category: categoryOf(p)})) > 0, nil
	}
	t, err := s.subTargets(ctx, plan, 0)
	return len(t) > 0, err
}

// join makes the other accounts of a new service and tells the admins which
// panel is still waited for. It returns the service as it is then.
func (s *Sales) join(ctx context.Context, v store.Service) store.Service {
	if err := s.legs.Apply(ctx, v.ID, true); err != nil {
		s.log.Warn("accounts of a new service", "service", v.ID, "err", err)
		return v
	}
	if names := s.legs.Pending(ctx, v.ID); len(names) > 0 {
		s.note.NotifyAdmins(ctx, func(ctx context.Context) string {
			return lang.T(ctx, "admin.sub_pending", kitlang.V{"service": strconv.FormatInt(v.ID, 10),
				"panels": texts.Esc(strings.Join(names, " · "))})
		})
	}
	if fresh, err := s.st.Service(ctx, v.ID); err == nil {
		return fresh
	}
	return v
}

// fulfilShared applies a renewal or an extension of a service with several
// accounts: at least one panel must answer before the money is applied, the
// change is written once with the order, and every account then follows.
func (s *Sales) fulfilShared(ctx context.Context, o store.Order, v store.Service) (Outcome, error) {
	if err := s.legs.EnsureLocked(ctx, v.ID); err != nil {
		return Outcome{}, err
	}
	answered, cause := s.legs.Read(ctx, v.ID)
	if answered == 0 {
		if cause == nil {
			cause = errors.New("no account to reach")
		}
		return Outcome{}, failed(cause)
	}
	v, err := s.st.Service(ctx, v.ID)
	if err != nil {
		return Outcome{}, err
	}
	vol, exp, err := s.targets(ctx, o, v)
	if err != nil {
		return Outcome{}, err
	}
	changed, err := s.st.FulfillOrder(ctx, o.ID, v.ID, serviceChange(o.Kind, vol, exp))
	if err != nil {
		return Outcome{}, err
	}
	if err := s.st.SettleUsage(ctx, v.ID, time.Time{}, s.now()); err != nil {
		s.log.Warn("usage after a change", "service", v.ID, "err", err)
	}
	if err := s.legs.ApplyLocked(ctx, v.ID, true); err != nil {
		s.log.Warn("accounts after a change", "service", v.ID, "err", err) // the job goes on
	}
	nv, err := s.st.Service(ctx, v.ID)
	o.Status = store.OrderFulfilled
	return Outcome{Order: o, Service: nv, SubURL: nv.SubURL, Changed: changed}, err
}

// Shared reports whether a service is kept on several panels, which cannot be
// moved to a location.
func (s *Sales) Shared(ctx context.Context, serviceID int64) bool {
	ok, err := s.legs.Shared(ctx, serviceID)
	return err == nil && ok
}

// movable refuses to move a service whose panels come from its sub.
func (s *Sales) movable(ctx context.Context, serviceID int64) error {
	shared, err := s.legs.Shared(ctx, serviceID)
	if err == nil && shared {
		return &panelFailure{class: "not_movable", err: ErrNotSold}
	}
	return err
}
