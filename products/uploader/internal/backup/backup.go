// Package backup is the backup file: what is in it, how it is written as a
// stream, how it is read back, and which settings may travel in it.
//
// It is pure (UP-07): no Telegram, no database. The store feeds an Encoder and
// reads a Doc; the bot and the panel only move bytes.
//
// # What a backup is, and is not
//
// It carries the catalogue (codes, items with their storage-channel copies,
// folders, locks, plans), the renter's settings and texts, the admins, and the
// discount codes and invitations with their history. It does NOT carry the files themselves: a Telegram file_id works only under the
// bot token that received it (UP-05). The one thing that does survive a token
// change is a message in the storage channel, which is why each item records
// where its copy is.
//
// It never carries a secret: not the gateway merchant keys (encrypted in their
// own table, never read here), not any setting that looks like one, and not
// the bot token. Passwords travel only as the argon2id hashes the database
// already holds.
package backup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/kit/referral"
)

// Growth is the discount codes and the invitations. A file written before they
// existed has none; an older bot ignores them.
type Growth struct {
	Discounts       []discount.CodeRecord   `json:"discounts,omitempty"`
	DiscountUses    []discount.UseRecord    `json:"discount_uses,omitempty"`
	Invitations     []referral.Invitation   `json:"invitations,omitempty"`
	ReferralRewards []referral.RewardRecord `json:"referral_rewards,omitempty"`
}

// Format names the file layout. Version 1 was the panel-only export (codes,
// settings, admins; no storage refs, no folders); it is still readable.
const (
	Format1 = "uploader-backup/1"
	Format2 = "uploader-backup/2"
)

// MaxFileBytes bounds a backup that is read back (the bot's download and the
// panel's upload). Telegram lets a bot download 20 MB; the panel is given a
// little more.
const MaxFileBytes = 64 << 20

// Header is the top of the file. It is written first so a reader learns whose
// file this is before the (long) codes list.
type Header struct {
	Format   string    `json:"format"`
	Instance string    `json:"instance"`
	TakenAt  time.Time `json:"taken_at"`
	// TokenFingerprint is the fingerprint of the bot token the file ids belong
	// to. A restore compares it with the running token.
	TokenFingerprint string `json:"token_fingerprint"`
	// StorageChat is the storage channel the items' copies live in, 0 for none.
	StorageChat int64  `json:"storage_chat"`
	Note        string `json:"note"`
}

// Admin is one admin.
type Admin struct {
	TelegramID     int64 `json:"telegram_id"`
	Owner          bool  `json:"owner"`
	ManageCodes    bool  `json:"manage_codes"`
	ManageSettings bool  `json:"manage_settings"`
	ManageAdmins   bool  `json:"manage_admins"`
	ManageUsers    bool  `json:"manage_users"`
	Broadcast      bool  `json:"broadcast"`
	ViewStats      bool  `json:"view_stats"`
}

// Folder is one folder of the tree.
type Folder struct {
	ID        string `json:"id"`
	Slug      string `json:"slug"`
	Title     string `json:"title"`
	ParentID  string `json:"parent_id,omitempty"`
	SortOrder int    `json:"sort_order"`
}

// Lock is one entry of the instance-wide lock library.
type Lock struct {
	Kind      string `json:"kind"` // chat | link
	Mode      string `json:"mode"` // mandatory | optional
	ChatID    int64  `json:"chat_id,omitempty"`
	Title     string `json:"title"`
	URL       string `json:"url,omitempty"`
	MemberCap int    `json:"member_cap,omitempty"`
	Active    bool   `json:"active"`
	// JoinRequest and RequestURL are the «a join request is enough» switch
	// and its link, which belong to the bot that made them.
	JoinRequest bool   `json:"join_request,omitempty"`
	RequestURL  string `json:"request_url,omitempty"`
}

// Plan is a subscription plan the renter sells (no gateway keys).
type Plan struct {
	ID           int64  `json:"id"`
	Title        string `json:"title"`
	PriceMinor   int64  `json:"price_minor"`
	Currency     string `json:"currency"`
	DurationDays int    `json:"duration_days"`
	Active       bool   `json:"active"`
	SortOrder    int    `json:"sort_order"`
}

// Entity is a caption entity, shaped like Telegram's.
type Entity struct {
	Type          string `json:"type"`
	Offset        int    `json:"offset"`
	Length        int    `json:"length"`
	URL           string `json:"url,omitempty"`
	Language      string `json:"language,omitempty"`
	CustomEmojiID string `json:"custom_emoji_id,omitempty"`
}

// Cover is a video's cover image reference.
type Cover struct {
	FileID           string `json:"file_id"`
	FileUniqueID     string `json:"file_unique_id"`
	TokenFingerprint string `json:"token_fingerprint"`
}

// Item is one file of a code.
type Item struct {
	Position         int      `json:"position"`
	Kind             string   `json:"kind"`
	FileID           string   `json:"file_id"`
	FileUniqueID     string   `json:"file_unique_id"`
	TokenFingerprint string   `json:"token_fingerprint"`
	Caption          string   `json:"caption"`
	CaptionEntities  []Entity `json:"caption_entities,omitempty"`
	CaptionAbove     bool     `json:"caption_above,omitempty"`
	Cover            *Cover   `json:"cover,omitempty"`
	// StorageChatID and StorageMessageID are the copy in the storage channel
	// (both or neither).
	StorageChatID    int64 `json:"storage_chat_id,omitempty"`
	StorageMessageID int64 `json:"storage_message_id,omitempty"`
	// RefChatID and RefMessageID are the archive group message of a "ref"
	// item, which has no file_id of its own.
	RefChatID    int64 `json:"ref_chat_id,omitempty"`
	RefMessageID int64 `json:"ref_message_id,omitempty"`
	// LinkURL and LinkText are a "link" item's address and button.
	LinkURL  string `json:"link_url,omitempty"`
	LinkText string `json:"link_text,omitempty"`
}

// CodeLink is a named link of a code. Who used it is not carried, like every
// other count.
type CodeLink struct {
	Payload   string     `json:"payload"`
	Name      string     `json:"name"`
	Active    bool       `json:"active"`
	ExpiresAt *time.Time `json:"expires_at,omitempty"`
	MaxPeople int        `json:"max_people,omitempty"`
}

// Code is one code with its gates and items.
type Code struct {
	ID               string     `json:"id,omitempty"`
	Slug             string     `json:"slug"`
	Title            string     `json:"title"`
	Folder           string     `json:"folder,omitempty"` // a Folder.ID of this file
	Enabled          bool       `json:"enabled"`
	Locks            []int64    `json:"locks"`
	PasswordHash     []byte     `json:"password_hash,omitempty"`
	Limit            int        `json:"limit"`
	ExpiresAt        *time.Time `json:"expires_at"`
	AutoDeleteSecs   int        `json:"auto_delete_seconds,omitempty"`
	AutoDeleteMinute int        `json:"auto_delete_minutes,omitempty"` // version 1
	Entitlement      string     `json:"entitlement,omitempty"`
	ProtectContent   bool       `json:"protect_content,omitempty"`
	MaxTotal         int        `json:"max_total_deliveries,omitempty"`
	SortOrder        int        `json:"sort_order,omitempty"`
	Items            []Item     `json:"items"`
	CreatedAt        time.Time  `json:"created_at"`
	// NamedOnly closes the code's own link. Nil in a file written before the
	// option existed, which leaves a code's setting alone.
	NamedOnly *bool      `json:"named_links_only,omitempty"`
	Links     []CodeLink `json:"links,omitempty"`
}

// AutoDelete is the code's auto-delete in seconds, reading either version.
func (c Code) AutoDelete() int {
	if c.AutoDeleteSecs > 0 {
		return c.AutoDeleteSecs
	}
	return c.AutoDeleteMinute * 60
}

// Doc is a whole backup read into memory (restore side).
type Doc struct {
	Header
	Settings map[string]string `json:"settings"`
	Admins   []json.RawMessage `json:"admins"`
	Folders  []Folder          `json:"folders"`
	Locks    []Lock            `json:"locks"`
	Plans    []Plan            `json:"plans"`
	Codes    []Code            `json:"codes"`
	Growth
}

// AdminList decodes the admins that are in the version 2 layout. Version 1
// stored the panel's view of an admin, which names permissions differently;
// those are not restored (an admin list is never worth guessing at).
func (d Doc) AdminList() []Admin {
	if d.Format != Format2 {
		return nil
	}
	var out []Admin
	for _, raw := range d.Admins {
		var a Admin
		if json.Unmarshal(raw, &a) == nil && a.TelegramID != 0 {
			out = append(out, a)
		}
	}
	return out
}

// ErrFormat is returned for a file that is not a backup this bot can read.
var ErrFormat = errors.New("this is not a backup file this bot can read")

// Parse reads a backup. The size is bounded; anything past MaxFileBytes is an
// error, not a silent truncation.
func Parse(r io.Reader) (*Doc, error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxFileBytes+1))
	if err != nil {
		return nil, fmt.Errorf("reading the backup: %w", err)
	}
	if len(raw) > MaxFileBytes {
		return nil, fmt.Errorf("%w: the file is larger than %d MB", ErrFormat, MaxFileBytes>>20)
	}
	return ParseBytes(raw)
}

// ParseBytes reads a backup held in memory.
func ParseBytes(raw []byte) (*Doc, error) {
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")) // a BOM from an editor
	var d Doc
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrFormat, err)
	}
	if d.Format != Format1 && d.Format != Format2 {
		return nil, fmt.Errorf("%w: unknown format %q", ErrFormat, d.Format)
	}
	if d.Settings == nil {
		d.Settings = map[string]string{}
	}
	return &d, nil
}

// ── settings that may travel ───────────────────────────────────────────────

var settingKey = regexp.MustCompile(`^[a-z0-9_.-]{1,64}$`)

// runtimeOnly settings describe this running bot, not its catalogue, and are
// never carried or restored: pausing is an operator's decision of the moment,
// and the storage channel is restored only through the guarded path.
var runtimeOnly = map[string]bool{
	"bot.paused":          true,
	"storage.chat":        true,
	"archive.sync.cursor": true, // where this instance is in the shared catalog
	"archive.sync.last":   true,
	"archive.sync.error":  true,
	"archive.sync.items":  true,
	"storage.missing":     true, // diagnostic marks of unreadable storage copies
	// Lane H: uploads are opt-in. A restore must never switch them on for a
	// renter who did not (nor change the limits they chose).
	"uploads.on":        true,
	"uploads.daily_cap": true,
	"uploads.max_mb":    true,
}

// secretHints are fragments that make a setting key look like a credential.
// The list errs on the side of leaving a setting out: a missing setting is
// re-typed in a minute, a leaked key is rotated for a week.
var secretHints = []string{"secret", "token", "password", "passwd", "apikey", "api_key", "api-key",
	"merchant", "cipher", "credential", "private", "hmac", "signing"}

// SettingTravels reports whether a settings row may be written into a backup or
// restored from one.
func SettingTravels(key, value string) bool {
	// The texts page's keys name texts ("text.password"), not secrets, and a
	// text row is longer than any other setting.
	ownText := strings.HasPrefix(key, "bottext.")
	limit := 8192
	if strings.HasPrefix(key, "bottext.v.") {
		limit = 100_000
	}
	if !settingKey.MatchString(key) || runtimeOnly[key] || len(value) > limit {
		return false
	}
	k := strings.ToLower(key)
	for _, h := range secretHints {
		if ownText {
			break
		}
		if strings.Contains(k, h) {
			return false
		}
	}
	if strings.HasPrefix(k, "gateway.") || strings.HasPrefix(k, "secret.") {
		return false
	}
	return true
}

// FilterSettings keeps the settings that may travel.
func FilterSettings(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for k, v := range in {
		if SettingTravels(k, v) {
			out[k] = v
		}
	}
	return out
}

// ── streaming writer ───────────────────────────────────────────────────────

// Encoder writes a version 2 backup as a stream: the header and the small
// sections first, then the codes one at a time, so memory use does not grow
// with the number of codes. Every call writes through to w.
type Encoder struct {
	w       io.Writer
	enc     *json.Encoder
	started bool
	codes   int
	items   int
	ended   bool
	err     error
	first   bool
	growth  Growth
}

// NewEncoder wraps w.
func NewEncoder(w io.Writer) *Encoder {
	e := &Encoder{w: w, first: true}
	e.enc = json.NewEncoder(w)
	e.enc.SetEscapeHTML(false)
	return e
}

func (e *Encoder) raw(s string) {
	if e.err == nil {
		_, e.err = io.WriteString(e.w, s)
	}
}

func (e *Encoder) value(v any) {
	if e.err != nil {
		return
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		e.err = err
		return
	}
	_, e.err = e.w.Write(bytes.TrimRight(b.Bytes(), "\n"))
}

// Begin writes the header and the small sections and opens the codes list. A
// nil slice is written as [] so a reader never meets null.
func (e *Encoder) Begin(h Header, settings map[string]string, admins []Admin, folders []Folder, locks []Lock, plans []Plan) error {
	if e.started {
		return errors.New("backup: Begin called twice")
	}
	e.started = true
	h.Format = Format2
	if settings == nil {
		settings = map[string]string{}
	}
	if admins == nil {
		admins = []Admin{}
	}
	if folders == nil {
		folders = []Folder{}
	}
	if locks == nil {
		locks = []Lock{}
	}
	if plans == nil {
		plans = []Plan{}
	}
	e.raw("{\n")
	for i, kv := range []struct {
		k string
		v any
	}{
		{"format", h.Format}, {"instance", h.Instance}, {"taken_at", h.TakenAt}, {"token_fingerprint", h.TokenFingerprint},
		{"storage_chat", h.StorageChat}, {"note", h.Note},
		{"settings", settings}, {"admins", admins}, {"folders", folders}, {"locks", locks}, {"plans", plans},
	} {
		if i > 0 {
			e.raw(",\n")
		}
		e.value(kv.k)
		e.raw(": ")
		e.value(kv.v)
	}
	e.raw(",\n\"codes\": [")
	return e.err
}

// Growth writes the discount codes and invitations; call it once, after Begin
// and before the first Code.
func (e *Encoder) Growth(g Growth) error {
	if !e.started || e.ended || !e.first {
		return errors.New("backup: Growth out of order")
	}
	e.growth = g
	return nil
}

// Code appends one code.
func (e *Encoder) Code(c Code) error {
	if !e.started || e.ended {
		return errors.New("backup: Code outside Begin/End")
	}
	if c.Locks == nil {
		c.Locks = []int64{}
	}
	if c.Items == nil {
		c.Items = []Item{}
	}
	if e.first {
		e.first = false
		e.raw("\n")
	} else {
		e.raw(",\n")
	}
	e.value(c)
	e.codes++
	e.items += len(c.Items)
	return e.err
}

// End closes the document.
func (e *Encoder) End() error {
	if !e.started || e.ended {
		return errors.New("backup: End outside Begin")
	}
	e.ended = true
	e.raw("\n]")
	for _, kv := range []struct {
		k string
		v any
		n int
	}{
		{"discounts", e.growth.Discounts, len(e.growth.Discounts)}, {"discount_uses", e.growth.DiscountUses, len(e.growth.DiscountUses)},
		{"invitations", e.growth.Invitations, len(e.growth.Invitations)}, {"referral_rewards", e.growth.ReferralRewards, len(e.growth.ReferralRewards)},
	} {
		if kv.n == 0 {
			continue
		}
		e.raw(",\n")
		e.value(kv.k)
		e.raw(": ")
		e.value(kv.v)
	}
	e.raw("\n}\n")
	return e.err
}

// Counts reports what has been written so far.
func (e *Encoder) Counts() (codes, items int) { return e.codes, e.items }
