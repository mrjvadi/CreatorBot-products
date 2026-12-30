package store

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	guardv1 "github.com/mrjvadi/platform-contracts/guard/v1"
	"github.com/mrjvadi/products/kit/secretbox"
)

// Target is an uploader this guardian sends people to.
type Target struct {
	ID               int64
	Kind             string // KindUploader or KindExternal
	Label            string
	BotUsername      string // lower case, no @
	UploaderInstance string // platform instance id of the uploader (KindUploader)
	KeyID            uint16
	ConnectedAt      *time.Time // nil: the key has not reached the uploader yet
	Enabled          bool
	CreatedAt        time.Time
	RotatedAt        *time.Time
	// Membership is where forced-channel membership is checked for people
	// sent to this target: MembershipGuardian (default) or MembershipUploader.
	Membership string
}

// Where membership is checked (SPEC section 7): exactly one of them.
const (
	MembershipGuardian = "guardian"
	MembershipUploader = "uploader"
)

// Target kinds.
const (
	TargetUploader = "uploader" // signed ticket
	TargetExternal = "external" // plain start link, no protection
)

// Connected reports whether an uploader target has its key in place.
func (t Target) Connected() bool { return t.Kind == TargetExternal || t.ConnectedAt != nil }

var usernameRE = regexp.MustCompile(`^[a-z0-9_]{5,32}$`)

// ParseBotUsername accepts "@name", "name" or a t.me/name link, lower-cased.
func ParseBotUsername(s string) (string, error) {
	s = strings.TrimSpace(s)
	for _, p := range []string{"https://t.me/", "http://t.me/", "t.me/"} {
		if rest, ok := strings.CutPrefix(s, p); ok {
			s = strings.SplitN(strings.SplitN(rest, "?", 2)[0], "/", 2)[0]
			break
		}
	}
	s = strings.ToLower(strings.TrimPrefix(s, "@"))
	if !usernameRE.MatchString(s) {
		return "", fmt.Errorf("%w: bot username", ErrInvalid)
	}
	return s, nil
}

func aad(instance, username string, keyID uint16) string {
	return "guardian-key|" + instance + "|" + username + "|" + strconv.Itoa(int(keyID))
}

const targetCols = `id, kind, label, bot_username, uploader_instance, coalesce(key_id, 0), connected_at, enabled, created_at, rotated_at, membership`

func scanTarget(r pgx.Row) (Target, error) {
	var t Target
	var kid int
	err := r.Scan(&t.ID, &t.Kind, &t.Label, &t.BotUsername, &t.UploaderInstance, &kid, &t.ConnectedAt, &t.Enabled, &t.CreatedAt, &t.RotatedAt, &t.Membership)
	t.KeyID = uint16(kid)
	return t, err
}

func cleanLabel(label string) (string, error) {
	label = strings.TrimSpace(label)
	if label == "" || len([]rune(label)) > 64 {
		return "", fmt.Errorf("%w: label", ErrInvalid)
	}
	return label, nil
}

// AddUploaderTarget connects one of the customer's uploaders (uploaderInstance
// is its platform instance id) and makes its key. Without a box key it
// refuses (fail closed): the key is never stored in the clear. The target is
// "not connected" until MarkConnected.
func (s *Store) AddUploaderTarget(ctx context.Context, box *secretbox.Box, label, username, uploaderInstance string) (Target, error) {
	label, err := cleanLabel(label)
	if err != nil {
		return Target{}, err
	}
	username, err = ParseBotUsername(username)
	if err != nil {
		return Target{}, err
	}
	uploaderInstance = strings.TrimSpace(uploaderInstance)
	if uploaderInstance == "" || len(uploaderInstance) > 64 {
		return Target{}, fmt.Errorf("%w: uploader instance", ErrInvalid)
	}
	key, err := guardv1.NewKey()
	if err != nil {
		return Target{}, err
	}
	sealed, err := box.Seal(string(key[:]), aad(s.instance, username, 1))
	if err != nil {
		return Target{}, err
	}
	t, err := scanTarget(s.pool.QueryRow(ctx, `insert into targets (kind, label, bot_username, uploader_instance, key_id, key_sealed)
		values ('uploader', $1, $2, $3, 1, $4) returning `+targetCols, label, username, uploaderInstance, sealed))
	return t, wrap("add target", err)
}

// AddExternalTarget adds any other bot, reached by a plain start link.
func (s *Store) AddExternalTarget(ctx context.Context, label, username string) (Target, error) {
	label, err := cleanLabel(label)
	if err != nil {
		return Target{}, err
	}
	username, err = ParseBotUsername(username)
	if err != nil {
		return Target{}, err
	}
	t, err := scanTarget(s.pool.QueryRow(ctx, `insert into targets (kind, label, bot_username) values ('external', $1, $2) returning `+targetCols, label, username))
	return t, wrap("add target", err)
}

// MarkConnected records that the owner's browser delivered the key.
func (s *Store) MarkConnected(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `update targets set connected_at = now() where id = $1 and kind = 'uploader'`, id)
	if err == nil && tag.RowsAffected() == 0 {
		err = pgx.ErrNoRows
	}
	return wrap("mark connected", err)
}

// Targets lists them.
func (s *Store) Targets(ctx context.Context) ([]Target, error) {
	rows, err := s.pool.Query(ctx, `select `+targetCols+` from targets order by id`)
	if err != nil {
		return nil, wrap("targets", err)
	}
	defer rows.Close()
	var out []Target
	for rows.Next() {
		t, err := scanTarget(rows)
		if err != nil {
			return nil, wrap("targets", err)
		}
		out = append(out, t)
	}
	return out, wrap("targets", rows.Err())
}

// Target looks one up.
func (s *Store) Target(ctx context.Context, id int64) (Target, error) {
	t, err := scanTarget(s.pool.QueryRow(ctx, `select `+targetCols+` from targets where id = $1`, id))
	return t, wrap("target", err)
}

// SetTargetEnabled switches a target on or off.
func (s *Store) SetTargetEnabled(ctx context.Context, id int64, on bool) error {
	tag, err := s.pool.Exec(ctx, `update targets set enabled = $2 where id = $1`, id, on)
	if err == nil && tag.RowsAffected() == 0 {
		err = pgx.ErrNoRows
	}
	return wrap("enable target", err)
}

// SetTargetMembership chooses where membership is checked for a target. Only
// an uploader has a choice: an external bot is always checked by the guardian.
func (s *Store) SetTargetMembership(ctx context.Context, id int64, where string) error {
	if where != MembershipGuardian && where != MembershipUploader {
		return fmt.Errorf("%w: membership", ErrInvalid)
	}
	tag, err := s.pool.Exec(ctx, `update targets set membership = $2 where id = $1 and (kind = 'uploader' or $2 = 'guardian')`, id, where)
	if err == nil && tag.RowsAffected() == 0 {
		if _, terr := s.Target(ctx, id); terr == nil {
			return fmt.Errorf("%w: only an uploader can check membership itself", ErrInvalid)
		}
		err = pgx.ErrNoRows
	}
	return wrap("set membership", err)
}

// RenameTarget changes the label.
func (s *Store) RenameTarget(ctx context.Context, id int64, label string) error {
	label = strings.TrimSpace(label)
	if label == "" || len([]rune(label)) > 64 {
		return fmt.Errorf("%w: label", ErrInvalid)
	}
	tag, err := s.pool.Exec(ctx, `update targets set label = $2 where id = $1`, id, label)
	if err == nil && tag.RowsAffected() == 0 {
		err = pgx.ErrNoRows
	}
	return wrap("rename target", err)
}

// DeleteTarget removes a target (its links stop working).
func (s *Store) DeleteTarget(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `delete from targets where id = $1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		err = pgx.ErrNoRows
	}
	return wrap("delete target", err)
}

// TargetKey opens the target's key.
func (s *Store) TargetKey(ctx context.Context, box *secretbox.Box, id int64) (Target, guardv1.Key, error) {
	var sealed []byte
	var kid int
	var t Target
	err := s.pool.QueryRow(ctx, `select `+targetCols+`, key_sealed from targets where id = $1 and kind = 'uploader'`, id).
		Scan(&t.ID, &t.Kind, &t.Label, &t.BotUsername, &t.UploaderInstance, &kid, &t.ConnectedAt, &t.Enabled, &t.CreatedAt, &t.RotatedAt, &t.Membership, &sealed)
	if err != nil {
		return Target{}, guardv1.Key{}, wrap("target key", err)
	}
	t.KeyID = uint16(kid)
	raw, err := box.Open(sealed, aad(s.instance, t.BotUsername, t.KeyID))
	if err != nil {
		return Target{}, guardv1.Key{}, err
	}
	var k guardv1.Key
	if len(raw) != guardv1.KeySize {
		return Target{}, guardv1.Key{}, fmt.Errorf("store: stored key has the wrong size")
	}
	copy(k[:], raw)
	return t, k, nil
}

// RotateTarget replaces the key with a new one and the next key id. The target
// is "not connected" again until the new key has been delivered.
func (s *Store) RotateTarget(ctx context.Context, box *secretbox.Box, id int64) (Target, error) {
	cur, err := s.Target(ctx, id)
	if err != nil {
		return Target{}, err
	}
	if cur.Kind != TargetUploader {
		return Target{}, fmt.Errorf("%w: only an uploader has a key", ErrInvalid)
	}
	next := cur.KeyID + 1 // wraps at 65535
	key, err := guardv1.NewKey()
	if err != nil {
		return Target{}, err
	}
	sealed, err := box.Seal(string(key[:]), aad(s.instance, cur.BotUsername, next))
	if err != nil {
		return Target{}, err
	}
	t, err := scanTarget(s.pool.QueryRow(ctx, `update targets set key_id = $2, key_sealed = $3, rotated_at = now(), connected_at = null where id = $1 returning `+targetCols, id, int(next), sealed))
	return t, wrap("rotate target", err)
}
