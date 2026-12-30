package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/mrjvadi/products/promo/internal/banner"
)

// Plan is one running campaign with what planning needs to know about it.
type Plan struct {
	Campaign banner.Campaign
	Banners  map[int32]banner.Banner
	Chats    []ChatPlan // the channels it reaches now
}

// ChatPlan is a channel a campaign reaches and what is already planned there.
type ChatPlan struct {
	Chat  int64
	State banner.ChannelState
}

// NewReservation is one planned send with its steps.
type NewReservation struct {
	Campaign int32
	Banner   int32
	Chat     int64
	At       time.Time
	End      time.Time
	Next     time.Time
	Jobs     []NewJob
}

// OpenReservation is a send that is planned or on display.
type OpenReservation struct {
	ID            int64
	Campaign      int32
	Banner        int32
	Chat          int64
	At, End       time.Time
	Live          bool // false: planned, not posted yet
	CampaignState string
}

// PlanStore is what the planner reads and writes; *store.Store implements it.
type PlanStore interface {
	// ReminderLead is how long before a send the admins are reminded; 0 = never.
	ReminderLead(ctx context.Context) (time.Duration, error)
	// EndExpiredCampaigns ends the campaigns whose end date has passed.
	EndExpiredCampaigns(ctx context.Context, now time.Time) ([]int32, error)
	// RunningPlans lists the campaigns in the running state.
	RunningPlans(ctx context.Context) ([]Plan, error)
	// Reserve adds a send and its jobs in one transaction. false: the send
	// was already there and nothing was added.
	Reserve(ctx context.Context, r NewReservation) (bool, error)
	OpenReservations(ctx context.Context) ([]OpenReservation, error)
	// CancelReservations cancels planned sends and their pending jobs.
	CancelReservations(ctx context.Context, ids []int64) error
	// CutReservations closes live sends at now: their messages are deleted.
	CutReservations(ctx context.Context, ids []int64, now time.Time) error
}

// lookahead is how far past the reminder lead the planner already has sends.
const lookahead = 5 * time.Minute

// Planner fills the queue ahead of time and keeps it true when a campaign is
// edited, paused or ended. Running it twice in a row plans nothing twice.
type Planner struct {
	st PlanStore
	// Refused tells which campaigns were turned away and why.
	Refused *Refusals
	rnd     func(n int) int
	now     func() time.Time
	log     *slog.Logger
}

// NewPlanner builds a planner. rnd is the source of randomness for the random
// order (a seeded one in tests); now and log may be nil.
func NewPlanner(st PlanStore, rnd func(n int) int, now func() time.Time, log *slog.Logger) *Planner {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	return &Planner{st: st, Refused: &Refusals{}, rnd: rnd, now: now, log: log}
}

// Tick makes one pass: reconcile what exists, then plan what is missing.
func (p *Planner) Tick(ctx context.Context) error {
	now := p.now()
	lead, err := p.st.ReminderLead(ctx)
	if err != nil {
		return fmt.Errorf("reading the reminder lead: %w", err)
	}
	if _, err := p.st.EndExpiredCampaigns(ctx, now); err != nil {
		return fmt.Errorf("ending campaigns past their date: %w", err)
	}
	if err := p.reconcile(ctx, now); err != nil {
		return err
	}
	plans, err := p.st.RunningPlans(ctx)
	if err != nil {
		return fmt.Errorf("listing running campaigns: %w", err)
	}
	plans, why := admit(plans)
	p.Refused.set(why)
	for _, pl := range plans {
		if err := p.plan(ctx, now, lead, pl); err != nil {
			p.log.Warn("planning a campaign", "campaign", pl.Campaign.ID, "err", err)
		}
	}
	return nil
}

func (p *Planner) plan(ctx context.Context, now time.Time, lead time.Duration, pl Plan) error {
	for _, ch := range pl.Chats {
		for _, s := range banner.NextSlots(pl.Campaign, pl.Banners, ch.State, now, lead+lookahead, p.rnd) {
			r := NewReservation{Campaign: pl.Campaign.ID, Banner: s.BannerID, Chat: ch.Chat, At: s.At, End: s.Cycle.End,
				Next: s.Cycle.Next, Jobs: StepsOf(pl.Campaign.ID, ch.Chat, s, lead)}
			if _, err := p.st.Reserve(ctx, r); err != nil {
				return fmt.Errorf("reserving a send in chat %d: %w", ch.Chat, err)
			}
		}
	}
	return nil
}

// StepsOf is the jobs of one planned send. The keys are made of the campaign,
// the channel and the slot, so the same slot planned twice is one set of jobs.
func StepsOf(campaign int32, chat int64, s banner.Slot, lead time.Duration) []NewJob {
	key := func(step string) string { return stepKey(campaign, chat, s.At, step) }
	js := []NewJob{{Kind: Send, Chat: chat, RunAt: s.At, Key: key("send")}}
	if lead > 0 {
		js = append(js, NewJob{Kind: Reminder, Chat: chat, RunAt: s.At.Add(-lead), Key: key("remind")})
	}
	steps := s.Cycle.Steps
	if s.Cycle.Repeat && len(steps) > 1 {
		// A repeat plans the next one when it has run, so a one-minute period
		// does not put a thousand jobs in the queue at once.
		steps = steps[:1]
	}
	for _, st := range steps {
		at := st.At.Add(time.Second)
		if s.Cycle.Repeat {
			at = banner.RepeatAt(s.At, chat, s.Cycle.Every, st.Index).Add(time.Second)
		}
		js = append(js, NewJob{Kind: Reply, Chat: chat, Arg: int64(st.Index), RunAt: at, Key: ReplyKey(campaign, chat, s.At, st.Index)})
	}
	return append(js, NewJob{Kind: EndCycle, Chat: chat, Arg: closeMode(s.Cycle), RunAt: s.Cycle.End, Key: key("end")})
}

func closeMode(cy banner.Cycle) int64 {
	switch {
	case cy.Cut:
		return CloseCut
	case cy.Delete:
		return CloseDel
	case cy.Repeat:
		return CloseReplies
	}
	return CloseOnly
}

func stepKey(campaign int32, chat int64, at time.Time, step string) string {
	return fmt.Sprintf("c%d:%d:%d:%s", campaign, chat, at.Unix(), step)
}

// ReplyKey is the key of reply (or repeat) number i of the send that starts at
// at. The poster adds the next repeat under the same key, so a repeat is
// planned once however often the step before it runs.
func ReplyKey(campaign int32, chat int64, at time.Time, i int) string {
	return stepKey(campaign, chat, at, fmt.Sprintf("reply%d", i))
}
