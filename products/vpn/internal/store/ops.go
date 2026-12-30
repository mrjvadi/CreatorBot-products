package store

import (
	"context"
	"time"
)

// ClaimShareAlert records an alert for a service unless one was raised within
// every; true means this caller raises it.
func (s *Store) ClaimShareAlert(ctx context.Context, serviceID int64, addresses int, now time.Time, every time.Duration) (bool, error) {
	tag, err := s.pool.Exec(ctx, `insert into share_alerts as a (service_id, addresses, alerted_at) values ($1, $2, $3)
		on conflict (instance_id, service_id) do update set addresses = $2, alerted_at = $3
		where a.alerted_at <= $3::timestamptz - make_interval(secs => $4)`, serviceID, addresses, now, every.Seconds())
	if err != nil {
		return false, wrap("claim share alert", err)
	}
	return tag.RowsAffected() == 1, nil
}

// ShareAlert is one recent alert.
type ShareAlert struct {
	ServiceID int64     `json:"service_id"`
	Account   string    `json:"account"`
	UserID    int64     `json:"user_id"`
	Addresses int       `json:"addresses"`
	At        time.Time `json:"at"`
}

// ShareAlerts lists the latest alert of each service since since, newest first.
func (s *Store) ShareAlerts(ctx context.Context, since time.Time) ([]ShareAlert, error) {
	rows, err := s.pool.Query(ctx, `select a.service_id, s.remote_username, s.user_id, a.addresses, a.alerted_at
		from share_alerts a join services s on s.instance_id = a.instance_id and s.id = a.service_id
		where a.alerted_at > $1 order by a.alerted_at desc limit 50`, since)
	if err != nil {
		return nil, wrap("share alerts", err)
	}
	defer rows.Close()
	out := []ShareAlert{}
	for rows.Next() {
		var a ShareAlert
		if err := rows.Scan(&a.ServiceID, &a.Account, &a.UserID, &a.Addresses, &a.At); err != nil {
			return nil, wrap("share alerts", err)
		}
		out = append(out, a)
	}
	return out, wrap("share alerts", rows.Err())
}

// Setup says which first steps of a shop are done, from what is stored.
type Setup struct {
	Panel    bool `json:"panel"`
	Location bool `json:"location"`
	Product  bool `json:"product"`
	Payment  bool `json:"payment"`
	Purchase bool `json:"purchase"`
}

// Done reports that nothing is left.
func (s Setup) Done() bool { return s.Panel && s.Location && s.Product && s.Payment && s.Purchase }

// Setup reads the checklist: an enabled panel that answers (manual stock needs
// a free config), a visible location with one of its configs, a visible product sold there, a
// way to pay, and one purchase that was delivered.
func (s *Store) Setup(ctx context.Context) (Setup, error) {
	var out Setup
	err := s.pool.QueryRow(ctx, `select
		exists (select 1 from panels p where p.enabled and (p.health = 'healthy' or (p.kind = 'manual'
			and exists (select 1 from stock_items i where i.panel_id = p.id and i.holder_username is null and i.retired_at is null)))),
		exists (select 1 from locations l join config_locations cl on cl.location_id = l.id join configs c on c.id = cl.config_id
			join panels p on p.id = c.panel_id where l.visible and p.enabled and c.enabled and c.missing_since is null),
		exists (select 1 from products pr join product_locations pl on pl.product_id = pr.id join locations l on l.id = pl.location_id
			where pr.visible and l.visible),
		exists (select 1 from settings where key in ('card_number', 'stars_rate') and value not in ('', '0')),
		exists (select 1 from orders where kind = 'buy' and status = 'fulfilled')`).
		Scan(&out.Panel, &out.Location, &out.Product, &out.Payment, &out.Purchase)
	return out, wrap("setup", err)
}
