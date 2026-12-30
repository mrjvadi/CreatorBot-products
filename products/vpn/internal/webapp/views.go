package webapp

import (
	"cmp"
	"slices"
	"time"

	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// serviceView is a service as the lists show it.
type serviceView struct {
	ID        int64      `json:"id"`
	Title     string     `json:"title"`
	Location  string     `json:"location"`
	Status    string     `json:"status"`
	Used      int64      `json:"used_bytes"`
	Total     int64      `json:"total_bytes"`
	Percent   *int64     `json:"percent"`
	ExpiresAt *time.Time `json:"expires_at"`
	DaysLeft  *int       `json:"days_left"`
	Trial     bool       `json:"trial"`
}

func (a *app) serviceView(v store.Service) serviceView {
	now := a.Now()
	out := serviceView{ID: v.ID, Title: v.ProductTitle, Location: v.LocationLabel,
		Status: texts.EffectiveStatus(v.Status, v.ExpiresAt, now), Used: v.UsedBytes, Total: v.VolumeBytes, Trial: v.Trial}
	if v.VolumeBytes > 0 {
		p := min(v.UsedBytes*100/v.VolumeBytes, 100)
		out.Percent = &p
	}
	if v.ExpiresAt != nil {
		end := v.ExpiresAt.UTC()
		days := max(int(end.Sub(now).Hours()/24), 0)
		out.ExpiresAt, out.DaysLeft = &end, &days
	}
	return out
}

func (a *app) serviceViews(list []store.Service) []serviceView {
	out := []serviceView{}
	for _, v := range list {
		out = append(out, a.serviceView(v))
	}
	return out
}

// inUse are the services still working, the nearest to its end first.
func (a *app) inUse(list []store.Service, most int) []serviceView {
	live := []store.Service{}
	for _, v := range list {
		switch texts.EffectiveStatus(v.Status, v.ExpiresAt, a.Now()) {
		case store.SvcActive, store.SvcOnHold, store.SvcLimited:
			live = append(live, v)
		}
	}
	never := time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
	end := func(v store.Service) time.Time {
		if v.ExpiresAt == nil {
			return never
		}
		return *v.ExpiresAt
	}
	slices.SortStableFunc(live, func(x, y store.Service) int { return cmp.Compare(end(x).Unix(), end(y).Unix()) })
	return a.serviceViews(live[:min(len(live), most)])
}
