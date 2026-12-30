package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/promo/internal/banner"
)

// Campaign is a campaign as stored: its timing, which banners it shows (in
// order) and where.
type Campaign struct {
	banner.Campaign
	Name        string
	State       banner.State
	EndedReason banner.EndReason
	Version     int64
	Tags        []int32
	Chats       []int64
	CreatedBy   int64
	CreatedAt   time.Time
	UpdatedAt   time.Time
	StartAt     time.Time // zero: at once
	MaxSends    int       // 0: no limit
	// CountReached says it ended because its sends were all made.
	CountReached bool
}

const campaignCols = `id, name, windows, interval_minutes, order_mode, rotation_minutes, delete_after_minutes, end_at,
	min_member_count, state, ended_reason, version, created_by, created_at, updated_at, start_at, max_sends, count_reached`

func scanCampaign(r pgx.Row) (Campaign, error) {
	var c Campaign
	var interval, rotation, del int
	var end, start *time.Time
	var order, state, reason string
	err := r.Scan(&c.ID, &c.Name, &jsonOf{&c.Windows}, &interval, &order, &rotation, &del, &end, &c.MinMembers, &state, &reason,
		&c.Version, &c.CreatedBy, &c.CreatedAt, &c.UpdatedAt, &start, &c.MaxSends, &c.CountReached)
	c.Interval, c.Rotation, c.DeleteAfter = time.Duration(interval)*time.Minute, time.Duration(rotation)*time.Minute, time.Duration(del)*time.Minute
	c.Order, c.State, c.EndedReason = banner.Order(order), banner.State(state), banner.EndReason(reason)
	if end != nil {
		c.EndAt = *end
	}
	if start != nil {
		c.StartAt = *start
	}
	return c, err
}

// loadLists fills the banner order and the targets of the given campaigns.
func loadLists(ctx context.Context, q queryer, cs []Campaign) error {
	idx := map[int32]*Campaign{}
	ids := make([]int32, len(cs))
	for i := range cs {
		idx[cs[i].ID], ids[i] = &cs[i], cs[i].ID
		cs[i].Tags, cs[i].Chats, cs[i].BannerIDs = []int32{}, []int64{}, []int32{}
	}
	rows, err := q.Query(ctx, `select campaign_id, banner_id from campaign_banners where campaign_id = any($1) order by campaign_id, position`, ids)
	if err != nil {
		return wrap("campaign banners", err)
	}
	for rows.Next() {
		var cid, bid int32
		if err := rows.Scan(&cid, &bid); err != nil {
			rows.Close()
			return wrap("campaign banners", err)
		}
		idx[cid].BannerIDs = append(idx[cid].BannerIDs, bid)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return wrap("campaign banners", err)
	}
	rows, err = q.Query(ctx, `select campaign_id, coalesce(tag_id, 0), coalesce(chat_id, 0) from campaign_targets where campaign_id = any($1) order by 1, 2, 3`, ids)
	if err != nil {
		return wrap("campaign targets", err)
	}
	defer rows.Close()
	for rows.Next() {
		var cid, tag int32
		var chat int64
		if err := rows.Scan(&cid, &tag, &chat); err != nil {
			return wrap("campaign targets", err)
		}
		if tag != 0 {
			idx[cid].Tags = append(idx[cid].Tags, tag)
		} else {
			idx[cid].Chats = append(idx[cid].Chats, chat)
		}
	}
	return wrap("campaign targets", rows.Err())
}

// Campaign returns one campaign or ErrNotFound.
func (s *Store) Campaign(ctx context.Context, id int32) (Campaign, error) {
	c, err := scanCampaign(s.pool.QueryRow(ctx, `select `+campaignCols+` from campaigns where id = $1 and archived_at is null`, id))
	if err != nil {
		return Campaign{}, wrap("campaign", err)
	}
	cs := []Campaign{c}
	err = loadLists(ctx, s.pool, cs)
	return cs[0], err
}

// Campaigns lists them, newest first.
func (s *Store) Campaigns(ctx context.Context, states ...banner.State) ([]Campaign, error) {
	rows, err := s.pool.Query(ctx, `select `+campaignCols+` from campaigns
		where archived_at is null and (cardinality($1::text[]) = 0 or state = any($1)) order by id desc`, statesText(states))
	if err != nil {
		return nil, wrap("campaigns", err)
	}
	defer rows.Close()
	out := []Campaign{}
	for rows.Next() {
		c, err := scanCampaign(rows)
		if err != nil {
			return nil, wrap("campaigns", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, wrap("campaigns", err)
	}
	rows.Close()
	if len(out) == 0 {
		return out, nil
	}
	return out, loadLists(ctx, s.pool, out)
}

func statesText(ss []banner.State) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = string(s)
	}
	return out
}

func saveLists(ctx context.Context, tx pgx.Tx, id int32, sp banner.CampaignSpec) error {
	for _, q := range []string{`delete from campaign_banners where campaign_id = $1`, `delete from campaign_targets where campaign_id = $1`} {
		if _, err := tx.Exec(ctx, q, id); err != nil {
			return wrap("save campaign lists", err)
		}
	}
	for i, b := range sp.Banners {
		if _, err := tx.Exec(ctx, `insert into campaign_banners (campaign_id, banner_id, position) values ($1,$2,$3)`, id, b, i); err != nil {
			return wrap("save campaign banners", err)
		}
	}
	for _, t := range sp.Tags {
		if _, err := tx.Exec(ctx, `insert into campaign_targets (campaign_id, kind, tag_id) values ($1,'tag',$2)`, id, t); err != nil {
			return wrap("save campaign targets", err)
		}
	}
	for _, c := range sp.Chats {
		if _, err := tx.Exec(ctx, `insert into campaign_targets (campaign_id, kind, chat_id) values ($1,'channel',$2)`, id, c); err != nil {
			return wrap("save campaign targets", err)
		}
	}
	return nil
}

func endAtArg(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

// CreateCampaign stores a draft campaign.
func (s *Store) CreateCampaign(ctx context.Context, spec banner.CampaignSpec, by int64) (Campaign, error) {
	spec, err := spec.Normalize()
	if err != nil {
		return Campaign{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Campaign{}, wrap("create campaign", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id int32
	if err := tx.QueryRow(ctx, `insert into campaigns (name, windows, interval_minutes, order_mode, rotation_minutes, delete_after_minutes,
		end_at, min_member_count, created_by, start_at, max_sends) values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) returning id`, spec.Name, jsonArg(spec.Windows),
		spec.IntervalMinutes, string(spec.Order), spec.RotationMinutes, spec.DeleteAfterMins, endAtArg(spec.EndAt), spec.MinMembers, by,
		endAtArg(spec.StartAt), spec.MaxSends).Scan(&id); err != nil {
		return Campaign{}, wrap("create campaign", err)
	}
	if err := saveLists(ctx, tx, id, spec); err != nil {
		return Campaign{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Campaign{}, wrap("create campaign", err)
	}
	return s.Campaign(ctx, id)
}

// cancelPlanned cancels the sends of a campaign that have not started, with
// their pending jobs, so the planner makes them again from what is stored.
func cancelPlanned(ctx context.Context, tx pgx.Tx, campaign int32) error {
	if _, err := tx.Exec(ctx, `update jobs set state = 'cancelled', updated_at = now() where state in ('pending', 'running')
		and reservation_id in (select id from reservations where campaign_id = $1 and state = 'planned')`, campaign); err != nil {
		return wrap("cancel planned jobs", err)
	}
	_, err := tx.Exec(ctx, `update reservations set state = 'cancelled', updated_at = now() where campaign_id = $1 and state = 'planned'`, campaign)
	return wrap("cancel planned sends", err)
}

// UpdateCampaign replaces a campaign's settings if it is still at version.
// ErrStale: someone saved it first; ErrEnded: it is over. What was planned
// from the old settings is cancelled and planned again.
func (s *Store) UpdateCampaign(ctx context.Context, id int32, version int64, spec banner.CampaignSpec) (Campaign, error) {
	spec, err := spec.Normalize()
	if err != nil {
		return Campaign{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Campaign{}, wrap("update campaign", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var cur int64
	var state string
	if err := tx.QueryRow(ctx, `select version, state from campaigns where id = $1 and archived_at is null for update`, id).Scan(&cur, &state); err != nil {
		return Campaign{}, wrap("campaign", err)
	}
	switch {
	case state == string(banner.Ended):
		return Campaign{}, ErrEnded
	case cur != version:
		return Campaign{}, ErrStale
	}
	if _, err := tx.Exec(ctx, `update campaigns set name=$2, windows=$3, interval_minutes=$4, order_mode=$5, rotation_minutes=$6,
		delete_after_minutes=$7, end_at=$8, min_member_count=$9, start_at=$10, max_sends=$11, version = version + 1, updated_at = now() where id = $1`,
		id, spec.Name, jsonArg(spec.Windows), spec.IntervalMinutes, string(spec.Order), spec.RotationMinutes, spec.DeleteAfterMins,
		endAtArg(spec.EndAt), spec.MinMembers, endAtArg(spec.StartAt), spec.MaxSends); err != nil {
		return Campaign{}, wrap("update campaign", err)
	}
	if err := saveLists(ctx, tx, id, spec); err != nil {
		return Campaign{}, err
	}
	if err := cancelPlanned(ctx, tx, id); err != nil {
		return Campaign{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Campaign{}, wrap("update campaign", err)
	}
	return s.Campaign(ctx, id)
}

// ChangeCampaignState applies an action if the campaign is still at version.
// Pausing or ending cancels what is planned; a banner already on display is
// left to finish when paused and cut by the planner when ended.
func (s *Store) ChangeCampaignState(ctx context.Context, id int32, version int64, act banner.Action) (Campaign, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Campaign{}, wrap("change campaign state", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var cur int64
	var state string
	if err := tx.QueryRow(ctx, `select version, state from campaigns where id = $1 and archived_at is null for update`, id).Scan(&cur, &state); err != nil {
		return Campaign{}, wrap("campaign", err)
	}
	if cur != version {
		return Campaign{}, ErrStale
	}
	next, reason, err := banner.Apply(banner.State(state), act)
	if err != nil {
		return Campaign{}, err
	}
	if _, err := tx.Exec(ctx, `update campaigns set state=$2, ended_reason=$3, version = version + 1, updated_at = now() where id = $1`,
		id, string(next), string(reason)); err != nil {
		return Campaign{}, wrap("change campaign state", err)
	}
	if next != banner.Running {
		if err := cancelPlanned(ctx, tx, id); err != nil {
			return Campaign{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Campaign{}, wrap("change campaign state", err)
	}
	return s.Campaign(ctx, id)
}
