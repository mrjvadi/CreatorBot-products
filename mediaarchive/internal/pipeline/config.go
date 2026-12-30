// Package pipeline turns source posts into catalog assets: read, classify,
// fetch (a bot flow when the post only links to a bot), metadata, publish.
//
// Every Telegram write (send, join, click, forward) is recorded as "in
// flight" before the call and cleared with its outcome. A write that fails in
// a way that leaves its fate unknown, or whose mark is found at recovery, is
// never repeated: the item is parked as uncertain and the operator is told
// once.
package pipeline

import (
	"context"
	"time"

	"github.com/mrjvadi/mediaarchive/internal/tg"
)

// Telegram is what the pipeline needs from an account.
type Telegram interface {
	ReadMessages(ctx context.Context, peer string, limit, offsetID, minID int) ([]tg.Message, error)
	GetMessage(ctx context.Context, peer string, id int) (tg.Message, error)
	WaitFor(ctx context.Context, peer string, afterID, seconds int) (*tg.Message, error)
	Send(ctx context.Context, peer, text string) (int, error)
	Join(ctx context.Context, target string) error
	Click(ctx context.Context, peer string, msgID int, text string) error
	Forward(ctx context.Context, from, to string, ids []int) ([]int, error)
}

// Config tunes the pipeline. Zero values take the defaults of Defaults.
type Config struct {
	// GroupChat is the central group files are forwarded to.
	GroupChat int64
	// PauseAfter failures in a row pause a source.
	PauseAfter int
	// MaxAttempts per item before it is parked as failed.
	MaxAttempts int
	// FlowTimeout is how long a bot flow may take in total.
	FlowTimeout time.Duration
	// ReadPage is how many posts one read asks for.
	ReadPage int
	// PollEvery is how often a source is checked for new posts.
	PollEvery time.Duration
	// WaitSeconds is one wait_for_message call (the daemon's budget is 20s).
	WaitSeconds int
	// Settle is how long to let a bot finish sending an album.
	Settle time.Duration
	// GlobalGap is the least time between two units of work on any source.
	GlobalGap time.Duration
	// Backoff is the base wait after a failed attempt (times the attempt).
	Backoff time.Duration
	// MaxJoins bounds the channels one flow may join.
	MaxJoins int
}

// Defaults fills what is unset.
func (c Config) Defaults() Config {
	set := func(d *time.Duration, v time.Duration) {
		if *d == 0 {
			*d = v
		}
	}
	setInt := func(n *int, v int) {
		if *n == 0 {
			*n = v
		}
	}
	setInt(&c.PauseAfter, 5)
	setInt(&c.MaxAttempts, 3)
	setInt(&c.ReadPage, 50)
	setInt(&c.WaitSeconds, 15)
	setInt(&c.MaxJoins, 5)
	set(&c.FlowTimeout, 4*time.Minute)
	set(&c.PollEvery, time.Minute)
	set(&c.Settle, 3*time.Second)
	set(&c.GlobalGap, 2*time.Second)
	set(&c.Backoff, 30*time.Second)
	return c
}

// Reasons recorded on items; the panel shows them as they are.
const (
	ReasonServiceMessage  = "service_message"
	ReasonNoFile          = "no_file_or_bot_link"
	ReasonLowConfidence   = "low_confidence"
	ReasonProtected       = "protected_content"
	ReasonFlowTimeout     = "flow_timeout"
	ReasonTooManyGates    = "too_many_gates"
	ReasonNoFileFromBot   = "no_file_from_bot"
	ReasonJoinRefused     = "join_refused_by_policy"
	ReasonSameFile        = "same_file"
	ReasonSameEpisode     = "same_episode"
	ReasonUncertainPrefix = "write_uncertain:"
)
