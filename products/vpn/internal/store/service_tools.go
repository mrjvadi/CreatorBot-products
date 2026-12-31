package store

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The states the services list can be narrowed to. They are what an admin
// asks for in words; each is one condition on the row (see stateSQL).
const (
	StateActive         = "active"
	StateExpired        = "expired"
	StateOutOfData      = "out_of_data"
	StateEndingSoon     = "ending_soon"
	StateDisabled       = "disabled"
	StateOnline         = "online"
	StateNeverConnected = "never_connected"
	StateOnHold         = "on_hold"
	StateRemoved        = "removed"
)

// Thresholds of the list's states.
const (
	// EndingSoonDays and EndingSoonPercent: «ending soon» is at most this many
	// days left, or at least this share of the volume used.
	EndingSoonDays    = 3
	EndingSoonPercent = 80
	// OnlineWindow is how fresh a stored last-activity time must be to count
	// as «online now»; the usage sync runs every five minutes.
	OnlineWindow = 5 * time.Minute
)

// ServiceQuery is the services list of the admin web: a state, a search, a
// sort and a page. Zero values mean any.
type ServiceQuery struct {
	State   string
	Q       string // service id, customer id, panel account name, @username or note
	PanelID int
	User    int64
	Sort    string // newest (default), oldest, expiry, usage, name, seen
	Page    int    // from 1
	PerPage int    // default 25, at most 100
	Now     time.Time
}

// MaxBulk is how many services one bulk action or export touches.
const MaxBulk = 500

// sortSQL is the order-by of a sort word; ok is false for an unknown word.
func sortSQL(sort string) (string, bool) {
	switch sort {
	case "", "newest":
		return "s.id desc", true
	case "oldest":
		return "s.id asc", true
	case "expiry":
		return "s.expires_at asc nulls last, s.id desc", true
	case "usage":
		return "(case when s.volume_bytes > 0 then s.used_bytes::float8 / s.volume_bytes else 0 end) desc, s.id desc", true
	case "name":
		return "s.remote_username asc, s.id desc", true
	case "seen":
		return "s.online_at desc nulls last, s.id desc", true
	}
	return "", false
}

// ValidSort reports whether the sort word is known.
func ValidSort(sort string) bool { _, ok := sortSQL(sort); return ok }

// ValidState reports whether the state word is known.
func ValidState(st string) bool {
	switch st {
	case "", StateActive, StateExpired, StateOutOfData, StateEndingSoon, StateDisabled, StateOnline, StateNeverConnected, StateOnHold, StateRemoved:
		return true
	}
	return false
}

// stateCond is the condition of a state; $1 is now.
func stateCond(state string, arg func(any) string) string {
	switch state {
	case "":
		return "s.status <> 'removed'"
	case StateActive, StateExpired, StateDisabled, StateOnHold, StateRemoved:
		return "s.status = " + arg(state)
	case StateOutOfData:
		return "s.status <> 'removed' and (s.status = 'limited' or (s.volume_bytes > 0 and s.used_bytes >= s.volume_bytes))"
	case StateEndingSoon:
		return fmt.Sprintf(`s.status = 'active' and (
			(s.expires_at is not null and s.expires_at > $1 and s.expires_at <= $1 + make_interval(days => %d))
			or (s.volume_bytes > 0 and s.used_bytes < s.volume_bytes and s.used_bytes * 100 >= s.volume_bytes * %d::bigint))`, EndingSoonDays, EndingSoonPercent)
	case StateOnline:
		return fmt.Sprintf("s.status <> 'removed' and s.online_at >= $1 - make_interval(secs => %d)", int(OnlineWindow.Seconds()))
	default: // StateNeverConnected
		return "s.status <> 'removed' and s.used_bytes = 0 and s.online_at is null"
	}
}

// searchCond matches the text against the account, the note, the customer's
// @username and, for a number, the service id and the customer id.
func searchCond(text string, arg func(any) string) string {
	t := arg(text)
	c := fmt.Sprintf(`(position(%[1]s in lower(s.remote_username)) > 0 or position(%[1]s in lower(s.note)) > 0
		or position(%[1]s in lower(coalesce((select u.tg_username from users u where u.instance_id = s.instance_id and u.telegram_id = s.user_id), ''))) > 0`, t)
	if n, err := strconv.ParseInt(text, 10, 64); err == nil && n > 0 {
		c += " or s.id = " + arg(n) + " or s.user_id = " + arg(n)
	}
	return c + ")"
}

// where builds the condition and its arguments; $1 is now.
func (q ServiceQuery) where() (string, []any, error) {
	if !ValidState(q.State) || !ValidSort(q.Sort) {
		return "", nil, fmt.Errorf("%w: unknown state or sort", ErrInvalid)
	}
	now := q.Now
	if now.IsZero() {
		now = time.Now()
	}
	args := []any{now}
	arg := func(v any) string { args = append(args, v); return "$" + strconv.Itoa(len(args)) }
	conds := []string{"$1::timestamptz is not null"} // $1 is always used, so the driver can type it
	conds = append(conds, stateCond(q.State, arg))
	if q.PanelID > 0 {
		conds = append(conds, "s.panel_id = "+arg(q.PanelID))
	}
	if q.User > 0 {
		conds = append(conds, "s.user_id = "+arg(q.User))
	}
	if text := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(q.Q), "@"))); text != "" {
		conds = append(conds, searchCond(text, arg))
	}
	return strings.Join(conds, " and "), args, nil
}

// FindServices returns one page of the list and the total of everything that
// matches. The order is the sort word, ties by id, so a page is stable.
func (s *Store) FindServices(ctx context.Context, q ServiceQuery) (list []Service, total int, err error) {
	where, args, err := q.where()
	if err != nil {
		return nil, 0, err
	}
	if q.PerPage <= 0 || q.PerPage > 100 {
		q.PerPage = 25
	}
	if q.Page < 1 {
		q.Page = 1
	}
	if err := s.pool.QueryRow(ctx, `select count(*) from services s where `+where, args...).Scan(&total); err != nil {
		return nil, 0, wrap("count services", err)
	}
	order, _ := sortSQL(q.Sort)
	args = append(args, q.PerPage, (q.Page-1)*q.PerPage)
	list, err = s.queryServices(ctx, "find services", `select `+serviceCols+` from services s where `+where+
		` order by `+order+` limit $`+strconv.Itoa(len(args)-1)+` offset $`+strconv.Itoa(len(args)), args...)
	return list, total, err
}

// ServicesMatching lists up to MaxBulk services that match q (page and sort
// ignored; oldest first), for «select everything that matches» and export.
// more is true when there were more than MaxBulk.
func (s *Store) ServicesMatching(ctx context.Context, q ServiceQuery) (list []Service, more bool, err error) {
	where, args, err := q.where()
	if err != nil {
		return nil, false, err
	}
	list, err = s.queryServices(ctx, "services matching", `select `+serviceCols+` from services s where `+where+
		` order by s.id limit `+strconv.Itoa(MaxBulk+1), args...)
	if len(list) > MaxBulk {
		return list[:MaxBulk], true, err
	}
	return list, false, err
}

// ServicesByID returns the services of ids that exist, in the order asked.
// An id that does not exist is simply missing from the answer.
func (s *Store) ServicesByID(ctx context.Context, ids []int64) ([]Service, error) {
	if len(ids) == 0 {
		return []Service{}, nil
	}
	list, err := s.queryServices(ctx, "services by id", `select `+serviceCols+` from services s
		where s.id = any($1) order by array_position($1::bigint[], s.id)`, ids)
	return list, err
}

// ServiceCounts counts the services in every state of the list at once, for
// the chips above it; removed services are not in «all».
func (s *Store) ServiceCounts(ctx context.Context, now time.Time) (map[string]int, error) {
	out := map[string]int{}
	for _, st := range []string{"", StateActive, StateExpired, StateOutOfData, StateEndingSoon, StateDisabled, StateOnline, StateNeverConnected} {
		where, args, err := ServiceQuery{State: st, Now: now}.where()
		if err != nil {
			return nil, err
		}
		var n int
		if err := s.pool.QueryRow(ctx, `select count(*) from services s where `+where, args...).Scan(&n); err != nil {
			return nil, wrap("service counts", err)
		}
		key := st
		if key == "" {
			key = "all"
		}
		out[key] = n
	}
	return out, nil
}

// SetServiceNote stores the admin's note on a service ("" clears it).
func (s *Store) SetServiceNote(ctx context.Context, id int64, note string) error {
	if len([]rune(note)) > 500 {
		return fmt.Errorf("%w: note too long", ErrInvalid)
	}
	tag, err := s.pool.Exec(ctx, `update services set note = $2 where id = $1 and status <> 'removed'`, id, note)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return wrap("set note", err)
}

// SetServiceDeviceLimit remembers the limit set on the panel (0 = none).
func (s *Store) SetServiceDeviceLimit(ctx context.Context, id int64, limit int) error {
	tag, err := s.pool.Exec(ctx, `update services set device_limit = $2 where id = $1 and status <> 'removed'`, id, limit)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return wrap("set device limit", err)
}

// RecordRevoked stores the new subscription link and when the old one was revoked.
func (s *Store) RecordRevoked(ctx context.Context, id int64, subURL string, at time.Time) error {
	// The public page's token goes with the old link: both stop working together.
	fresh, err := NewToken()
	if err != nil {
		return err
	}
	sealed, err := s.sealToken(id, fresh)
	if err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `update services set sub_url = coalesce(nullif($2, ''), sub_url), sub_revoked_at = $3,
		sub_token_hash = $4, sub_token_sealed = $5, sub_token = null
		where id = $1 and status <> 'removed'`, id, subURL, at, tokenHash(fresh), sealed)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return wrap("record revoked", err)
}

// ClaimAction records that the action with this key is being done to this
// service. claimed is false when the key was already used for the service: a
// retry of the same request, which must change nothing. Release the claim if
// the action then fails, so a retry can run it.
func (s *Store) ClaimAction(ctx context.Context, key string, serviceID int64, action string, actor int64) (claimed bool, err error) {
	tag, err := s.pool.Exec(ctx, `insert into service_actions (key, service_id, action, actor) values ($1, $2, $3, $4)
		on conflict do nothing`, key, serviceID, action, actor)
	if err != nil {
		return false, wrap("claim action", err)
	}
	return tag.RowsAffected() == 1, nil
}

// ReleaseAction undoes a claim whose action failed.
func (s *Store) ReleaseAction(ctx context.Context, key string, serviceID int64) error {
	_, err := s.pool.Exec(ctx, `delete from service_actions where key = $1 and service_id = $2`, key, serviceID)
	return wrap("release action", err)
}

// AuditFor returns the newest audit entries about a service (target
// «service:<id>») or about a customer (target «<id>» or detail user = id).
func (s *Store) AuditFor(ctx context.Context, service, user int64, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows pgx.Rows
	var err error
	switch {
	case service > 0:
		rows, err = s.pool.Query(ctx, auditSelect+` where target = $1 order by id desc limit $2`, "service:"+strconv.FormatInt(service, 10), limit)
	case user > 0:
		id := strconv.FormatInt(user, 10)
		rows, err = s.pool.Query(ctx, auditSelect+` where target = $1 or detail->>'user' = $1 order by id desc limit $2`, id, limit)
	default:
		return nil, ErrInvalid
	}
	if err != nil {
		return nil, wrap("audit for", err)
	}
	defer rows.Close()
	return scanAudit(rows)
}
