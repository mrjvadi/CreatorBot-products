package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// TrialGraceDays is how long after its end a free trial is removed.
const TrialGraceDays = 1

// Service states (the column's CHECK lists the same words).
const (
	SvcActive   = "active"
	SvcDisabled = "disabled"
	SvcExpired  = "expired"
	SvcLimited  = "limited"
	SvcOnHold   = "on_hold"
	SvcRemoved  = "removed"
)

// Service is what a customer bought: the product frozen at the sale and the
// account on a panel. VolumeBytes 0 is unlimited; ExpiresAt nil is never.
type Service struct {
	ID             int64
	UserID         int64
	ProductID      int
	ProductTitle   string
	PriceMinor     int64
	Currency       string
	PanelID        int
	LocationID     int
	LocationLabel  string
	Username       string // the account name on the panel
	Status         string
	VolumeBytes    int64
	UsedBytes      int64
	ExpiresAt      *time.Time
	SubURL         string
	SyncedAt       *time.Time
	CreatedAt      time.Time
	OrderID        int64
	RemindedExpiry bool
	RemindedVolume bool
	UserName       string
	Note           string
	OnlineAt       *time.Time // the panel's last-activity time; nil = never seen or not reported
	DeviceLimit    *int
	SubRevokedAt   *time.Time
	Trial          bool // a free trial: never renewed or extended
	CustomGB       int  // the plan the customer composed; 0 for a product
	CustomDays     int
}

// ShownStatus is the state display lines tell about v at now: the jobs may
// not have marked a finished service yet, so its dates and volume count too.
// Every surface that shows a display line uses this one state (LAW-BOT-VPN-09).
func (v Service) ShownStatus(now time.Time) string {
	switch {
	case v.Status != "" && v.Status != SvcActive:
		return v.Status
	case v.ExpiresAt != nil && !v.ExpiresAt.After(now):
		return SvcExpired
	case v.VolumeBytes > 0 && v.UsedBytes >= v.VolumeBytes:
		return SvcLimited
	}
	return SvcActive
}

const serviceCols = `s.id, s.user_id, coalesce(s.product_id, 0), s.product_title, s.price_minor, s.currency, s.panel_id,
	coalesce(s.location_id, 0), coalesce((select l.label from locations l where l.instance_id = s.instance_id and l.id = s.location_id), ''),
	s.remote_username, s.status, s.volume_bytes, s.used_bytes, s.expires_at, s.sub_url, s.synced_at, s.created_at,
	coalesce(s.order_id, 0), s.reminded_expiry, s.reminded_volume,
	coalesce((select u.tg_username from users u where u.instance_id = s.instance_id and u.telegram_id = s.user_id), ''),
	s.note, s.online_at, s.device_limit, s.sub_revoked_at, s.is_trial, coalesce(s.custom_gb, 0), coalesce(s.custom_days, 0)`

func scanService(r pgx.Row) (Service, error) {
	var v Service
	err := r.Scan(&v.ID, &v.UserID, &v.ProductID, &v.ProductTitle, &v.PriceMinor, &v.Currency, &v.PanelID, &v.LocationID,
		&v.LocationLabel, &v.Username, &v.Status, &v.VolumeBytes, &v.UsedBytes, &v.ExpiresAt, &v.SubURL, &v.SyncedAt,
		&v.CreatedAt, &v.OrderID, &v.RemindedExpiry, &v.RemindedVolume, &v.UserName, &v.Note, &v.OnlineAt, &v.DeviceLimit, &v.SubRevokedAt,
		&v.Trial, &v.CustomGB, &v.CustomDays)
	return v, err
}

// NewService is a sale that has an account on a panel.
type NewService struct {
	UserID       int64
	ProductID    int
	ProductTitle string
	PriceMinor   int64
	Currency     string
	PanelID      int
	LocationID   int
	Username     string
	Status       string
	VolumeBytes  int64
	ExpiresAt    *time.Time
	SubURL       string
	OrderID      int64
	Note         string
	OnlineAt     *time.Time
	Trial        bool
	CustomGB     int
	CustomDays   int
	// ConfigIDs are the configs the account was made in.
	ConfigIDs []int
}

// linkConfigs records a service's configs. One deleted meanwhile is skipped: a
// sale that already has its account must not fail over it.
const linkConfigsSQL = `insert into service_configs (service_id, config_id)
	select $1, id from configs where id = any($2) on conflict do nothing`

const insertServiceSQL = `
	insert into services (user_id, product_id, product_title, price_minor, currency, panel_id, location_id,
		remote_username, status, volume_bytes, expires_at, sub_url, order_id, note, online_at, is_trial, custom_gb, custom_days)
	values ($1, nullif($2, 0), $3, $4, $5, $6, nullif($7, 0), $8, $9, $10, $11, $12, nullif($13, 0::bigint), $14, $15,
		$16, nullif($17, 0), nullif($18, 0))
	on conflict (instance_id, order_id) where order_id is not null do nothing
	returning id`

func (in NewService) args() []any {
	return []any{in.UserID, in.ProductID, in.ProductTitle, in.PriceMinor, in.Currency, in.PanelID, in.LocationID,
		in.Username, in.Status, in.VolumeBytes, in.ExpiresAt, in.SubURL, in.OrderID, in.Note, in.OnlineAt,
		in.Trial, in.CustomGB, in.CustomDays}
}

// CreateService records the account of an order. One order has at most one
// service (V2): a second call for the same order returns the first one and
// created is false.
func (s *Store) CreateService(ctx context.Context, in NewService) (v Service, created bool, err error) {
	var id int64
	err = s.inTx(ctx, "create service", func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, insertServiceSQL, in.args()...).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // the order already has its service
		}
		if err != nil {
			return err
		}
		created = true
		_, err = tx.Exec(ctx, linkConfigsSQL, id, in.ConfigIDs)
		return err
	})
	switch {
	case err != nil:
		return Service{}, false, err
	case created:
		v, err = s.Service(ctx, id)
		return v, true, err
	}
	v, err = s.ServiceByOrder(ctx, in.OrderID)
	return v, false, err
}

// Service reads one service or ErrNotFound.
func (s *Store) Service(ctx context.Context, id int64) (Service, error) {
	v, err := scanService(s.pool.QueryRow(ctx, `select `+serviceCols+` from services s where s.id = $1`, id))
	return v, wrap("service", err)
}

// ServiceByRemote finds a service by its panel and account name, or ErrNotFound.
func (s *Store) ServiceByRemote(ctx context.Context, panelID int, username string) (Service, error) {
	v, err := scanService(s.pool.QueryRow(ctx, `select `+serviceCols+` from services s where s.panel_id = $1 and s.remote_username = $2`, panelID, username))
	return v, wrap("service by remote", err)
}

// ServiceByOrder returns the service an order made, or ErrNotFound.
func (s *Store) ServiceByOrder(ctx context.Context, orderID int64) (Service, error) {
	v, err := scanService(s.pool.QueryRow(ctx, `select `+serviceCols+` from services s where s.order_id = $1`, orderID))
	return v, wrap("service by order", err)
}

// ServiceFilter narrows Services; zero values mean any. Removed services are
// left out unless asked for by Status.
type ServiceFilter struct {
	User    int64
	Status  string
	PanelID int
	Before  int64
	Limit   int
}

// Services lists newest first.
func (s *Store) Services(ctx context.Context, f ServiceFilter) ([]Service, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 50
	}
	return s.queryServices(ctx, "services", `select `+serviceCols+` from services s
		where ($1::bigint = 0 or s.user_id = $1) and (($2 = '' and s.status <> 'removed') or s.status = $2) and ($3::bigint = 0 or s.panel_id = $3)
		  and ($4::bigint = 0 or s.id < $4) order by s.id desc limit $5`, f.User, f.Status, f.PanelID, f.Before, f.Limit)
}

func (s *Store) queryServices(ctx context.Context, op, q string, args ...any) ([]Service, error) {
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, wrap(op, err)
	}
	defer rows.Close()
	out := []Service{}
	for rows.Next() {
		v, err := scanService(rows)
		if err != nil {
			return nil, wrap(op, err)
		}
		out = append(out, v)
	}
	return out, wrap(op, rows.Err())
}

// ServiceChange is what a purchase or a job changes; a nil field is left
// alone. ExpiresAt points to a zero time for "never".
type ServiceChange struct {
	VolumeBytes    *int64
	UsedBytes      *int64
	ExpiresAt      *time.Time
	Status         string
	PanelID        int
	LocationID     int
	Username       string
	SubURL         string
	ResetReminders bool
	// ConfigIDs replace the service's configs when it moves (PanelID set).
	ConfigIDs []int
}

const applyChangeSQL = `update services set
	volume_bytes = coalesce($2, volume_bytes), used_bytes = coalesce($3, used_bytes),
	expires_at = case when $4::boolean then nullif($5::timestamptz, '0001-01-01'::timestamptz) else expires_at end,
	status = coalesce(nullif($6, ''), status),
	panel_id = coalesce(nullif($7::int, 0), panel_id), location_id = coalesce(nullif($8::int, 0), location_id),
	remote_username = coalesce(nullif($9, ''), remote_username), sub_url = coalesce(nullif($10, ''), sub_url),
	reminded_expiry = case when $11 then false else reminded_expiry end,
	reminded_volume = case when $11 then false else reminded_volume end,
	removed_at = case when coalesce(nullif($6, ''), status) = 'removed' then coalesce(removed_at, now()) else null end,
	sub_id = case when coalesce(nullif($6, ''), status) = 'removed' then null else sub_id end
	where id = $1`

func applyChange(ctx context.Context, tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, id int64, ch ServiceChange) error {
	var exp time.Time
	if ch.ExpiresAt != nil {
		exp = *ch.ExpiresAt
	}
	tag, err := tx.Exec(ctx, applyChangeSQL, id, ch.VolumeBytes, ch.UsedBytes, ch.ExpiresAt != nil, exp, ch.Status,
		ch.PanelID, ch.LocationID, ch.Username, ch.SubURL, ch.ResetReminders)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	// A renewal or a reset starts every account's period again, with the money.
	if err == nil && ch.UsedBytes != nil && *ch.UsedBytes == 0 {
		_, err = tx.Exec(ctx, `update service_accounts set counted = 0, reset_due = made where service_id = $1`, id)
	}
	if err != nil || ch.PanelID == 0 {
		return err
	}
	if _, err := tx.Exec(ctx, `delete from service_configs where service_id = $1`, id); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, linkConfigsSQL, id, ch.ConfigIDs)
	return err
}

// ApplyServiceChange changes a service (an admin's action or a job).
func (s *Store) ApplyServiceChange(ctx context.Context, id int64, ch ServiceChange) error {
	return s.inTx(ctx, "change service", func(tx pgx.Tx) error { return applyChange(ctx, tx, id, ch) })
}

// FulfillOrder applies a paid order's change to its service and marks the
// order fulfilled, in one transaction: a retry after it finds the order
// fulfilled and changes nothing (changed false), so a renewal is never applied
// twice. The order must be paid.
func (s *Store) FulfillOrder(ctx context.Context, orderID, serviceID int64, ch ServiceChange) (changed bool, err error) {
	err = s.inTx(ctx, "fulfill order", func(tx pgx.Tx) error {
		o, err := scanOrder(tx.QueryRow(ctx, `select `+orderCols+` from orders o where o.id = $1 for update of o`, orderID))
		if err != nil {
			return err
		}
		switch o.Status {
		case OrderFulfilled:
			return nil
		case OrderPaid:
		default:
			return fmt.Errorf("%w: the order is %s", ErrConflict, o.Status)
		}
		if err := applyChange(ctx, tx, serviceID, ch); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `update orders set status = 'fulfilled', service_id = $2, updated_at = now() where id = $1`, orderID, serviceID); err != nil {
			return err
		}
		changed = true
		return s.rewardReferral(ctx, tx, orderID)
	})
	return changed, err
}

// MarkFulfilled closes a paid order whose service already exists (a buy that
// crashed between creating the service and closing the order).
func (s *Store) MarkFulfilled(ctx context.Context, orderID, serviceID int64) error {
	return s.inTx(ctx, "mark fulfilled", func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `update orders set status = 'fulfilled', service_id = $2, updated_at = now()
			where id = $1 and status in ('paid', 'fulfilled')`, orderID, serviceID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return s.rewardReferral(ctx, tx, orderID) // once per order, whatever is replayed
	})
}

// SyncUpdate is what the usage sync learned from the panel. The panel's limit
// and expiry can only RAISE ours (V6): a panel that reports less than the
// customer paid for never shrinks it.
type SyncUpdate struct {
	Used            int64
	Status          string
	PanelVolume     int64 // 0 = unlimited or unknown: ignored
	PanelExpiresAt  time.Time
	ReraiseReminder bool
	OnlineAt        time.Time // zero: the panel did not say; the stored value stays
	SubURL          string    // fills an empty stored link only
}

// RecordSync stores the usage and state of a service; see SyncUpdate.
func (s *Store) RecordSync(ctx context.Context, id int64, u SyncUpdate, now time.Time) error {
	tag, err := s.pool.Exec(ctx, `update services set used_bytes = $2, status = $3,
		volume_bytes = case when volume_bytes > 0 and $4::bigint > volume_bytes then $4 else volume_bytes end,
		expires_at = case when expires_at is not null and $5::timestamptz > expires_at then $5
		                  when expires_at is null and status = 'on_hold' and $5::timestamptz is not null then $5
		                  else expires_at end,
		synced_at = $6, online_at = coalesce($7, online_at),
		-- a missing link is filled once the panel gives one; a stored link is never replaced
		sub_url = case when sub_url = '' and length($8::text) <= 1024 then $8 else sub_url end
		where id = $1 and status <> 'removed'`, id, u.Used, u.Status, u.PanelVolume, nonZeroTime(u.PanelExpiresAt), now, nonZeroTime(u.OnlineAt), u.SubURL)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return wrap("record sync", err)
}

func nonZeroTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// ServicesOnPanel lists the live services of one panel, for the usage sync.
func (s *Store) ServicesOnPanel(ctx context.Context, panelID int) ([]Service, error) {
	return s.queryServices(ctx, "services on panel", `select `+serviceCols+` from services s
		where s.panel_id = $1 and s.status <> 'removed' order by s.id`, panelID)
}

// ReminderDue lists the services to warn: the end is within days, or usage
// reached percent of the volume; each warning is sent once (until a renewal).
func (s *Store) ReminderDue(ctx context.Context, now time.Time, days, percent int) ([]Service, error) {
	return s.queryServices(ctx, "reminders", `select `+serviceCols+` from services s
		where s.status in ('active', 'limited') and not s.is_trial and (
		   (not s.reminded_expiry and s.expires_at is not null and s.expires_at > $1 and s.expires_at <= $1 + make_interval(days => $2))
		or (not s.reminded_volume and s.volume_bytes > 0 and s.used_bytes * 100 >= s.volume_bytes * $3::bigint))
		order by s.id limit 500`, now, days, percent)
}

// MarkReminded remembers which warning was sent.
func (s *Store) MarkReminded(ctx context.Context, id int64, expiry, volume bool) error {
	_, err := s.pool.Exec(ctx, `update services set reminded_expiry = reminded_expiry or $2, reminded_volume = reminded_volume or $3 where id = $1`, id, expiry, volume)
	return wrap("mark reminded", err)
}

// ExpiredServices lists services whose time is over and that are still on.
func (s *Store) ExpiredServices(ctx context.Context, now time.Time) ([]Service, error) {
	return s.queryServices(ctx, "expired", `select `+serviceCols+` from services s
		where s.status in ('active', 'limited', 'on_hold', 'disabled') and s.expires_at is not null and s.expires_at <= $1
		order by s.id limit 500`, now)
}

// RemovableServices lists expired services whose grace period is over.
func (s *Store) RemovableServices(ctx context.Context, now time.Time, graceDays int) ([]Service, error) {
	return s.queryServices(ctx, "removable", `select `+serviceCols+` from services s
		where s.status = 'expired' and s.expires_at is not null
		  and s.expires_at + make_interval(days => case when s.is_trial then $3::int else $2::int end) <= $1
		order by s.id limit 500`, now, graceDays, TrialGraceDays)
}

// ServiceStats counts live services by state.
func (s *Store) ServiceStats(ctx context.Context) (map[string]int, error) {
	rows, err := s.pool.Query(ctx, `select status, count(*) from services group by status`)
	if err != nil {
		return nil, wrap("service stats", err)
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			return nil, wrap("service stats", err)
		}
		out[st] = n
	}
	return out, wrap("service stats", rows.Err())
}

// PanelLoad is the number of live services per panel: new sales go to the
// least loaded healthy panel of a location.
func (s *Store) PanelLoad(ctx context.Context) (map[int]int, error) {
	rows, err := s.pool.Query(ctx, `select panel_id, count(*) from services where status <> 'removed' group by panel_id`)
	if err != nil {
		return nil, wrap("panel load", err)
	}
	defer rows.Close()
	out := map[int]int{}
	for rows.Next() {
		var id, n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, wrap("panel load", err)
		}
		out[id] = n
	}
	return out, wrap("panel load", rows.Err())
}
