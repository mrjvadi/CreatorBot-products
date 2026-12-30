package sales

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Why a free trial is not given.
var (
	ErrTrialOff = errors.New("sales: there is no free trial")
	// ErrTrialFailed: the panel could not make it; the customer keeps the trial.
	ErrTrialFailed = errors.New("sales: the trial could not be made")
)

// KindTrial marks the Outcome of a trial for the Notifier; no order exists.
const KindTrial = "trial"

func trialTitle(ctx context.Context) string { return lang.T(ctx, "value.trial_title") }

// TrialOpen reports whether a free trial is switched on and the customer still
// has one to take.
func (s *Sales) TrialOpen(ctx context.Context, user int64) (bool, error) {
	cfg, err := s.settings(ctx)
	if err != nil || !cfg.Sales.Trial.Active() {
		return false, err
	}
	held, err := s.st.TrialsHeld(ctx, user)
	return held < cfg.Sales.Trial.PerUser, err
}

// trialPanels picks the location of a trial and the panels that can make it:
// the configured one, or else the first that can.
func (s *Sales) trialPanels(ctx context.Context, cfg settings.Trial) (int, []target, error) {
	locations := []int{cfg.LocationID}
	if cfg.LocationID == 0 {
		all, err := s.Locations(ctx)
		if err != nil {
			return 0, nil, err
		}
		locations = locations[:0]
		for _, l := range all {
			locations = append(locations, l.ID)
		}
	}
	for _, id := range locations {
		ok, err := s.ComposableAt(ctx, id)
		if err != nil {
			return 0, nil, err
		}
		if !ok {
			continue
		}
		cands, err := s.choose(ctx, want{location: id, automated: true}, 0)
		return id, cands, err
	}
	return 0, nil, ErrNoStock
}

// GiveTrial makes the customer's free trial and delivers it. One claim is
// taken first, so concurrent taps cannot give more than allowed, and is given
// back when no account could be made.
func (s *Sales) GiveTrial(ctx context.Context, user int64) (Outcome, error) {
	cfg, err := s.settings(ctx)
	if err != nil {
		return Outcome{}, err
	}
	trial := cfg.Sales.Trial
	if !trial.Active() {
		return Outcome{}, ErrTrialOff
	}
	location, cands, err := s.trialPanels(ctx, trial)
	if err != nil {
		return Outcome{}, err
	}
	cur, err := s.PrimaryCurrency(ctx)
	if err != nil {
		return Outcome{}, err
	}
	claim, err := s.st.ClaimTrial(ctx, user, trial.PerUser)
	if err != nil {
		return Outcome{}, err
	}
	expires := s.now().Add(time.Duration(trial.Hours) * time.Hour)
	req := panel.CreateRequest{Username: "test_" + s.rnd(8) + "_" + strconv.FormatInt(claim%1000000, 10),
		DataLimit: int64(trial.MB) << 20, ExpiresAt: expires}
	out, err := s.makeTrial(ctx, claim, user, location, cands, req, cur)
	if err != nil {
		if rerr := s.st.ReleaseTrial(context.WithoutCancel(ctx), claim); rerr != nil {
			s.log.Error("trial claim not given back", "claim", claim, "err", rerr)
		}
		return Outcome{}, err
	}
	s.note.Delivered(ctx, out)
	return out, nil
}

func (s *Sales) makeTrial(ctx context.Context, claim, user int64, location int, cands []target,
	req panel.CreateRequest, currency string) (Outcome, error) {
	lastErr := ErrNoStock // when there is no panel to try
	for _, t := range cands {
		p := t.Panel
		req.Inbounds = t.refs()
		if err := s.st.NoteTrialAccount(ctx, claim, p.ID, req.Username); err != nil {
			return Outcome{}, err
		}
		acct, err := s.createOn(ctx, p, req)
		if err != nil {
			lastErr = err
			s.log.Warn("create trial failed", "panel", p.ID, "class", failClass(err))
			_ = s.discard(ctx, p, req.Username, err)
			continue
		}
		v, err := s.st.RecordTrialService(ctx, claim, store.NewService{UserID: user, ProductTitle: trialTitle(s.note.Speaking(ctx, user)), Currency: currency,
			PanelID: p.ID, ConfigIDs: t.ids(), LocationID: location, Username: req.Username, Status: store.SvcActive,
			VolumeBytes: req.DataLimit, ExpiresAt: &req.ExpiresAt, SubURL: acct.SubURL})
		if err != nil {
			s.drop(ctx, p, req.Username)
			return Outcome{}, err
		}
		return Outcome{Order: store.Order{Kind: KindTrial, UserID: user}, Service: v, Links: acct.Links, SubURL: acct.SubURL, Changed: true}, nil
	}
	return Outcome{}, fmt.Errorf("%w: %w", ErrTrialFailed, lastErr)
}

// drop removes an account that must not stay. Best effort: a trial account is
// small and ends by itself.
func (s *Sales) drop(ctx context.Context, p store.Panel, username string) {
	drv, err := s.open(context.WithoutCancel(ctx), p)
	if err == nil {
		err = drv.DeleteUser(context.WithoutCancel(ctx), username)
	}
	if err != nil {
		s.log.Warn("trial account not removed", "panel", p.ID, "class", failClass(err))
	}
}
