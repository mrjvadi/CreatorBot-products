// Package postimport brings a range of a channel's posts in, one post at a
// time, as a job that survives a restart. A bot cannot read history, so each
// post is forwarded and read from what Telegram answers.
package postimport

import (
	"errors"
	"time"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// MaxPosts is the most message ids one job may cover.
const MaxPosts = 200

// State is where a job is.
type State string

// The states of a job.
const (
	Running   State = "running"
	Done      State = "done"
	Cancelled State = "cancelled"
	Failed    State = "failed"
)

// Mode is how the posts become codes.
type Mode string

// The modes: every file in one code, or one code per post (an album is one).
const (
	ModeOne  Mode = "one"
	ModeEach Mode = "each"
)

// Valid reports a known mode.
func (m Mode) Valid() bool { return m == ModeOne || m == ModeEach }

// Reason says why a job was refused or stopped.
type Reason string

// The reasons. They are stable: the panel and the bot word them.
const (
	ReasonNone         Reason = ""
	ReasonNotAChannel  Reason = "not_a_channel"
	ReasonBotNotAdmin  Reason = "bot_not_admin"
	ReasonUserNotAdmin Reason = "user_not_admin"
	ReasonProtected    Reason = "protected"
	ReasonLostAccess   Reason = "lost_access"
	ReasonUnreachable  Reason = "unreachable"
	ReasonNoPermission Reason = "no_permission"
)

// Job is one import.
type Job struct {
	ID     int64
	UserID int64 // who asked; also their private chat
	Source string
	// ChatID and Title are what Source resolved to (0 until checked).
	ChatID      int64
	Title       string
	First, Last int64
	Next        int64
	Mode        Mode
	State       State
	Reason      Reason
	Found       int // posts that carried a file
	Skipped     int
	Failed      int
	Codes       int
	Attempts    int
	NextRun     time.Time
	ProgressMsg int64
	Reported    bool
	CreatedAt   time.Time
}

// Total is how many message ids the job was asked for.
func (j Job) Total() int { return int(j.Last - j.First + 1) }

// Read is how many of them have been read.
func (j Job) Read() int { return int(min(max(j.Next-j.First, 0), j.Last-j.First+1)) }

// Imported is how many posts ended in a code: nothing until the job is done.
func (j Job) Imported() int {
	if j.State != Done {
		return 0
	}
	return j.Found
}

// ErrRange reports a range that cannot be imported.
var ErrRange = errors.New("postimport: the first post must not be after the last, and at most 200 ids")

// CheckRange applies the limits of a job.
func CheckRange(first, last int64) error {
	if first < 1 || last < first || last-first >= MaxPosts {
		return ErrRange
	}
	return nil
}

// Outcome is what reading one post gave.
type Outcome string

// The outcomes: a file, nothing to import, or an error on this post only.
const (
	OutcomeItem    Outcome = "item"
	OutcomeSkipped Outcome = "skipped"
	OutcomeFailed  Outcome = "failed"
)

// Post is one message id of the range, as read.
type Post struct {
	ID      int64
	Outcome Outcome
	Item    *code.Item
	Album   string // media_group_id, when Telegram says
	Class   string // which album kinds it can share: visual, document, audio
	Date    int64  // when the original was posted
}

// maxAlbum is the most messages Telegram puts in one album.
const maxAlbum = 10

// sameAlbum reports that cur continues prev's album. A forwarded single
// message may come without a media_group_id, so posts of kinds that can share
// an album, one id apart and posted in the same second, count as one too.
func sameAlbum(prev, cur Post) bool {
	if prev.Album != "" || cur.Album != "" {
		return prev.Album == cur.Album
	}
	return prev.Class != "" && prev.Class == cur.Class && prev.Date != 0 && prev.Date == cur.Date && cur.ID == prev.ID+1
}

// Albums splits the posts that carry a file into posts as a person sees them.
func Albums(posts []Post) [][]Post {
	var out [][]Post
	for _, p := range posts {
		if p.Outcome != OutcomeItem {
			continue
		}
		if n := len(out); n > 0 && len(out[n-1]) < maxAlbum && sameAlbum(out[n-1][len(out[n-1])-1], p) {
			out[n-1] = append(out[n-1], p)
			continue
		}
		out = append(out, []Post{p})
	}
	return out
}
