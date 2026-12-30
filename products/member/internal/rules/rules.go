// Package rules holds the member bot's decisions as pure functions: what
// answer a verdict becomes, when a join request is forgotten, what counts as
// a join or a leave. No clock, network or database in here, so every rule of
// the spec can be proven by a table.
package rules

import (
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/membercheck"

	"github.com/mrjvadi/products/kit/channels"
)

// Numbers of the spec that more than one package needs.
const (
	// MemberTTL: how long "is a member" is believed.
	MemberTTL = 10 * time.Minute
	// AbsentTTL: how long "is not a member" is believed. Short, because the
	// person may join a moment later.
	AbsentTTL = 30 * time.Second
	// RequestKeep: a join request that was never answered is forgotten after this.
	RequestKeep = 30 * 24 * time.Hour
	// TelegramPerSecond: getChatMember calls per second, all chats together.
	TelegramPerSecond = 20
)

// Decide turns the membership verdict and what is known about a join request
// into the answer a peer gets. Unknown never passes; a pending request passes
// only when the channel accepts requests.
func Decide(v membercheck.Verdict, hasRequest, acceptsRequests bool) (state linkv1.State, pass bool) {
	switch v {
	case membercheck.In:
		return linkv1.StateMember, true
	case membercheck.Out:
		if hasRequest {
			return linkv1.StateRequested, acceptsRequests
		}
		return linkv1.StateAbsent, false
	}
	return linkv1.StateUnknown, false
}

// Change is what a chat_member update means for the daily counters.
type Change int

// The three meanings of a standing change.
const (
	NoChange Change = iota
	Joined
	Left
)

// Classify says whether old -> next is a join, a leave or neither. A change
// between two "in" statuses (member to administrator) is neither.
func Classify(old, next membercheck.Status) Change {
	switch {
	case !old.InChat() && next.InChat():
		return Joined
	case old.InChat() && !next.InChat():
		return Left
	}
	return NoChange
}

// ForgetsRequest reports whether a user now having this status ends their
// join request: they got in, or are gone. "left" is not in the list for a
// status seen by a check, because a user with a pending request is "left" to
// Telegram; the event of becoming left is.
func ForgetsRequest(next membercheck.Status) bool {
	return next.InChat() || next == membercheck.StatusKicked
}

// ForgetsRequestOnEvent is ForgetsRequest for a chat_member update, where
// reaching "left" (the user withdrew or left) also ends the request.
func ForgetsRequestOnEvent(next membercheck.Status) bool {
	return ForgetsRequest(next) || next == membercheck.StatusLeft
}

// RequestExpired reports whether a request made at 'at' is forgotten by now.
func RequestExpired(at, now time.Time) bool { return !now.Before(at.Add(RequestKeep)) }

// Standing is what the bot's own chat membership means for serving a channel.
type Standing = channels.Standing

// Reasons a channel is lost.
const (
	ReasonRemoved       = channels.ReasonRemoved
	ReasonNotAdmin      = channels.ReasonNotAdmin
	ReasonNoInviteRight = channels.ReasonNoInviteRight
)

// Need is what this bot cannot work without in a channel.
const Need = channels.NeedInvite

// StandingOf judges the bot's own status in a chat: it must be an
// administrator (or the creator) with the right to invite users.
func StandingOf(status string, canInvite bool) Standing {
	return channels.StandingOf(status, channels.Rights{InviteUsers: canInvite}, Need)
}
