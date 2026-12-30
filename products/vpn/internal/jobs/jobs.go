// Package jobs is the bot's housekeeping: it copies usage from the panels,
// warns customers before the end, switches expired accounts off and removes
// them after the grace period. Each job is one method that takes the time
// from the injected clock, so a test moves time and watches what happens.
//
// A job never gives a customer less than they paid for (V6): what a panel
// reports can only raise the stored limit and end date, and an account whose
// limit on the panel was lowered is put back.
package jobs

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/legs"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// Notifier says something to a customer.
type Notifier interface {
	Tell(ctx context.Context, user int64, note botcopy.Note)
	// Speaking is ctx in the language of user: a note's values are written
	// for the one who reads it.
	Speaking(ctx context.Context, user int64) context.Context
}

// Jobs runs the housekeeping.
type Jobs struct {
	st   *store.Store
	open sales.Opener
	note Notifier
	now  func() time.Time
	log  *slog.Logger
	legs *legs.Keeper
}

// New builds the jobs; now and log may be nil.
func New(st *store.Store, open sales.Opener, note Notifier, now func() time.Time, log *slog.Logger) *Jobs {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	// it fails only without a store or an opener, and then nothing here works
	keeper, _ := legs.New(legs.Options{Store: st, Open: open, Now: now, Log: log})
	return &Jobs{st: st, open: open, note: note, now: now, log: log, legs: keeper}
}

func (j *Jobs) settings(ctx context.Context) settings.Values {
	m, err := j.st.Settings(ctx)
	if err != nil {
		j.log.Warn("jobs: settings unreadable, using defaults", "err", err)
	}
	return settings.Parse(m)
}

// SyncReport counts what one sync saw.
type SyncReport struct {
	Panels, Services, Updated, Missing, Restored, Failed int
}

// Sync copies usage and state from every enabled panel that answers, and puts
// back a limit or end date a panel holds lower than what the customer paid for.
func (j *Jobs) Sync(ctx context.Context) SyncReport {
	var rep SyncReport
	panels, err := j.st.Panels(ctx)
	if err != nil {
		j.log.Warn("sync: panels", "err", err)
		return rep
	}
	for _, p := range panels {
		if !p.Enabled {
			continue
		}
		svcs, extra, err := j.onPanelNow(ctx, p.ID)
		if err != nil || (len(svcs) == 0 && !extra) {
			continue
		}
		drv, err := j.open(ctx, p)
		if err != nil {
			rep.Failed++
			continue
		}
		readAt := j.now()
		users, err := drv.ListUsers(ctx)
		if err != nil {
			j.log.Info("sync: panel did not answer", "panel", p.ID, "err", err)
			rep.Failed++
			continue
		}
		rep.Panels++
		byName := make(map[string]panel.User, len(users))
		for _, u := range users {
			byName[u.Username] = u
		}
		for _, v := range svcs {
			j.record(ctx, drv, v, byName, &rep)
		}
		if extra {
			j.legs.Observe(ctx, p.ID, byName, readAt)
		}
	}
	return rep
}

// record takes what a panel reports about one service that lives only there.
func (j *Jobs) record(ctx context.Context, drv panel.Panel, v store.Service, users map[string]panel.User, rep *SyncReport) {
	rep.Services++
	u, ok := users[v.Username]
	if !ok {
		rep.Missing++ // never deleted on our side by a guess: an admin looks
		return
	}
	if j.restore(ctx, drv, v, u) {
		rep.Restored++
	}
	up := store.SyncUpdate{Used: u.UsedData, Status: mergeStatus(v.Status, u.Status), PanelVolume: u.DataLimit, PanelExpiresAt: u.ExpiresAt, OnlineAt: u.OnlineAt, SubURL: u.SubURL}
	if err := j.st.RecordSync(ctx, v.ID, up, j.now()); err != nil {
		j.log.Warn("sync: record", "service", v.ID, "err", err)
		return
	}
	rep.Updated++
}

// Remind warns customers whose end is near or whose volume is nearly used,
// once each until they renew. It returns how many warnings it sent.
func (j *Jobs) Remind(ctx context.Context) int {
	cfg := j.settings(ctx)
	now := j.now()
	due, err := j.st.ReminderDue(ctx, now, cfg.ReminderDays, cfg.ReminderPercent)
	if err != nil {
		j.log.Warn("remind: list", "err", err)
		return 0
	}
	sent := 0
	for _, v := range due {
		expiry := !v.RemindedExpiry && v.ExpiresAt != nil && v.ExpiresAt.After(now) &&
			!v.ExpiresAt.After(now.AddDate(0, 0, cfg.ReminderDays))
		volume := !v.RemindedVolume && v.VolumeBytes > 0 && v.UsedBytes*100 >= v.VolumeBytes*int64(cfg.ReminderPercent)
		if expiry {
			to := j.note.Speaking(ctx, v.UserID)
			j.note.Tell(to, v.UserID, serviceNote(to, "remind.expiry", v, now, v.ID))
			sent++
		}
		if volume {
			to := j.note.Speaking(ctx, v.UserID)
			j.note.Tell(to, v.UserID, serviceNote(to, "remind.volume", v, now, v.ID))
			sent++
		}
		if expiry || volume {
			if err := j.st.MarkReminded(ctx, v.ID, expiry, volume); err != nil {
				j.log.Warn("remind: mark", "service", v.ID, "err", err)
			}
		}
	}
	return sent
}

// Expire switches off the accounts whose time is over and tells the customer.
// An account the panel could not switch off now is tried again next time.
func (j *Jobs) Expire(ctx context.Context) int {
	cfg := j.settings(ctx)
	list, err := j.st.ExpiredServices(ctx, j.now())
	if err != nil {
		j.log.Warn("expire: list", "err", err)
		return 0
	}
	n := 0
	for _, v := range list {
		shared := j.legs.Multi(ctx, v.ID)
		if !shared && !j.onPanel(ctx, v, func(d panel.Panel) error { return d.DisableUser(ctx, v.Username) }) {
			continue
		}
		if err := j.st.ApplyServiceChange(ctx, v.ID, store.ServiceChange{Status: store.SvcExpired}); err != nil {
			j.log.Warn("expire: record", "service", v.ID, "err", err)
			continue
		}
		j.follow(ctx, v.ID, shared)
		if v.Status != store.SvcDisabled {
			to := j.note.Speaking(ctx, v.UserID)
			j.note.Tell(to, v.UserID, expiredNote(to, v, j.now(), cfg.GraceDays))
		}
		n++
	}
	return n
}

// Remove deletes the accounts whose grace period is over.
func (j *Jobs) Remove(ctx context.Context) int {
	cfg := j.settings(ctx)
	list, err := j.st.RemovableServices(ctx, j.now(), cfg.GraceDays)
	if err != nil {
		j.log.Warn("remove: list", "err", err)
		return 0
	}
	n := 0
	for _, v := range list {
		shared := j.legs.Multi(ctx, v.ID)
		if !shared && !j.onPanel(ctx, v, func(d panel.Panel) error { return d.DeleteUser(ctx, v.Username) }) {
			continue
		}
		if err := j.st.ApplyServiceChange(ctx, v.ID, store.ServiceChange{Status: store.SvcRemoved}); err != nil {
			j.log.Warn("remove: record", "service", v.ID, "err", err)
			continue
		}
		j.follow(ctx, v.ID, shared)
		to := j.note.Speaking(ctx, v.UserID)
		j.note.Tell(to, v.UserID, serviceNote(to, "notice.removed", v, j.now(), 0))
		n++
	}
	return n
}

// onPanel runs f on the service's panel; an account already gone from the
// panel counts as done. False means try again later.
func (j *Jobs) onPanel(ctx context.Context, v store.Service, f func(panel.Panel) error) bool {
	p, err := j.st.Panel(ctx, v.PanelID)
	if err != nil {
		j.log.Warn("jobs: panel of a service", "service", v.ID, "err", err)
		return false
	}
	drv, err := j.open(ctx, p)
	if err != nil {
		return false
	}
	if err := f(drv); err != nil && !errors.Is(err, panel.ErrNotFound) {
		j.log.Info("jobs: panel refused", "service", v.ID, "panel", p.ID, "err", err)
		return false
	}
	return true
}

// Tick runs the whole round: usage first (so reminders see fresh numbers),
// then warnings, switch-offs and removals.
func (j *Jobs) Tick(ctx context.Context) {
	j.Sync(ctx)
	j.legs.Sweep(ctx)
	j.Remind(ctx)
	j.Expire(ctx)
	j.Remove(ctx)
	j.ExpireHeldOrders(ctx)
	j.ReleaseStaleTrials(ctx)
}

// serviceNote is a notice about one service; renew, when set, puts the «تمدید»
// button of that service under it.
func serviceNote(ctx context.Context, key string, v store.Service, now time.Time, renew int64) botcopy.Note {
	values := botcopy.ServiceValues(ctx, v, now)
	values["percent"] = botcopy.Percent(ctx, v.UsedBytes*100/max(v.VolumeBytes, 1))
	return botcopy.Note{Key: key, Values: values, Renew: renew}
}

// expiredNote says a service was switched off and what can still be done.
func expiredNote(ctx context.Context, v store.Service, now time.Time, graceDays int) botcopy.Note {
	switch {
	case v.Trial:
		return serviceNote(ctx, "notice.trial_over", v, now, 0)
	case graceDays > 0:
		note := serviceNote(ctx, "notice.expired_grace", v, now, 0)
		note.Values["grace"] = texts.Days(ctx, graceDays)
		return note
	}
	return serviceNote(ctx, "notice.expired", v, now, 0)
}
