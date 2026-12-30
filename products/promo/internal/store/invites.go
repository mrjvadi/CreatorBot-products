package store

import (
	"context"

	"github.com/mrjvadi/products/promo/internal/ads"
)

// Invite is the named invite link made for one (ad, bot).
type Invite struct {
	Ad   int32
	Bot  string
	Name string
	URL  string
}

// Invites lists every invite made so far.
func (s *Store) Invites(ctx context.Context) ([]Invite, error) {
	rows, err := s.pool.Query(ctx, `select ad_id, bot, name, url from ad_invites order by ad_id, bot`)
	if err != nil {
		return nil, wrap("invites", err)
	}
	defer rows.Close()
	var out []Invite
	for rows.Next() {
		var i Invite
		if err := rows.Scan(&i.Ad, &i.Bot, &i.Name, &i.URL); err != nil {
			return nil, wrap("invites", err)
		}
		out = append(out, i)
	}
	return out, wrap("invites", rows.Err())
}

// InviteMap is the invites in the form the plan builder reads.
func (s *Store) InviteMap(ctx context.Context) (ads.Invites, error) {
	list, err := s.Invites(ctx)
	if err != nil {
		return nil, err
	}
	m := make(ads.Invites, len(list))
	for _, i := range list {
		m[ads.InviteKey{Ad: i.Ad, Bot: i.Bot}] = i.URL
	}
	return m, nil
}

// SaveInvite records the link for (ad, bot). The first one stays: a repeat
// changes nothing, so asking twice never leaves two links.
func (s *Store) SaveInvite(ctx context.Context, i Invite) error {
	_, err := s.pool.Exec(ctx, `insert into ad_invites (ad_id, bot, name, url) values ($1,$2,$3,$4) on conflict do nothing`,
		i.Ad, i.Bot, i.Name, i.URL)
	return wrap("save invite", err)
}
