package legs

import (
	"slices"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const (
	// A limit is lowered only when it is off by more than the larger of these
	// two, so the panel is not rewritten after every reading.
	limitStep  = 64 << 20
	limitShare = 10
)

// state is what an account should be.
type state struct {
	wanted bool // its panel is in the sub (or is the service's own)
	store.Applied
}

// panelsOf are the panels of the sub's lines, in their order.
func panelsOf(plan []store.SubEntry) []int {
	var out []int
	for _, e := range plan {
		if !slices.Contains(out, e.Config.PanelID) {
			out = append(out, e.Config.PanelID)
		}
	}
	return out
}

// refsOn are the configs the lines of a panel need.
func refsOn(plan []store.SubEntry, panelID int) []string {
	var out []string
	for _, e := range plan {
		if e.Config.PanelID == panelID && !slices.Contains(out, e.Config.Ref) {
			out = append(out, e.Config.Ref)
		}
	}
	return out
}

func refs(configs []store.Config) []string {
	var out []string
	for _, c := range configs {
		out = append(out, c.Ref)
	}
	return out
}

// subject is a service with what decides the state of its accounts.
type subject struct {
	v     store.Service
	plan  []store.SubEntry
	own   []string // the configs it was sold with, for a service without a sub now
	total int64
	now   time.Time
	// covered: an account of where the service belongs now is made and can
	// serve, so the others may be switched off.
	covered bool
}

// targets are the panels the service belongs on: its sub's, else its own.
func (s subject) targets() []int {
	if len(s.plan) > 0 {
		return panelsOf(s.plan)
	}
	return []int{s.v.PanelID}
}

// covers reports whether the replacement of the other accounts is there. While
// one of those still serves, only a target that is switched on counts; else
// one whose last pass went well.
func covers(targets []int, list []store.Account) bool {
	othersServe := slices.ContainsFunc(list, func(a store.Account) bool {
		return !slices.Contains(targets, a.PanelID) && a.Made && a.Applied.On
	})
	return slices.ContainsFunc(list, func(a store.Account) bool {
		return slices.Contains(targets, a.PanelID) && a.Made && (a.Applied.On || (!othersServe && a.LastError == ""))
	})
}

func unix(t *time.Time) int64 {
	if t == nil {
		return 0
	}
	return t.Unix()
}

// want is the state of the account a. An account the service no longer
// belongs on is kept serving until its replacement is made, so the customer
// is never left with nothing.
func (s subject) want(a store.Account) state {
	own := a.PanelID == s.v.PanelID
	target := slices.Contains(s.targets(), a.PanelID)
	w := state{wanted: target || (a.Made && !s.covered)}
	left := s.v.VolumeBytes - s.total
	w.On = w.wanted && s.v.Status == store.SvcActive && (s.v.ExpiresAt == nil || s.v.ExpiresAt.After(s.now)) &&
		(s.v.VolumeBytes == 0 || left > 0)
	w.Volume, w.Expire = s.v.VolumeBytes, unix(s.v.ExpiresAt)
	if s.v.VolumeBytes > 0 {
		// its own counter plus what is left: no panel knows what the others used
		w.Limit = a.LastRemote + max(left, 1)
	}
	if s.v.DeviceLimit != nil {
		w.Device = *s.v.DeviceLimit
	}
	switch {
	case !target:
		w.Inbounds = a.Applied.Inbounds
	case len(s.plan) > 0:
		w.Inbounds = refsOn(s.plan, a.PanelID)
	case own:
		w.Inbounds = s.own
	}
	return w
}

// limitStale reports whether the panel's limit has to be written again.
func limitStale(have, want store.Applied) bool {
	switch {
	case have.Volume != want.Volume, (have.Limit == 0) != (want.Limit == 0), have.Limit < 0:
		return true
	case want.Limit > have.Limit+1<<20:
		return true
	}
	return have.Limit-want.Limit > max(int64(limitStep), (want.Volume/limitShare))
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(a, b)
}

func timeOf(sec int64) time.Time {
	if sec == 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0)
}

// repair forgets what was told to a panel when it now holds less than that, or
// was switched off there, so that the next pass writes it again (V6).
func repair(a *store.Account, u panel.User) bool {
	changed := false
	if u.DataLimit != 0 && a.Applied.Limit > 0 && u.DataLimit+1<<20 < a.Applied.Limit {
		a.Applied.Limit, changed = -1, true
	}
	if !u.ExpiresAt.IsZero() && a.Applied.Expire > u.ExpiresAt.Unix()+60 {
		a.Applied.Expire, changed = -1, true
	}
	if a.Applied.On && u.Status == panel.StatusDisabled {
		a.Applied.On, changed = false, true
	}
	return changed
}
