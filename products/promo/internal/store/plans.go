package store

import (
	"context"
	"slices"
	"time"

	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/jobs"
	"github.com/mrjvadi/products/promo/internal/settings"
)

// ReminderLead is how long before a send the admins are reminded.
func (s *Store) ReminderLead(ctx context.Context) (time.Duration, error) {
	vals, err := s.Settings(ctx)
	if err != nil {
		return 0, err
	}
	return time.Duration(settings.Set(vals).ReminderMinutes()) * time.Minute, nil
}

// historyDepth is how many earlier sends per channel random order looks at.
const historyDepth = 50

// RunningPlans lists the running campaigns with the banners they show, the
// channels they reach and what is already planned in each.
func (s *Store) RunningPlans(ctx context.Context) ([]jobs.Plan, error) {
	cs, err := s.Campaigns(ctx, banner.Running)
	if err != nil || len(cs) == 0 {
		return nil, err
	}
	chans, err := s.Channels(ctx)
	if err != nil {
		return nil, err
	}
	tags, err := s.ChannelTags(ctx)
	if err != nil {
		return nil, err
	}
	infos := make([]banner.ChannelInfo, len(chans))
	for i, c := range chans {
		infos[i] = banner.ChannelInfo{ChatID: c.ChatID, OK: c.OK() && len(c.Missing()) == 0, Members: c.MemberCount, Tags: c.Tags}
	}
	slices.SortFunc(cs, func(a, b Campaign) int { return int(a.ID - b.ID) }) // older campaigns are planned first
	var out []jobs.Plan
	for _, c := range cs {
		pl, err := s.planOf(ctx, c, infos, nodes(tags))
		if err != nil {
			return nil, err
		}
		out = append(out, pl)
	}
	return out, nil
}

func (s *Store) planOf(ctx context.Context, c Campaign, infos []banner.ChannelInfo, tags []banner.TagNode) (jobs.Plan, error) {
	pl := jobs.Plan{Campaign: c.Campaign, Banners: map[int32]banner.Banner{}}
	for _, id := range c.BannerIDs {
		b, err := s.BannerContent(ctx, id)
		if err == nil {
			pl.Banners[id] = b
		} else if !isNotFound(err) {
			return pl, err
		}
	}
	states, err := s.chatStates(ctx, c.ID)
	if err != nil {
		return pl, err
	}
	for _, chat := range banner.Eligible(infos, tags, banner.Targets{Tags: c.Tags, Chats: c.Chats}, c.MinMembers) {
		pl.Chats = append(pl.Chats, jobs.ChatPlan{Chat: chat, State: states[chat]})
	}
	return pl, nil
}

// chatStates reads, per channel, where the next cycle of a campaign may start
// and which banners it showed lately.
func (s *Store) chatStates(ctx context.Context, campaign int32) (map[int64]banner.ChannelState, error) {
	rows, err := s.pool.Query(ctx, `select chat_id, banner_id, next_at from (
			select chat_id, banner_id, next_at, scheduled_at, id,
				row_number() over (partition by chat_id order by scheduled_at desc, id desc) as rn
			from reservations where campaign_id = $1 and state in ('planned', 'live', 'done', 'cut', 'failed')) h
		where rn <= $2 order by scheduled_at, id`, campaign, historyDepth)
	if err != nil {
		return nil, wrap("campaign history", err)
	}
	defer rows.Close()
	out := map[int64]banner.ChannelState{}
	for rows.Next() {
		var chat int64
		var bid int32
		var next time.Time
		if err := rows.Scan(&chat, &bid, &next); err != nil {
			return nil, wrap("campaign history", err)
		}
		st := out[chat]
		st.History = append(st.History, bid)
		if next.After(st.NextFree) {
			st.NextFree = next
		}
		out[chat] = st
	}
	return out, wrap("campaign history", rows.Err())
}

var _ jobs.PlanStore = (*Store)(nil)
