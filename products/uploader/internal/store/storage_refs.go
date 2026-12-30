package store

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// The storage channel (Lane G, P-163). The chat is one setting; each item's
// copy is a pair of columns on code_items that 0005 already added. Both ride
// on the connection's instance (RLS), like everything else here.

// SettingStorageChat is where the storage channel's id lives. Empty: the
// storage channel is off.
const SettingStorageChat = "storage.chat"

// StorageChat returns the configured storage channel, 0 when off.
func (s *Store) StorageChat(ctx context.Context) (int64, error) {
	v, err := s.Setting(ctx, SettingStorageChat)
	if err != nil || strings.TrimSpace(v) == "" {
		return 0, err
	}
	n, perr := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if perr != nil || n == 0 {
		return 0, nil // a damaged value reads as off, never as some other chat
	}
	return n, nil
}

// SetStorageChat turns the storage channel on (chat != 0) or off (0). The
// caller has already checked that the bot may post there.
func (s *Store) SetStorageChat(ctx context.Context, chat int64) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "storage.set", itoa(chat), "")
		}
	}()
	if chat == 0 {
		_, err := s.pool.Exec(ctx, `delete from settings where key = $1`, SettingStorageChat)
		return wrap("clear storage chat", err)
	}
	return s.SetSetting(ctx, SettingStorageChat, strconv.FormatInt(chat, 10))
}

// StorageStats says how many items have a copy in the storage channel.
type StorageStats struct {
	Items       int // all items
	WithCopy    int // items with a storage reference
	WithoutCopy int
	// ForeignWithoutCopy are items whose file_id belongs to another token and
	// that have no copy: they cannot be delivered at all.
	ForeignWithoutCopy int
	// ForeignWithCopy are items another token uploaded that the storage
	// channel still delivers.
	ForeignWithCopy int
	// OtherChat are items whose copy is in a chat other than the configured
	// one; they are never copied from (the bot copies only from its own
	// storage channel).
	OtherChat int
	// MissingCopy are items whose copy a delivery could not read last time
	// ("message to copy not found"). The reference is kept: it may only mean
	// the bot is not an admin of the channel yet. The owner may forget them.
	MissingCopy int
}

// StorageStats counts the items. fingerprint is the running token's.
func (s *Store) StorageStats(ctx context.Context, fingerprint string, chat int64) (StorageStats, error) {
	var st StorageStats
	err := s.pool.QueryRow(ctx, `
		select count(*),
		       count(*) filter (where storage_message_id is not null),
		       count(*) filter (where storage_message_id is null),
		       count(*) filter (where storage_message_id is null and token_fingerprint <> $1),
		       count(*) filter (where storage_message_id is not null and token_fingerprint <> $1),
		       count(*) filter (where storage_message_id is not null and storage_chat_id <> $2)
		  from code_items`, fingerprint, chat).
		Scan(&st.Items, &st.WithCopy, &st.WithoutCopy, &st.ForeignWithoutCopy, &st.ForeignWithCopy, &st.OtherChat)
	if err != nil {
		return st, wrap("storage stats", err)
	}
	if marks, merr := s.missingMarks(ctx); merr == nil && len(marks) > 0 {
		err = s.pool.QueryRow(ctx, `
			select count(*) from code_items
			 where storage_message_id is not null and (code_id || ':' || position::text) = any($1)`, marks).Scan(&st.MissingCopy)
	}
	return st, wrap("storage stats", err)
}

// SetItemStorage records (chat, message) as the copy of one item. Both are
// required; use ClearItemStorage to remove a reference.
func (s *Store) SetItemStorage(ctx context.Context, codeID string, position int, chat, message int64) error {
	if chat == 0 || message <= 0 {
		return wrap("set item storage", ErrInvalid)
	}
	_, err := s.pool.Exec(ctx, `
		update code_items set storage_chat_id = $3, storage_message_id = $4
		 where code_id = $1 and position = $2`, codeID, position, chat, message)
	if err == nil {
		_ = s.NoteStorageCopy(ctx, codeID, position, true) // a fresh copy starts clean
	}
	return wrap("set item storage", err)
}

// ClearItemStorage forgets the copy of every item that points at (chat,
// message). It is an explicit, owner-driven action only: a delivery error must
// never call it (see NoteStorageCopy), because the reference may be the only
// pointer to the customer's file. It reports how many items were affected.
func (s *Store) ClearItemStorage(ctx context.Context, chat, message int64) (int, error) {
	tag, err := s.pool.Exec(ctx, `
		update code_items set storage_chat_id = null, storage_message_id = null
		 where storage_chat_id = $1 and storage_message_id = $2`, chat, message)
	return int(tag.RowsAffected()), wrap("clear item storage", err)
}

// SettingStorageMissing is where the "copy not readable" marks live: a JSON
// array of "<code id>:<position>". It is a diagnostic hint, not state anyone
// depends on (a lost mark only hides a warning), so it is a setting, bounded
// to maxMissingMarks entries, and it does not travel in a backup.
const SettingStorageMissing = "storage.missing"

const maxMissingMarks = 500

func (s *Store) missingMarks(ctx context.Context) ([]string, error) {
	v, err := s.Setting(ctx, SettingStorageMissing)
	if err != nil || strings.TrimSpace(v) == "" {
		return nil, err
	}
	var marks []string
	if json.Unmarshal([]byte(v), &marks) != nil {
		return nil, nil // a damaged value reads as no marks
	}
	return marks, nil
}

// editMarks changes the marks under a row lock, so two deliveries cannot lose
// each other's update.
func (s *Store) editMarks(ctx context.Context, edit func(set map[string]bool) bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("note storage copy", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `insert into settings (key, value) values ($1, '[]') on conflict (instance_id, key) do nothing`, SettingStorageMissing); err != nil {
		return wrap("note storage copy", err)
	}
	var v string
	if err := tx.QueryRow(ctx, `select value from settings where key = $1 for update`, SettingStorageMissing).Scan(&v); err != nil {
		return wrap("note storage copy", err)
	}
	var marks []string
	_ = json.Unmarshal([]byte(v), &marks)
	set := make(map[string]bool, len(marks))
	for _, m := range marks {
		set[m] = true
	}
	if !edit(set) {
		return nil
	}
	out := make([]string, 0, len(set))
	for m := range set {
		out = append(out, m)
	}
	sort.Strings(out)
	if len(out) > maxMissingMarks {
		out = out[:maxMissingMarks]
	}
	b, _ := json.Marshal(out)
	if _, err := tx.Exec(ctx, `update settings set value = $2, updated_at = now() where key = $1`, SettingStorageMissing, string(b)); err != nil {
		return wrap("note storage copy", err)
	}
	return wrap("note storage copy", tx.Commit(ctx))
}

// NoteStorageCopy records the outcome of copying one item from the storage
// channel: ok=false marks the item "copy not readable" (the reference is
// kept), ok=true clears that mark. It never deletes a reference.
func (s *Store) NoteStorageCopy(ctx context.Context, codeID string, position int, ok bool) error {
	key := codeID + ":" + strconv.Itoa(position)
	if ok {
		// The common case must not write: look first.
		if marks, err := s.missingMarks(ctx); err != nil || !slices.Contains(marks, key) {
			return err
		}
	}
	return s.editMarks(ctx, func(set map[string]bool) bool {
		if set[key] == !ok {
			return false
		}
		if ok {
			delete(set, key)
		} else {
			set[key] = true
		}
		return true
	})
}

// ForgetMissingCopies deletes the references that a delivery marked as not
// readable. It is what the owner asks for explicitly on the storage page; it
// touches nothing else. It reports how many items were affected.
func (s *Store) ForgetMissingCopies(ctx context.Context) (n int, rerr error) {
	defer func() {
		if rerr == nil && n > 0 {
			s.auditCtx(ctx, 0, "storage.forget_missing", itoa(int64(n)), "")
		}
	}()
	marks, err := s.missingMarks(ctx)
	if err != nil || len(marks) == 0 {
		return 0, err
	}
	tag, err := s.pool.Exec(ctx, `
		update code_items set storage_chat_id = null, storage_message_id = null
		 where storage_message_id is not null and (code_id || ':' || position::text) = any($1)`, marks)
	if err != nil {
		return 0, wrap("forget missing copies", err)
	}
	_, err = s.pool.Exec(ctx, `delete from settings where key = $1`, SettingStorageMissing)
	return int(tag.RowsAffected()), wrap("forget missing copies", err)
}

// UnarchivedItem is an item that could be copied into the storage channel: it
// was uploaded under the running token and has no copy yet.
type UnarchivedItem struct {
	CodeID   string
	Slug     string
	Position int
	Kind     string
	FileID   string
	Caption  string
	Entities []code.Entity
}

// UnarchivedItems lists up to limit items without a storage copy that the
// running token can still send.
func (s *Store) UnarchivedItems(ctx context.Context, fingerprint string, limit int) ([]UnarchivedItem, error) {
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx, `
		select i.code_id, c.slug, i.position, i.kind, i.file_id, i.caption, i.caption_entities
		  from code_items i join codes c on c.id = i.code_id
		 where i.storage_message_id is null and i.token_fingerprint = $1
		 order by c.created_at, i.code_id, i.position
		 limit $2`, fingerprint, limit)
	if err != nil {
		return nil, wrap("list unarchived items", err)
	}
	defer rows.Close()
	var out []UnarchivedItem
	for rows.Next() {
		var u UnarchivedItem
		var ents []byte
		if err := rows.Scan(&u.CodeID, &u.Slug, &u.Position, &u.Kind, &u.FileID, &u.Caption, &ents); err != nil {
			return nil, wrap("list unarchived items", err)
		}
		if len(ents) > 0 {
			_ = json.Unmarshal(ents, &u.Entities) // damaged entities: the copy is plain text
		}
		out = append(out, u)
	}
	return out, wrap("list unarchived items", rows.Err())
}
