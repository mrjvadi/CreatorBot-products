package store

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/secretbox"
)

// The guardian bot's pairing keys (migration 0015).
//
// A guardian hands a user a signed ticket (platform-contracts guard/v1) and
// this bot checks it with the key stored here. The key only lets someone skip
// the guardian, not read any data, so a missing host encryption key does not
// block pairing: with UPLOADER_ENCRYPTION_KEY the key is sealed like a gateway
// secret, without it it is stored plain in the instance's own RLS-protected
// row. Either way it is never returned by the list calls, never logged and
// not part of a backup. Only GuardianKeys returns it, to the bot's verifier.

// Guardian modes.
const (
	GuardianBoth = "both"          // the guardian's ticket and a direct start both work
	GuardianOnly = "guardian_only" // a plain code from a normal user is sent to the guardian
)

// MaxGuardians bounds the connections of one instance.
const MaxGuardians = 10

var guardianName = regexp.MustCompile(`^[a-z0-9_]{5,32}$`)

// NormalizeGuardianName lower-cases and strips a leading @; ok is false for a
// string that cannot be a bot username.
func NormalizeGuardianName(s string) (string, bool) {
	s = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "@"))
	return s, guardianName.MatchString(s)
}

// SetSecretBox gives the store the host's encryption box (may be nil or
// keyless). Call it once at start-up, before serving.
func (s *Store) SetSecretBox(b *secretbox.Box) { s.box = b }

// GuardianLink is one connection, without its key.
type GuardianLink struct {
	Username   string // the guardian bot's @name, lower case
	KeyID      uint16
	Mode       string // GuardianBoth or GuardianOnly
	CheckLocks bool   // the bot's own forced-join locks still apply to a ticket
	// Target is this bot's @username when the key arrived. Tickets are signed
	// for it and it stays accepted after the bot is replaced.
	Target      string
	ConnectedAt time.Time
}

// GuardianKey is a connection with its key, for verifying tickets. Usable is
// false when the key is sealed and the host can no longer open it.
type GuardianKey struct {
	GuardianLink
	Key    [32]byte
	Usable bool
}

// GuardianPut is a pairing written by the owner's browser. Mode and
// CheckLocks are nil to leave an existing connection's value alone (a new one
// gets "both" and true).
type GuardianPut struct {
	Username   string
	KeyID      int
	Key        []byte
	Target     string
	Mode       *string
	CheckLocks *bool
}

func (s *Store) guardianAAD(username string) string { return s.instance + "|guardian|" + username }

func validGuardianMode(m string) bool { return m == GuardianBoth || m == GuardianOnly }

// PutGuardian connects a guardian or replaces its key. Idempotent.
func (s *Store) PutGuardian(ctx context.Context, in GuardianPut) (_ GuardianLink, rerr error) {
	name, ok := NormalizeGuardianName(in.Username)
	switch {
	case !ok:
		return GuardianLink{}, fmt.Errorf("the guardian's username is not a bot username: %w", ErrInvalid)
	case in.KeyID < 0 || in.KeyID > 65535:
		return GuardianLink{}, fmt.Errorf("the key id must be 0..65535: %w", ErrInvalid)
	case len(in.Key) != 32:
		return GuardianLink{}, fmt.Errorf("the key must be 32 bytes: %w", ErrInvalid)
	case in.Mode != nil && !validGuardianMode(*in.Mode):
		return GuardianLink{}, fmt.Errorf("the mode must be both or guardian_only: %w", ErrInvalid)
	}
	target := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(in.Target), "@"))
	if len(target) > 64 {
		target = ""
	}
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "guardian.connect", name, "key_id="+strconv.Itoa(in.KeyID))
		}
	}()

	var sealed, plain any
	if s.box.Available() {
		ct, err := s.box.Seal(string(in.Key), s.guardianAAD(name))
		if err != nil {
			return GuardianLink{}, fmt.Errorf("store: seal guardian key: %w", ErrInvalid) // no detail: nothing secret in errors
		}
		sealed = ct
	} else {
		plain = in.Key
	}

	var n int
	var exists bool
	if err := s.pool.QueryRow(ctx, `select count(*), coalesce(bool_or(guardian_username = $1), false) from guardian_links`, name).Scan(&n, &exists); err != nil {
		return GuardianLink{}, wrap("connect guardian", err)
	}
	if !exists && n >= MaxGuardians {
		return GuardianLink{}, fmt.Errorf("at most %d guardians: %w", MaxGuardians, ErrInvalid)
	}
	row := s.pool.QueryRow(ctx, `
		insert into guardian_links (guardian_username, key_id, key_sealed, key_plain, target_username, mode, check_locks)
		values ($1, $2, $3, $4, $5, coalesce($6::text, 'both'), coalesce($7::boolean, true))
		on conflict (instance_id, guardian_username) do update
		   set key_id = excluded.key_id, key_sealed = excluded.key_sealed, key_plain = excluded.key_plain,
		       target_username = excluded.target_username,
		       mode = coalesce($6::text, guardian_links.mode),
		       check_locks = coalesce($7::boolean, guardian_links.check_locks),
		       updated_at = now()
		returning guardian_username, key_id, mode, check_locks, target_username, connected_at`,
		name, in.KeyID, sealed, plain, target, in.Mode, in.CheckLocks)
	l, err := scanGuardian(row)
	return l, wrap("connect guardian", err)
}

// PatchGuardian changes the mode and/or the lock check of a connection.
func (s *Store) PatchGuardian(ctx context.Context, username string, mode *string, checkLocks *bool) (_ GuardianLink, rerr error) {
	name, ok := NormalizeGuardianName(username)
	if !ok {
		return GuardianLink{}, fmt.Errorf("not a bot username: %w", ErrInvalid)
	}
	if mode != nil && !validGuardianMode(*mode) {
		return GuardianLink{}, fmt.Errorf("the mode must be both or guardian_only: %w", ErrInvalid)
	}
	defer func() {
		if rerr == nil {
			d := ""
			if mode != nil {
				d += "mode=" + *mode + " "
			}
			if checkLocks != nil {
				d += "check_locks=" + strconv.FormatBool(*checkLocks)
			}
			s.auditCtx(ctx, 0, "guardian.update", name, strings.TrimSpace(d))
		}
	}()
	l, err := scanGuardian(s.pool.QueryRow(ctx, `
		update guardian_links
		   set mode = coalesce($2::text, mode), check_locks = coalesce($3::boolean, check_locks), updated_at = now()
		 where guardian_username = $1
		returning guardian_username, key_id, mode, check_locks, target_username, connected_at`, name, mode, checkLocks))
	return l, wrap("update guardian", err)
}

// DeleteGuardian disconnects; ErrNotFound when it was not connected.
func (s *Store) DeleteGuardian(ctx context.Context, username string) (rerr error) {
	name, ok := NormalizeGuardianName(username)
	if !ok {
		return fmt.Errorf("not a bot username: %w", ErrInvalid)
	}
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "guardian.disconnect", name, "")
		}
	}()
	tag, err := s.pool.Exec(ctx, `delete from guardian_links where guardian_username = $1`, name)
	if err != nil {
		return wrap("disconnect guardian", err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("disconnect guardian", ErrNotFound)
	}
	return nil
}

// Guardians lists the connections, never their keys.
func (s *Store) Guardians(ctx context.Context) ([]GuardianLink, error) {
	rows, err := s.pool.Query(ctx, `
		select guardian_username, key_id, mode, check_locks, target_username, connected_at
		  from guardian_links order by guardian_username`)
	if err != nil {
		return nil, wrap("list guardians", err)
	}
	defer rows.Close()
	var out []GuardianLink
	for rows.Next() {
		l, err := scanGuardian(rows)
		if err != nil {
			return nil, wrap("list guardians", err)
		}
		out = append(out, l)
	}
	return out, wrap("list guardians", rows.Err())
}

// GuardianKeys lists the connections with their keys. It is for the ticket
// verifier only; a sealed key the host cannot open comes back with
// Usable=false.
func (s *Store) GuardianKeys(ctx context.Context) ([]GuardianKey, error) {
	rows, err := s.pool.Query(ctx, `
		select guardian_username, key_id, mode, check_locks, target_username, connected_at, key_sealed, key_plain
		  from guardian_links order by guardian_username`)
	if err != nil {
		return nil, wrap("read guardian keys", err)
	}
	defer rows.Close()
	var out []GuardianKey
	for rows.Next() {
		var k GuardianKey
		var id int
		var sealed, plain []byte
		if err := rows.Scan(&k.Username, &id, &k.Mode, &k.CheckLocks, &k.Target, &k.ConnectedAt, &sealed, &plain); err != nil {
			return nil, wrap("read guardian keys", err)
		}
		k.KeyID = uint16(id)
		switch {
		case plain != nil && len(plain) == 32:
			copy(k.Key[:], plain)
			k.Usable = true
		case sealed != nil:
			if v, err := s.box.Open(sealed, s.guardianAAD(k.Username)); err == nil && len(v) == 32 {
				copy(k.Key[:], v)
				k.Usable = true
			}
		}
		out = append(out, k)
	}
	return out, wrap("read guardian keys", rows.Err())
}

func scanGuardian(r pgx.Row) (GuardianLink, error) {
	var l GuardianLink
	var id int
	err := r.Scan(&l.Username, &id, &l.Mode, &l.CheckLocks, &l.Target, &l.ConnectedAt)
	l.KeyID = uint16(id)
	return l, err
}
