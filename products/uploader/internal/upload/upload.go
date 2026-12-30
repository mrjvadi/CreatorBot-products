// Package upload is the vocabulary of Lane H, user uploads with an admin
// approval queue (PARITY.md D-03b): the settings and their bounds, the request
// as the queue holds it, the fixed set of rejection reasons, and the errors a
// decision can end in.
//
// This file is pure (no Telegram, no database; UP-07). The store keeps the
// rows, service.go carries a decision out (the code, the copy in the storage
// channel, the message to the uploader), and the bot and the panel both call
// that service so the two surfaces cannot disagree.
//
// # What the feature promises
//
//   - It is off until the renter turns it on (Settings.On, default false).
//   - Every file waits for an admin. There is no auto-approve.
//   - A person may send DailyCap files per UTC day, none over MaxMB.
//   - A person can be barred from uploading without being banned from the bot.
//   - Rejection is final: the file_id is cleared, so the row cannot be approved
//     later. The row stays so the log can say what happened.
package upload

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// Setting keys. They are runtime settings: a backup does not carry them, so a
// restore can never switch uploads on for a bot whose renter did not.
const (
	KeyOn       = "uploads.on"
	KeyDailyCap = "uploads.daily_cap"
	KeyMaxMB    = "uploads.max_mb"
)

// The defaults and the bounds the panel and the /uploads settings enforce.
const (
	DefaultDailyCap = 5
	DefaultMaxMB    = 50

	MinDailyCap = 1
	MaxDailyCap = 100
	MinMaxMB    = 1
	// MaxMaxMB is the most Telegram will send a bot by file_id (2000 MB).
	MaxMaxMB = 2000
)

// QueueMax is how many requests may wait at once. It is a constant, not a
// setting: its job is to stop storage growing without bound, and a setting
// could be raised to "unlimited". At the limit new uploads are refused.
const QueueMax = 500

// PingBelow is the queue length above which a new upload sends no message to
// the admins: the panel holds the queue, and a flood of pings is both noise and
// a way to trip Telegram's rate limit.
const PingBelow = 20

// PingMax bounds how many admins one upload tells.
const PingMax = 20

// Settings are the instance's three upload settings.
type Settings struct {
	On       bool
	DailyCap int
	MaxMB    int
}

// Defaults is what a fresh instance behaves as: off, 5 a day, 50 MB.
func Defaults() Settings { return Settings{On: false, DailyCap: DefaultDailyCap, MaxMB: DefaultMaxMB} }

// MaxBytes is the size cap in bytes.
func (s Settings) MaxBytes() int64 { return int64(s.MaxMB) * 1024 * 1024 }

// Validate says whether the settings are within bounds. The messages are fixed
// English sentences the panel translates.
func (s Settings) Validate() error {
	if s.DailyCap < MinDailyCap || s.DailyCap > MaxDailyCap {
		return fmt.Errorf("the daily limit is a whole number from %d to %d", MinDailyCap, MaxDailyCap)
	}
	if s.MaxMB < MinMaxMB || s.MaxMB > MaxMaxMB {
		return fmt.Errorf("the size limit is a whole number of megabytes from %d to %d", MinMaxMB, MaxMaxMB)
	}
	return nil
}

// FromValues reads the settings from raw stored values. A key never written, or
// damaged, reads as its default, and "on" only when it says so exactly.
func FromValues(m map[string]string) Settings {
	s := Defaults()
	s.On = m[KeyOn] == "1"
	if n, err := strconv.Atoi(strings.TrimSpace(m[KeyDailyCap])); err == nil && n >= MinDailyCap && n <= MaxDailyCap {
		s.DailyCap = n
	}
	if n, err := strconv.Atoi(strings.TrimSpace(m[KeyMaxMB])); err == nil && n >= MinMaxMB && n <= MaxMaxMB {
		s.MaxMB = n
	}
	return s
}

// Values is the settings as the rows to store.
func (s Settings) Values() map[string]string {
	on := "0"
	if s.On {
		on = "1"
	}
	return map[string]string{KeyOn: on, KeyDailyCap: strconv.Itoa(s.DailyCap), KeyMaxMB: strconv.Itoa(s.MaxMB)}
}

// Keys are the three setting keys.
func Keys() []string { return []string{KeyOn, KeyDailyCap, KeyMaxMB} }

// Day is the quota day of a moment: its UTC date. The clock is injected by the
// caller, so a test fixes the day without sleeping.
func Day(now time.Time) time.Time {
	y, m, d := now.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// SupportedKind says whether a user may send this kind. A sticker is not a file
// anyone shares by code, and it cannot carry a caption; everything else the
// bot can deliver is allowed.
func SupportedKind(k code.Kind) bool {
	switch k {
	case code.KindDocument, code.KindPhoto, code.KindVideo, code.KindAudio, code.KindVoice, code.KindAnimation, code.KindVideoNote:
		return true
	}
	return false
}

// Status is where a request is.
type Status string

// The three states. A request moves from pending to approved or rejected, once.
const (
	Pending  Status = "pending"
	Approved Status = "approved"
	Rejected Status = "rejected"
)

// Valid reports whether s is one of the three.
func (s Status) Valid() bool { return s == Pending || s == Approved || s == Rejected }

// The fixed rejection reasons. "" (no reason) is allowed too.
const (
	ReasonSpam          = "spam"
	ReasonInappropriate = "inappropriate"
	ReasonDuplicate     = "duplicate"
	ReasonOther         = "other"
)

// Reasons lists them, in the order the buttons show them.
func Reasons() []string {
	return []string{ReasonSpam, ReasonInappropriate, ReasonDuplicate, ReasonOther}
}

// ValidReason is true for "" and the four fixed reasons.
func ValidReason(r string) bool {
	if r == "" {
		return true
	}
	for _, x := range Reasons() {
		if r == x {
			return true
		}
	}
	return false
}

// ReasonLabel is what the uploader is told for a reason; "other" and "" say
// nothing more than "rejected".
func ReasonLabel(r string) string {
	switch r {
	case ReasonSpam:
		return "هرزنامه"
	case ReasonInappropriate:
		return "محتوای نامناسب"
	case ReasonDuplicate:
		return "تکراری"
	}
	return ""
}

// Request is one file a user sent, as the queue holds it.
type Request struct {
	ID         int64
	TelegramID int64
	// Name and Username are what Telegram told us at upload time; either may be
	// empty (a user without a username).
	Name     string
	Username string

	Kind             code.Kind
	FileID           string // cleared when rejected
	FileUniqueID     string
	TokenFingerprint string
	FileSize         int64
	Caption          string
	CaptionEntities  []code.Entity

	Status       Status
	RejectReason string
	CodeID       code.ID   // set when approved
	CodeSlug     code.Slug // set when approved
	DecidedBy    int64
	DecidedAt    time.Time
	CreatedAt    time.Time
}

// Ban is a person barred from uploading.
type Ban struct {
	TelegramID int64
	BannedBy   int64
	Reason     string
	CreatedAt  time.Time
}

// ApproveOptions is what an approval needs from its caller.
type ApproveOptions struct {
	// By is the admin deciding.
	By int64
	// Fingerprint is the running token's: a file received under another token
	// cannot be sent, so its approval is refused (ErrWrongToken).
	Fingerprint string
	// Prefix is the instance's code prefix for the generated slug.
	Prefix string
	Now    time.Time
}

// The ways a submission or a decision ends other than success. The store wraps
// them with context; test with errors.Is.
var (
	// ErrQuota: the person has used today's uploads.
	ErrQuota = errors.New("upload: the daily limit is used up")
	// ErrQueueFull: QueueMax requests are already waiting.
	ErrQueueFull = errors.New("upload: the approval queue is full")
	// ErrAlreadyDecided: another admin got there first; see DecidedError.
	ErrAlreadyDecided = errors.New("upload: this request was already decided")
	// ErrWrongToken: the file was received under another bot token.
	ErrWrongToken = errors.New("upload: the file belongs to another bot token")
	// ErrGone: the file is no longer there to be sent (rejected).
	ErrGone = errors.New("upload: the file was removed")
	// ErrUnavailable: this host wired no way to send the file (a preview).
	ErrUnavailable = errors.New("upload: sending files is not available")
)

// DecidedError carries the request as it stands, so the second admin can be
// told who decided it and how.
type DecidedError struct{ Request Request }

func (e *DecidedError) Error() string { return ErrAlreadyDecided.Error() }

// Is lets errors.Is(err, ErrAlreadyDecided) match.
func (e *DecidedError) Is(target error) bool { return target == ErrAlreadyDecided }

// Title is the code title an approved upload gets: the first line of the
// caption, shortened, else "" (the caller falls back to the slug).
func Title(caption string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(caption), "\n")
	line = strings.TrimSpace(line)
	if r := []rune(line); len(r) > 60 {
		return strings.TrimSpace(string(r[:60]))
	}
	return line
}
