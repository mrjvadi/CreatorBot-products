// Package code is what the bot hands out: a code a user redeems, and the
// Telegram messages that get copied to them when they do.
//
// It is pure. Nothing here talks to Telegram or to a database, which is what
// lets the question "would this user get this file" be answered in a test
// without a token or a network (UP-07).
package code

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/mrjvadi/products/kit/referral"
)

// ID identifies a code internally. Never shown to a user.
type ID string

// Slug is the string a user types. It is stored lowercased and compared
// lowercased, because "ABC" and "abc" being two different codes is a support
// ticket waiting to happen.
type Slug string

var slugPattern = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)

// ParseSlug normalises user input into a Slug, or says why it cannot.
//
// Whitespace is trimmed and the result lowercased before checking, so a user
// who pastes " ABC-1 " gets abc-1, not an error. What is refused is anything
// that could not be typed reliably: spaces inside, punctuation, or nothing.
func ParseSlug(s string) (Slug, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if !slugPattern.MatchString(s) {
		return "", fmt.Errorf("code: %q is not a valid code (letters, digits, - and _, up to 64)", s)
	}
	return Slug(s), nil
}

// ReservedSlugPrefix starts every guardian ticket in a start link ("GT1…",
// platform-contracts guard/v1). The bot tests the raw payload for it before a
// slug is ever lower-cased, so a code that began with "gt1" could still be
// reached by typing it, but not by a link. New codes may not start with it;
// ones that already do keep working.
const ReservedSlugPrefix = "gt1"

// ErrReservedSlug is a slug that starts with ReservedSlugPrefix.
var ErrReservedSlug = errors.New("code: codes starting with gt1 and codes like ref_123 are reserved")

// Reserved reports a slug a start link could not reach as a code: a guardian
// ticket prefix, or the shape of an invitation link («ref_<id>»).
func (s Slug) Reserved() bool {
	_, invite := referral.ParsePayload(string(s))
	return invite || strings.HasPrefix(string(s), ReservedSlugPrefix)
}

// ParseNewSlug is ParseSlug for a code that is about to be created or
// renamed: it also refuses the reserved prefix (ErrReservedSlug). Lookups of
// existing codes keep using ParseSlug.
func ParseNewSlug(s string) (Slug, error) {
	slug, err := ParseSlug(s)
	if err != nil {
		return "", err
	}
	if slug.Reserved() {
		return "", ErrReservedSlug
	}
	return slug, nil
}

// Kind is the Telegram message type of an item, which decides how it is sent.
type Kind string

// Kinds the bot knows how to deliver.
const (
	KindDocument  Kind = "document"
	KindPhoto     Kind = "photo"
	KindVideo     Kind = "video"
	KindAudio     Kind = "audio"
	KindVoice     Kind = "voice"
	KindAnimation Kind = "animation"
	KindVideoNote Kind = "video_note"
	KindSticker   Kind = "sticker"

	// KindRef is not a file the bot holds: it is a message of the shared
	// archive group, delivered with copyMessage (see Item.Ref).
	KindRef Kind = "ref"
)

func (k Kind) valid() bool {
	switch k {
	case KindDocument, KindPhoto, KindVideo, KindAudio, KindVoice, KindAnimation, KindVideoNote, KindSticker, KindRef, KindLink:
		return true
	}
	return false
}

// Item is one Telegram message a code delivers.
type Item struct {
	Position int
	Kind     Kind

	// FileID is what Telegram gave the bot when the admin uploaded it. It is
	// meaningful only to the bot token that received it.
	FileID string

	// FileUniqueID is stable across bots but cannot be used to send. It
	// answers "is this the same file" when FileID no longer can.
	FileUniqueID string

	// TokenFingerprint is the fingerprint of the bot token FileID belongs to.
	// Checked at delivery: a FileID from another token fails at Telegram with
	// an error the user cannot act on, so it is refused here with one they
	// can (UP-05).
	TokenFingerprint string

	Caption string

	// CaptionEntities is the caption's formatting (bold, links, spoilers) as
	// Telegram counted it at upload. Empty means plain text. Lane B sends it
	// back as caption_entities.
	CaptionEntities []Entity

	// CaptionAbove shows the caption above the media (photo, video, animation).
	CaptionAbove bool

	// Cover is a video's cover image. Its file_id belongs to a token like the
	// item's own, so it carries its own fingerprint.
	Cover Cover

	// Storage points at the copy in the storage channel, if there is one.
	Storage StorageRef

	// Ref is the archive group message a KindRef item copies from. It has no
	// file_id and no token, so it survives a token change.
	Ref StorageRef

	// Link is the address and button of a KindLink item.
	Link Link
}

// HoldsNoToken reports whether the item is delivered without a file_id (a
// reference to the archive group or a link), so a changed bot token never
// makes it stale.
func (i Item) HoldsNoToken() bool { return i.Kind == KindRef || i.Kind == KindLink }

// RefPlaceholderFingerprint fills the token column of a ref item, which has no
// token to name; DeliverableWith never looks at it.
const RefPlaceholderFingerprint = "0000000000000000"

// Entity is one formatted span of a caption, shaped like Telegram's
// MessageEntity so it round-trips as JSON. Offset and Length are UTF-16 code
// units.
type Entity struct {
	Type          string `json:"type"`
	Offset        int    `json:"offset"`
	Length        int    `json:"length"`
	URL           string `json:"url,omitempty"`
	Language      string `json:"language,omitempty"`
	CustomEmojiID string `json:"custom_emoji_id,omitempty"`
}

// Cover is a video's cover image; the zero value means none.
type Cover struct {
	FileID           string
	FileUniqueID     string
	TokenFingerprint string
}

// IsSet reports whether there is a cover.
func (c Cover) IsSet() bool { return c.FileID != "" }

// StorageRef is where the storage channel holds a copy of an item. copyMessage
// addresses a message by chat and id, so this works under any bot token that
// is in the channel (PARITY.md section 6). The zero value means no copy.
type StorageRef struct {
	ChatID    int64
	MessageID int64
}

// IsSet reports whether there is a stored copy.
func (s StorageRef) IsSet() bool { return s.ChatID != 0 || s.MessageID != 0 }

// maxEntities bounds a caption's entity list; Telegram refuses captions that
// would need more than this in practice, and a bound keeps a bad import from
// storing megabytes in one row.
const maxEntities = 100

// Validate checks an item can be delivered at all.
func (i Item) Validate() error {
	if err := i.validateExtras(); err != nil {
		return err
	}
	switch i.Kind {
	case KindRef:
		return i.validateRef()
	case KindLink:
		return i.validateLink()
	}
	switch {
	case i.Position < 0:
		return fmt.Errorf("code: item position %d is negative", i.Position)
	case !i.Kind.valid():
		return fmt.Errorf("code: item kind %q is not one the bot can send", i.Kind)
	case i.FileID == "":
		return fmt.Errorf("code: item has no file_id")
	case i.FileUniqueID == "":
		return fmt.Errorf("code: item has no file_unique_id")
	case len(i.TokenFingerprint) != 16:
		return fmt.Errorf("code: item has no token fingerprint")
	}
	return nil
}

func (i Item) validateRef() error {
	switch {
	case i.Position < 0:
		return fmt.Errorf("code: item position %d is negative", i.Position)
	case i.Ref.ChatID >= 0 || i.Ref.MessageID <= 0:
		return fmt.Errorf("code: a ref item needs a group chat and a message id")
	}
	return nil
}

func (i Item) validateExtras() error {
	if len(i.CaptionEntities) > maxEntities {
		return fmt.Errorf("code: a caption has %d entities, at most %d", len(i.CaptionEntities), maxEntities)
	}
	for _, e := range i.CaptionEntities {
		if e.Type == "" || e.Offset < 0 || e.Length <= 0 {
			return fmt.Errorf("code: caption entity %q at %d+%d is malformed", e.Type, e.Offset, e.Length)
		}
	}
	if i.Cover.IsSet() {
		if i.Cover.FileUniqueID == "" || len(i.Cover.TokenFingerprint) != 16 {
			return fmt.Errorf("code: a cover needs its file_unique_id and token fingerprint")
		}
	} else if i.Cover.FileUniqueID != "" || i.Cover.TokenFingerprint != "" {
		return fmt.Errorf("code: a cover has no file_id")
	}
	if i.Storage.IsSet() && (i.Storage.ChatID == 0 || i.Storage.MessageID <= 0) {
		return fmt.Errorf("code: a storage reference needs both a chat and a message id")
	}
	return nil
}

// Fingerprint identifies a bot token without storing it.
//
// Sixteen hex characters of a SHA-256: enough to tell two tokens apart with
// no realistic chance of collision, and useless for recovering the token.
func Fingerprint(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:8])
}

const (
	DefaultAutoDeleteSeconds = 30
	MaxAutoDeleteSeconds     = 48 * 60 * 60
)

// Gates are the conditions a user has to meet before delivery.
//
// They are data, not behaviour: the decision about whether a given user meets
// them is made in package gate, from evidence the bot and store collect.
type Gates struct {
	// RequireMembership lists chats (channels or groups, by Telegram id) the
	// user must be a member of. Empty means no requirement.
	RequireMembership []int64

	// PasswordHash is the argon2id hash of a password, or nil for none. The
	// password itself is never stored anywhere.
	PasswordHash []byte

	// MaxDownloadsPerUser caps how many times one user can redeem this code.
	// Zero means unlimited.
	MaxDownloadsPerUser int

	// ExpiresAt is when the code stops working. Zero means never.
	ExpiresAt time.Time

	// AutoDeleteAfter is how long after delivery the bot deletes the messages
	// from the user's chat. Zero means keep them. This is the anti-filter
	// feature: content that must not sit in a chat history.
	AutoDeleteAfter time.Duration

	// Entitlement names a platform entitlement the user must hold, or is
	// empty for free content. The bot never learns what it costs or whether
	// it was paid for; it asks whether the user holds it (UP-01).
	Entitlement string

	// MaxTotalDeliveries stops the code after this many deliveries in all
	// (D-12, "the first 100 people"). Zero means no cap. Enforcement is Lane
	// B's; the column and the validation are here.
	MaxTotalDeliveries int
}

// Validate checks the gates are expressible.
func (g Gates) Validate() error {
	switch {
	case g.MaxDownloadsPerUser < 0:
		return fmt.Errorf("code: max downloads per user cannot be negative")
	case g.MaxTotalDeliveries < 0:
		return fmt.Errorf("code: max total deliveries cannot be negative")
	case g.AutoDeleteAfter < 0:
		return fmt.Errorf("code: auto-delete delay cannot be negative")
	case g.AutoDeleteAfter > 48*time.Hour:
		// Telegram lets a bot delete its own messages for 48 hours. A promise
		// to delete later than that is a promise the bot cannot keep.
		return fmt.Errorf("code: auto-delete delay cannot exceed 48h (Telegram's limit for a bot deleting its own messages)")
	case len(g.PasswordHash) > 0 && len(g.PasswordHash) < 32:
		return fmt.Errorf("code: password hash is too short to be a real hash")
	}
	for _, chat := range g.RequireMembership {
		if chat == 0 {
			return fmt.Errorf("code: a required chat has id 0")
		}
	}
	return nil
}

// HasPassword reports whether a password gate is set.
func (g Gates) HasPassword() bool { return len(g.PasswordHash) > 0 }

// Code is the unit a user redeems.
type Code struct {
	ID      ID
	Slug    Slug
	Title   string
	Folder  string // folder id, or "" for the root
	Enabled bool
	Items   []Item
	Gates   Gates

	// ProtectContent sends every message of this code with protect_content,
	// so it cannot be forwarded or saved (Lane B).
	ProtectContent bool

	// SortOrder places the code in lists; ties fall back to creation time.
	SortOrder int

	CreatedBy int64 // telegram id of the admin
	CreatedAt time.Time
	UpdatedAt time.Time
}

// New creates an enabled, empty code.
func New(id ID, slug Slug, title string, createdBy int64, at time.Time) (Code, error) {
	c := Code{
		ID: id, Slug: slug, Title: strings.TrimSpace(title), Enabled: true,
		CreatedBy: createdBy, CreatedAt: at, UpdatedAt: at,
	}
	if err := c.Validate(); err != nil {
		return Code{}, err
	}
	return c, nil
}

// Validate checks the code as a whole.
func (c Code) Validate() error {
	switch {
	case c.ID == "":
		return fmt.Errorf("code: id is required")
	case c.Title == "":
		return fmt.Errorf("code: title is required")
	case c.CreatedBy == 0:
		return fmt.Errorf("code: created_by is required")
	case c.CreatedAt.IsZero():
		return fmt.Errorf("code: created_at is required")
	}
	// The slug must be exactly what ParseSlug would produce — not merely
	// something ParseSlug would accept. ParseSlug trims, so " abc " is
	// accepted; it is not, however, a normalised slug, and the database's
	// CHECK would refuse it after this had said it was fine.
	if norm, err := ParseSlug(string(c.Slug)); err != nil || norm != c.Slug {
		return fmt.Errorf("code: slug %q is not normalised", c.Slug)
	}
	if err := c.Gates.Validate(); err != nil {
		return err
	}
	seen := make(map[int]bool, len(c.Items))
	for _, it := range c.Items {
		if err := it.Validate(); err != nil {
			return err
		}
		if seen[it.Position] {
			return fmt.Errorf("code: two items at position %d", it.Position)
		}
		seen[it.Position] = true
	}
	return nil
}

// WithItem appends an item at the next position.
func (c Code) WithItem(it Item, at time.Time) (Code, error) {
	it.Position = len(c.Items)
	if err := it.Validate(); err != nil {
		return c, err
	}
	out := c
	out.Items = append(append([]Item(nil), c.Items...), it)
	out.UpdatedAt = at
	return out, nil
}

// IsEmpty reports whether the code has nothing to deliver. An empty code is
// legal to store — an admin builds one item at a time — but not to deliver.
func (c Code) IsEmpty() bool { return len(c.Items) == 0 }

// DeliverableWith reports whether every item can be sent by the bot whose
// token has this fingerprint.
//
// This is the file_id trap made visible. A renter who changed their bot token,
// or restored another instance's backup, has items whose file_ids belong to a
// token this bot does not hold. Telegram would answer each one with a bare
// "wrong file identifier"; this answers once, up front, with which items and
// why.
func (c Code) DeliverableWith(tokenFingerprint string) error {
	var stale []int
	for _, it := range c.Items {
		// An item from another token is still deliverable when the storage
		// channel holds a copy (Lane G): copyMessage addresses the message,
		// not the file_id, so it works under any token in the channel.
		if !it.HoldsNoToken() && it.TokenFingerprint != tokenFingerprint && !it.Storage.IsSet() {
			stale = append(stale, it.Position)
		}
	}
	if len(stale) > 0 {
		return fmt.Errorf("code %q: %d of %d items were uploaded under a different bot token and cannot be delivered by this one (positions %v); they must be uploaded again",
			c.Slug, len(stale), len(c.Items), stale)
	}
	return nil
}

// IsExpired reports whether the code has passed its expiry.
func (c Code) IsExpired(now time.Time) bool {
	return !c.Gates.ExpiresAt.IsZero() && !now.Before(c.Gates.ExpiresAt)
}
