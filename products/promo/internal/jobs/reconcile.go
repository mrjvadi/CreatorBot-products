package jobs

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/mrjvadi/products/kit/schedule"
)

// reconcile makes what is planned agree with what the campaigns say now. A
// send that is no longer wanted is cancelled; a banner on display whose
// campaign ended, or whose window was closed by an edit, is cut at once.
func (p *Planner) reconcile(ctx context.Context, now time.Time) error {
	open, err := p.st.OpenReservations(ctx)
	if err != nil {
		return fmt.Errorf("listing open sends: %w", err)
	}
	if len(open) == 0 {
		return nil
	}
	plans, err := p.st.RunningPlans(ctx)
	if err != nil {
		return fmt.Errorf("listing running campaigns: %w", err)
	}
	byID := map[int32]Plan{}
	for _, pl := range plans {
		byID[pl.Campaign.ID] = pl
	}
	var cancel, cut []int64
	for _, r := range open {
		switch verdict(r, byID, now) {
		case cancelIt:
			cancel = append(cancel, r.ID)
		case cutIt:
			cut = append(cut, r.ID)
		}
	}
	if err := p.st.CancelReservations(ctx, cancel); err != nil {
		return fmt.Errorf("cancelling sends: %w", err)
	}
	return p.st.CutReservations(ctx, cut, now)
}

// stillWanted reports whether a send that has not happened yet still fits its
// campaign: the channel is reached, the banner belongs to it, and the moment is
// inside the windows and before the end date.
func stillWanted(pl Plan, r OpenReservation) bool {
	reached := slices.ContainsFunc(pl.Chats, func(c ChatPlan) bool { return c.Chat == r.Chat })
	_, has := pl.Banners[r.Banner]
	inList := slices.Contains(pl.Campaign.BannerIDs, r.Banner)
	open := schedule.Active(pl.Campaign.Windows, 0, 0, r.At)
	before := pl.Campaign.EndAt.IsZero() || r.At.Before(pl.Campaign.EndAt)
	return reached && has && inList && open && before
}

type fate int

const (
	keepIt fate = iota
	cancelIt
	cutIt
)

// verdict decides what happens to an open send: a banner on display is cut
// when its campaign ended or its window was closed by an edit; a send that has
// not happened is cancelled when it no longer fits a running campaign.
func verdict(r OpenReservation, byID map[int32]Plan, now time.Time) fate {
	pl, running := byID[r.Campaign]
	switch {
	case r.Live && r.CampaignState == "ended":
		return cutIt
	case r.Live && running && r.End.After(now) && !schedule.Active(pl.Campaign.Windows, 0, 0, now):
		return cutIt
	case !r.Live && (!running || !stillWanted(pl, r)):
		return cancelIt
	}
	return keepIt
}
