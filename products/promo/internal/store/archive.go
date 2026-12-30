package store

import (
	"context"
	"time"
)

// Archived is something removed from the lists. Its report is still there.
type Archived struct {
	Kind string    `json:"kind"` // ad, campaign or banner
	ID   int32     `json:"id"`
	Name string    `json:"name"`
	At   time.Time `json:"at"`
}

// archiveMax bounds one listing; older entries are found by their report ID.
const archiveMax = 500

// Archive lists what was removed, newest first, also what the released binary
// deleted for good: that is known from the copies the database kept.
func (s *Store) Archive(ctx context.Context) ([]Archived, error) {
	rows, err := s.pool.Query(ctx, `select kind, id, name, at from (
		select 'ad' as kind, id, title as name, archived_at as at from ads where archived_at is not null
		union all select 'ad', ad_id, data ->> 'title', deleted_at from ad_history
		union all select 'campaign', id, name, archived_at from campaigns where archived_at is not null
		union all select 'campaign', campaign_id, max(campaign_name), max(coalesce(ended_at, scheduled_at)) from banner_posts p
			where not exists (select 1 from campaigns c where c.id = p.campaign_id) group by campaign_id
		union all select 'banner', id, name, archived_at from banners where archived_at is not null
		union all select 'banner', banner_id, max(banner_name), max(coalesce(ended_at, scheduled_at)) from banner_posts p
			where not exists (select 1 from banners b where b.id = p.banner_id) group by banner_id
		) x order by at desc limit $1`, archiveMax)
	if err != nil {
		return nil, wrap("archive", err)
	}
	defer rows.Close()
	out := []Archived{}
	for rows.Next() {
		var a Archived
		if err := rows.Scan(&a.Kind, &a.ID, &a.Name, &a.At); err != nil {
			return nil, wrap("archive", err)
		}
		out = append(out, a)
	}
	return out, wrap("archive", rows.Err())
}
