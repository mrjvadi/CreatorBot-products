package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/joinlink"
	"github.com/mrjvadi/products/kit/pgstore"
)

// The lock library (0008): instance-wide locks with a mode and a member cap.
// Per-code locks stay in the code's gates and are untouched here.

// ErrLockCapReached is returned when a lock cannot be switched on because its
// member cap has already been reached. Raise the cap or reset the progress.
var ErrLockCapReached = fmt.Errorf("the member cap is already reached: %w", ErrInvalid)

// ChatSettingKey is where a chat's title and join link live for the join
// buttons ("title\nurl"). The bot reads a button's title and link from here
// whether the lock is a code's own or a library lock, so a library lock
// writes it and a delete clears it.
func ChatSettingKey(chat int64) string { return fmt.Sprintf("lock.%d", chat) }

// lockSchema is instance_locks as kit/forcejoin reads and writes it.
var lockSchema = forcejoin.Schema{Table: "instance_locks", Kind: "kind", Mode: "mode", JoinRequest: "join_request",
	RequestURL: "request_url", MemberCap: "member_cap", CapFrom: "cap_from", OffReason: "off_reason",
	CreatedBy: "created_by", UpdatedAt: "updated_at"}

// openLocks puts the lock table and the join requests behind the kit stores.
func (s *Store) openLocks() error {
	locks, err := forcejoin.NewStore(s.pool, lockSchema)
	if err != nil {
		return err
	}
	locks.Check = checkLock
	s.locks = locks
	s.RequestStore, err = forcejoin.NewRequestStore(s.pool, "lock_join_requests")
	return err
}

// NewLockReports is the lock reports (kit/runreport) over this store's tables.
// From then on every change to a lock keeps its run.
func (s *Store) NewLockReports(v forcejoin.Verifier, m forcejoin.Members, log *slog.Logger) *forcejoin.Reports {
	s.reports = forcejoin.NewReports(s.pool, s.locks, v, m, log)
	return s.reports
}

// keepRun tells the reports a lock changed.
func (s *Store) keepRun(ctx context.Context, l forcejoin.Lock) {
	if s.reports != nil {
		s.reports.Keep(ctx, l)
	}
}

// checkLock refuses a change the table or the cap forbids. Switching on, or
// raising or keeping a cap on an active lock: the cap must not already be met,
// or the lock would switch itself off again at once.
func checkLock(ctx context.Context, tx pgx.Tx, l forcejoin.Lock, p forcejoin.Patch) error {
	if why := l.Problem(); why != "" {
		return fmt.Errorf("%s: %w", why, ErrInvalid)
	}
	if !l.Active || l.MemberCap <= 0 || p.ResetProgress || (p.Active == nil || !*p.Active) && p.MemberCap == nil {
		return nil
	}
	var joins int
	if err := tx.QueryRow(ctx, `select count(*) from memberships where chat_id = $1 and joined_at >= $2`, l.ChatID, l.CapFrom).Scan(&joins); err != nil {
		return wrap("patch lock", err)
	}
	if forcejoin.CapReached(l.MemberCap, joins) {
		return ErrLockCapReached
	}
	return nil
}

// lockErr says a kit store's "no such row" and "already there" in this
// package's errors.
func lockErr(op string, err error) error {
	switch {
	case errors.Is(err, pgstore.ErrNotFound):
		return fmt.Errorf("store: %s: %w", op, ErrNotFound)
	case errors.Is(err, pgstore.ErrConflict):
		return fmt.Errorf("store: %s: %w", op, ErrConflict)
	}
	return err
}

// LockLibrary lists every lock, oldest first.
func (s *Store) LockLibrary(ctx context.Context) ([]forcejoin.Lock, error) {
	out, err := s.locks.Locks(ctx)
	if err != nil {
		return nil, lockErr("list locks", err)
	}
	if out == nil {
		out = []forcejoin.Lock{}
	}
	return out, nil
}

// ActiveLocks lists the locks that are on, oldest first: what the gate merges.
func (s *Store) ActiveLocks(ctx context.Context) ([]forcejoin.Lock, error) {
	all, err := s.LockLibrary(ctx)
	if err != nil {
		return nil, err
	}
	out := all[:0]
	for _, l := range all {
		if l.Active {
			out = append(out, l)
		}
	}
	return out, nil
}

// Lock reads one.
func (s *Store) Lock(ctx context.Context, id int64) (forcejoin.Lock, error) {
	l, err := s.locks.Get(ctx, id)
	return l, lockErr("read lock", err)
}

// LockForChat reads the library lock of a chat.
func (s *Store) LockForChat(ctx context.Context, chat int64) (forcejoin.Lock, error) {
	l, err := s.locks.ForChat(ctx, chat)
	return l, lockErr("read lock", err)
}

// UpsertLock adds a lock. A chat that is already in the library is updated
// instead (mode, title, link and cap are replaced; the progress and the
// creator are kept) and switched back on, so "add" is safe to repeat.
func (s *Store) UpsertLock(ctx context.Context, l forcejoin.Lock) (forcejoin.Lock, error) {
	if why := l.Problem(); why != "" {
		return forcejoin.Lock{}, fmt.Errorf("%s: %w", why, ErrInvalid)
	}
	var (
		id  int64
		err error
	)
	if l.Kind == forcejoin.KindChat {
		err = s.pool.QueryRow(ctx, `
			insert into instance_locks (kind, mode, chat_id, title, url, member_cap, created_by)
			values ('chat', $1, $2, $3, $4, nullif($5, 0), $6)
			on conflict (instance_id, chat_id) where chat_id is not null do update
			   set mode = excluded.mode,
			       title = case when excluded.title <> '' then excluded.title else instance_locks.title end,
			       url = case when excluded.url <> '' then excluded.url else instance_locks.url end,
			       member_cap = excluded.member_cap,
			       active = true, off_reason = '', updated_at = now()
			returning id`,
			string(l.Mode), l.ChatID, l.Title, l.URL, l.MemberCap, l.CreatedBy).Scan(&id)
	} else {
		err = s.pool.QueryRow(ctx, `
			insert into instance_locks (kind, mode, title, url, created_by)
			values ('link', 'optional', $1, $2, $3)
			returning id`, l.Title, l.URL, l.CreatedBy).Scan(&id)
	}
	if err != nil {
		return forcejoin.Lock{}, wrap("save lock", err)
	}
	out, err := s.Lock(ctx, id)
	if err != nil {
		return forcejoin.Lock{}, err
	}
	s.keepRun(ctx, out)
	return out, s.syncChatSetting(ctx, out)
}

// LockPatch is a partial change. A nil field is left alone.
type LockPatch struct {
	Mode      *forcejoin.Mode
	Title     *string
	URL       *string
	MemberCap *int  // 0 removes the cap
	Active    *bool // true is refused while the cap is reached
	// ResetProgress restarts the join count from now.
	ResetProgress bool
	// JoinRequest switches "a join request is enough"; RequestURL is the
	// link that creates one, which the caller has made with Telegram.
	JoinRequest *bool
	RequestURL  *string
}

// PatchLock applies a change inside one transaction so the cap check and the
// switch-on cannot interleave with another change.
func (s *Store) PatchLock(ctx context.Context, id int64, p LockPatch) (forcejoin.Lock, error) {
	k := forcejoin.Patch{Mode: p.Mode, Active: p.Active, MemberCap: p.MemberCap, ResetProgress: p.ResetProgress,
		JoinRequest: p.JoinRequest, RequestURL: p.RequestURL}
	if p.Title != nil {
		title := strings.TrimSpace(*p.Title)
		k.Title = &title
	}
	if p.URL != nil {
		k.Link = &joinlink.State{URL: strings.TrimSpace(*p.URL)}
	}
	out, err := s.locks.Patch(ctx, id, k)
	if err != nil {
		return forcejoin.Lock{}, lockErr("patch lock", err)
	}
	s.keepRun(ctx, out)
	return out, s.syncChatSetting(ctx, out)
}

// syncChatSetting mirrors a chat lock's title and link into lock.<chat>, where
// the join buttons read them. Only a non-empty pair is written.
func (s *Store) syncChatSetting(ctx context.Context, l forcejoin.Lock) error {
	if l.Kind != forcejoin.KindChat || (l.Title == "" && l.URL == "") {
		return nil
	}
	return s.SetSetting(ctx, ChatSettingKey(l.ChatID), l.Title+"\n"+l.URL)
}

// DeleteLock removes a library lock. Its title/link setting goes too unless a
// code still requires the chat (that lock still needs its button), and so do
// the leave notices. The memberships stay: they are history, not config.
func (s *Store) DeleteLock(ctx context.Context, id int64) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "lock.delete", itoa(id), "")
		}
	}()
	l, err := s.Lock(ctx, id)
	if err != nil {
		return err
	}
	if err := s.locks.Delete(ctx, id); err != nil {
		return lockErr("delete lock", err)
	}
	if s.reports != nil {
		s.reports.Drop(ctx, id)
	}
	if l.Kind != forcejoin.KindChat {
		return nil
	}
	if _, err := s.pool.Exec(ctx, `delete from lock_join_requests where chat_id = $1`, l.ChatID); err != nil {
		return wrap("delete lock", err)
	}
	if _, err := s.pool.Exec(ctx, `delete from lock_notifications where chat_id = $1`, l.ChatID); err != nil {
		return wrap("delete lock", err)
	}
	if n, err := s.UsageCount(ctx, l.ChatID); err != nil || n > 0 {
		return err
	}
	_, err = s.pool.Exec(ctx, `delete from settings where key = $1`, ChatSettingKey(l.ChatID))
	return wrap("delete lock", err)
}

// UsageCount is how many codes require the chat (their own, per-code lock).
func (s *Store) UsageCount(ctx context.Context, chat int64) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `select count(*) from codes where $1 = any(require_membership)`, chat).Scan(&n)
	return n, wrap("lock usage", err)
}

// UsageCounts is UsageCount for several chats at once; every chat is present.
func (s *Store) UsageCounts(ctx context.Context, chats []int64) (map[int64]int, error) {
	out := make(map[int64]int, len(chats))
	for _, c := range chats {
		out[c] = 0
	}
	if len(chats) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		select c, count(*) from codes, unnest(require_membership) as c
		 where c = any($1) group by c`, chats)
	if err != nil {
		return nil, wrap("lock usage", err)
	}
	defer rows.Close()
	for rows.Next() {
		var chat int64
		var n int
		if err := rows.Scan(&chat, &n); err != nil {
			return nil, wrap("lock usage", err)
		}
		out[chat] = n
	}
	return out, wrap("lock usage", rows.Err())
}

// JoinsSince counts the people first seen joining the chat at or after since,
// from the real memberships table.
func (s *Store) JoinsSince(ctx context.Context, chat int64, since time.Time) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `select count(*) from memberships where chat_id = $1 and joined_at >= $2`, chat, since).Scan(&n)
	return n, wrap("count joins", err)
}

// LockJoins is, per library lock id, the joins since its cap_from.
func (s *Store) LockJoins(ctx context.Context) (map[int64]int, error) {
	rows, err := s.pool.Query(ctx, `
		select l.id, count(m.telegram_id)
		  from instance_locks l
		  left join memberships m on m.chat_id = l.chat_id and m.joined_at >= l.cap_from
		 where l.kind = 'chat'
		 group by l.id`)
	if err != nil {
		return nil, wrap("count joins", err)
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, wrap("count joins", err)
		}
		out[id] = n
	}
	return out, wrap("count joins", rows.Err())
}

// EnforceCap switches a lock off when its member cap has been reached, and
// reports whether THIS call did it. It is one UPDATE whose condition includes
// "still active", so when many joins race to the cap exactly one call sees the
// row still on; the others find it off and report false. The caller that gets
// true is the one that tells the renter.
func (s *Store) EnforceCap(ctx context.Context, id int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		update instance_locks l
		   set active = false, off_reason = 'cap', updated_at = now()
		 where l.id = $1 and l.active and l.member_cap is not null
		   and (select count(*) from memberships m
		         where m.chat_id = l.chat_id and m.joined_at >= l.cap_from) >= l.member_cap`, id)
	if err != nil {
		return false, wrap("enforce cap", err)
	}
	won := tag.RowsAffected() == 1
	if won && s.reports != nil {
		s.reports.Full(ctx, id)
	}
	return won, nil
}

// ChatLockInfo says what the library and the codes make of a chat.
type ChatLockInfo struct {
	// Tracked: a library lock exists for it (on or off) or a code requires it,
	// so its joins and leaves are worth recording.
	Tracked bool
	// Holds: a user is actually held to it, by an active mandatory library
	// lock or by a code. Only then is a leave worth a notice.
	Holds bool
}

// LockChat reports ChatLockInfo for a chat.
func (s *Store) LockChat(ctx context.Context, chat int64) (ChatLockInfo, error) {
	var lib, mand, used bool
	err := s.pool.QueryRow(ctx, `
		select exists (select 1 from instance_locks where chat_id = $1),
		       exists (select 1 from instance_locks where chat_id = $1 and active and mode = 'mandatory'),
		       exists (select 1 from codes where $1 = any(require_membership))`, chat).Scan(&lib, &mand, &used)
	return ChatLockInfo{Tracked: lib || used, Holds: mand || used}, wrap("lock chat", err)
}

// ClaimLeaveNotice records that the person is about to be told they left, and
// reports whether to send it: false when they were already told within
// cooldown. One statement, so two concurrent leave updates cannot both send.
func (s *Store) ClaimLeaveNotice(ctx context.Context, chat, telegramID int64, cooldown time.Duration) (bool, error) {
	var one int
	err := s.pool.QueryRow(ctx, `
		insert into lock_notifications (chat_id, telegram_id) values ($1, $2)
		on conflict (instance_id, chat_id, telegram_id) do update set notified_at = now()
		 where lock_notifications.notified_at < now() - make_interval(secs => $3)
		returning 1`, chat, telegramID, cooldown.Seconds()).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, wrap("leave notice", err)
}

// ClearLeaveNotice forgets a notice, because the person came back: if they
// leave again they should be told again.
func (s *Store) ClearLeaveNotice(ctx context.Context, chat, telegramID int64) error {
	_, err := s.pool.Exec(ctx, `delete from lock_notifications where chat_id = $1 and telegram_id = $2`, chat, telegramID)
	return wrap("leave notice", err)
}

// SettingLeaveNotice is the settings key that switches the leave notice off
// ("0"). Anything else, including unset, leaves it on.
const SettingLeaveNotice = "locks.leave_notice"

// Settings is every setting; kit/runreport reads which parts of a report show.
func (s *Store) Settings(ctx context.Context) (map[string]string, error) {
	rows, err := s.pool.Query(ctx, `select key, value from settings`)
	if err != nil {
		return nil, wrap("read settings", err)
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, wrap("read settings", err)
		}
		out[k] = v
	}
	return out, wrap("read settings", rows.Err())
}
