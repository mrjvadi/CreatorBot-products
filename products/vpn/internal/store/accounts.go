package store

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// Applied is what a panel was last told about an account.
type Applied struct {
	On       bool     `json:"on"`
	Volume   int64    `json:"volume"` // the service's total the limit was made from
	Limit    int64    `json:"limit"`  // bytes, 0 = unlimited
	Expire   int64    `json:"expire"` // unix seconds, 0 = never
	Device   int      `json:"device"`
	Inbounds []string `json:"inbounds"`
}

// Account is a service's account on one panel.
type Account struct {
	ServiceID  int64
	PanelID    int
	Username   string
	Made       bool
	Tries      int
	Counted    int64 // bytes of this period
	LastRemote int64 // the panel's counter when last read
	ReadAt     *time.Time
	Applied    Applied
	ResetDue   bool
	RevokeDue  bool
	SubURL     string
	Links      []string // the panel's own lines, as last read
	LinksAt    *time.Time
	LastError  string
	NextTry    *time.Time
	WrittenAt  *time.Time // when the panel was last told something
}

const accountCols = `service_id, panel_id, username, made, tries, counted, last_remote, read_at, applied,
	reset_due, revoke_due, sub_url, links, links_at, last_error, next_try, written_at`

func scanAccount(r pgx.CollectableRow) (Account, error) {
	var a Account
	err := r.Scan(&a.ServiceID, &a.PanelID, &a.Username, &a.Made, &a.Tries, &a.Counted, &a.LastRemote, &a.ReadAt,
		&a.Applied, &a.ResetDue, &a.RevokeDue, &a.SubURL, &a.Links, &a.LinksAt, &a.LastError, &a.NextTry, &a.WrittenAt)
	return a, err
}

func (s *Store) queryAccounts(ctx context.Context, where string, arg any) ([]Account, error) {
	rows, err := s.pool.Query(ctx, `select `+accountCols+` from service_accounts where `+where+` order by service_id, panel_id`, arg)
	if err != nil {
		return nil, wrap("accounts", err)
	}
	out, err := pgx.CollectRows(rows, scanAccount)
	return out, wrap("accounts", err)
}

// Accounts are the accounts of a service; none for a service without a sub.
func (s *Store) Accounts(ctx context.Context, serviceID int64) ([]Account, error) {
	return s.queryAccounts(ctx, "service_id = $1", serviceID)
}

// AccountsOnPanel are the accounts made on a panel.
func (s *Store) AccountsOnPanel(ctx context.Context, panelID int) ([]Account, error) {
	return s.queryAccounts(ctx, "made and panel_id = $1", panelID)
}

// AddAccount records an account to be kept; one that exists stays as it is.
func (s *Store) AddAccount(ctx context.Context, a Account) error {
	if a.Links == nil {
		a.Links = []string{}
	}
	_, err := s.pool.Exec(ctx, `insert into service_accounts (service_id, panel_id, username, made, counted, last_remote, applied, sub_url)
		values ($1, $2, $3, $4, $5, $6, $7, $8) on conflict do nothing`,
		a.ServiceID, a.PanelID, a.Username, a.Made, a.Counted, a.LastRemote, a.Applied, a.SubURL)
	return wrap("add account", err)
}

// SaveAccount stores what a reconciliation learned. It never writes the usage
// counters nor the pending reset and revoke: others own those.
func (s *Store) SaveAccount(ctx context.Context, a Account) error {
	if a.Links == nil {
		a.Links = []string{}
	}
	_, err := s.pool.Exec(ctx, `update service_accounts set made = $3, tries = $4, applied = $5, sub_url = $6,
		links = $7, links_at = $8, last_error = $9, next_try = $10, written_at = $11 where service_id = $1 and panel_id = $2`,
		a.ServiceID, a.PanelID, a.Made, a.Tries, a.Applied, cut(a.SubURL, 1024), a.Links, a.LinksAt, a.LastError, a.NextTry, a.WrittenAt)
	return wrap("save account", err)
}

// ResetDone records that the panel's counter is zero again.
func (s *Store) ResetDone(ctx context.Context, serviceID int64, panelID int, at time.Time) error {
	_, err := s.pool.Exec(ctx, `update service_accounts set reset_due = false, last_remote = 0, read_at = $3
		where service_id = $1 and panel_id = $2`, serviceID, panelID, at)
	return wrap("reset done", err)
}

// MarkRevoke asks for new links on every account (done: clears one).
func (s *Store) MarkRevoke(ctx context.Context, serviceID int64, panelID int, due bool) error {
	_, err := s.pool.Exec(ctx, `update service_accounts set revoke_due = $3 and made, links_at = null
		where service_id = $1 and ($2::int = 0 or panel_id = $2)`, serviceID, panelID, due)
	return wrap("mark revoke", err)
}

// DeleteAccount forgets an account; without panelID, all of a service's.
func (s *Store) DeleteAccount(ctx context.Context, serviceID int64, panelID int) error {
	_, err := s.pool.Exec(ctx, `delete from service_accounts where service_id = $1 and ($2::int = 0 or panel_id = $2)`, serviceID, panelID)
	return wrap("delete account", err)
}

// Count adds what an account used since its last reading: the counter's
// growth, or the whole counter when the panel reset it. readAt is when the
// panel was asked; a reading older than the stored one changes nothing, so
// nothing is counted twice.
func (s *Store) Count(ctx context.Context, serviceID int64, panelID int, remote int64, readAt time.Time) error {
	_, err := s.pool.Exec(ctx, `update service_accounts set
		counted = counted + case when $3::bigint >= last_remote then $3 - last_remote else $3 end,
		last_remote = $3, read_at = $4
		where service_id = $1 and panel_id = $2 and (read_at is null or read_at < $4)`, serviceID, panelID, max(remote, 0), readAt)
	return wrap("count usage", err)
}

// SettleUsage writes the total of a service's accounts into the service, and
// limited or active as the volume says.
func (s *Store) SettleUsage(ctx context.Context, serviceID int64, onlineAt time.Time, now time.Time) error {
	_, err := s.pool.Exec(ctx, `update services v set used_bytes = t.used, synced_at = $3, online_at = coalesce($2, v.online_at),
		status = case
			when v.status = 'active' and v.volume_bytes > 0 and t.used >= v.volume_bytes then 'limited'
			when v.status = 'limited' and (v.volume_bytes = 0 or t.used < v.volume_bytes) then 'active'
			else v.status end
		from (select coalesce(sum(counted), 0)::bigint used from service_accounts where service_id = $1) t
		where v.id = $1 and v.status <> 'removed' and exists (select 1 from service_accounts where service_id = $1)`,
		serviceID, nonZeroTime(onlineAt), now)
	return wrap("settle usage", err)
}

// MultiServices are the services that have accounts.
func (s *Store) MultiServices(ctx context.Context) (map[int64]bool, error) {
	ids, err := s.ids(ctx, `select distinct service_id from service_accounts where $1::bigint >= 0`, 0)
	out := make(map[int64]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}

// SubWork are the services after the id `after` that have accounts, or have a
// sub and no account yet, oldest first.
func (s *Store) SubWork(ctx context.Context, after int64, limit int) ([]int64, error) {
	return s.ids(ctx, `select v.id from services v where v.id > $1 and (
		exists (select 1 from service_accounts a where a.instance_id = v.instance_id and a.service_id = v.id)
		or (v.status not in ('removed', 'on_hold') and (v.sub_id is not null or exists (select 1 from products p
			where p.instance_id = v.instance_id and p.id = v.product_id and p.sub_id is not null))))
		order by v.id limit `+strconv.Itoa(limit), after)
}

func (s *Store) ids(ctx context.Context, q string, arg int64) ([]int64, error) {
	rows, err := s.pool.Query(ctx, q, arg)
	if err != nil {
		return nil, wrap("service ids", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	return out, wrap("service ids", err)
}

// SaveLines stores only the lines read from an account's panel, and nothing
// when a new link was asked or made since the account was loaded.
func (s *Store) SaveLines(ctx context.Context, a Account) error {
	if a.Links == nil {
		a.Links = []string{}
	}
	_, err := s.pool.Exec(ctx, `update service_accounts set links = $3, links_at = $4 where service_id = $1 and panel_id = $2 and sub_url = $5 and not revoke_due`,
		a.ServiceID, a.PanelID, a.Links, a.LinksAt, a.SubURL)
	return wrap("save lines", err)
}
