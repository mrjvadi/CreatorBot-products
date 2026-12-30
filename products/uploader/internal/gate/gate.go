// Package gate decides whether a user gets a code.
//
// It is the one place that answers "would this user receive this file", and it
// answers from evidence rather than by looking anything up: the bot collects
// membership from Telegram, the store counts prior deliveries and verifies the
// password, and this package is handed the results. That is what makes the
// decision testable without either (UP-07).
//
// # The order the gates are checked in is not arbitrary
//
//  1. enabled, expired — cheap, and nothing else matters if these fail.
//  2. membership — before the password, so someone outside the channel
//     never gets to attempt a password at all. Every gate that comes before
//     the password gate shrinks the set of people who can brute-force it.
//  3. entitlement — same reason.
//  4. password.
//  5. the download limit — last, because it is the only gate that costs a
//     database read, and there is no point paying for it when an earlier
//     gate already refused.
package gate

import (
	"time"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// Reason says why a user was refused, in a form the bot can turn into the right
// message and the right next step.
type Reason string

const (
	// ReasonOK — deliver.
	ReasonOK Reason = "ok"

	// ReasonDisabled — the admin turned the code off.
	ReasonDisabled Reason = "disabled"

	// ReasonExpired — the code's expiry has passed.
	ReasonExpired Reason = "expired"

	// ReasonEmpty — the code has nothing to deliver yet.
	ReasonEmpty Reason = "empty"

	// ReasonJoinRequired — the user must join the chats in Verdict.JoinChats.
	ReasonJoinRequired Reason = "join_required"

	// ReasonEntitlementRequired — the user does not hold the entitlement the
	// code names. What that entitlement costs, or how to get it, is not this
	// bot's business to say (UP-01).
	ReasonEntitlementRequired Reason = "entitlement_required"

	// ReasonSeriesRequired — the code is an episode of a paid series and the
	// user holds neither the series nor this episode.
	ReasonSeriesRequired Reason = "series_required"

	// ReasonPasswordRequired — the code has a password and this user has not
	// yet given it. The bot should ask.
	ReasonPasswordRequired Reason = "password_required"

	// ReasonPasswordLocked — this user has failed the password too often and
	// must wait until Verdict.LockedUntil.
	ReasonPasswordLocked Reason = "password_locked"

	// ReasonLimitReached — the user has redeemed this code as many times as
	// it allows.
	ReasonLimitReached Reason = "limit_reached"

	// ReasonWrongToken — the code's files belong to a different bot token
	// and cannot be delivered by this one. An admin problem, not a user one.
	ReasonWrongToken Reason = "wrong_token"
)

// Evidence is what the caller has found out about this user and this code.
//
// Anything not collected is treated as not satisfied. A missing membership
// answer is "not a member"; an unverified password is "not given". The gate
// never assumes in the user's favour.
type Evidence struct {
	Now time.Time

	// Member reports, for each chat the caller checked, whether the user is
	// in it. A chat the code requires that is absent here counts as not
	// joined.
	Member map[int64]bool

	// Sponsored lists chats the platform requires on this instance, on top of
	// whatever the code requires. They come from the ads system, signed, and
	// are checked exactly like the renter's own chats — the user sees no
	// difference, and the gate makes none.
	Sponsored []int64

	// Optional lists chats the renter offers but does not require (Lane C,
	// optional locks). They are reported back in Verdict.Optional for the bot
	// to show as buttons and never stop a delivery, whether the user is in
	// them or not.
	Optional []int64

	// Deliveries is how many times this user has already redeemed this code.
	Deliveries int

	// PasswordVerified is true only after the store has checked a password
	// this user gave, atomically, and found it right.
	PasswordVerified bool

	// PasswordLockedUntil is set when the store found the user locked out.
	PasswordLockedUntil time.Time

	// Entitled is true when the platform said this user holds the code's
	// entitlement. Irrelevant for free codes.
	Entitled bool

	// SeriesLocked is true when the code is an episode of a paid series (the
	// series provider found it) and the user holds neither the whole series nor
	// this episode. Irrelevant for every other code.
	SeriesLocked bool

	// TokenFingerprint is the fingerprint of the token this bot is running
	// with, for the file_id check.
	TokenFingerprint string
}

// Verdict is the decision and what to do about it.
type Verdict struct {
	Allowed bool
	Reason  Reason

	// JoinChats lists the chats still to be joined, when Reason is
	// ReasonJoinRequired. All of them, not the first, so the user is shown
	// one list rather than discovering them one at a time.
	JoinChats []int64

	// Optional lists the optional chats the user is not in, for the bot to
	// show as extra buttons. Set on a refusal for missing membership and on an
	// allowed verdict; it never changes the outcome.
	Optional []int64

	// LockedUntil is when a password lockout ends, when Reason is
	// ReasonPasswordLocked.
	LockedUntil time.Time

	// AutoDeleteAfter is carried through so the bot delivering the code
	// knows what it promised, without looking the code up again.
	AutoDeleteAfter time.Duration
}

// Decide answers whether the user gets the code.
func Decide(c code.Code, ev Evidence) Verdict {
	deny := func(r Reason) Verdict { return Verdict{Reason: r} }

	switch {
	case !c.Enabled:
		return deny(ReasonDisabled)
	case c.IsExpired(ev.Now):
		return deny(ReasonExpired)
	case c.IsEmpty():
		return deny(ReasonEmpty)
	}

	// The token check is an admin problem, but it is checked before asking
	// the user to do anything: making someone join three channels and type a
	// password for a file that then cannot be sent is worse than telling them
	// plainly that the file is unavailable.
	if err := c.DeliverableWith(ev.TokenFingerprint); err != nil {
		return deny(ReasonWrongToken)
	}

	// The renter's chats first, then the platform's, each once. Order is what
	// the user sees the buttons in; the renter's own channel goes on top of
	// the one they did not choose.
	var missing []int64
	seen := make(map[int64]bool, len(c.Gates.RequireMembership)+len(ev.Sponsored))
	for _, chat := range append(append([]int64(nil), c.Gates.RequireMembership...), ev.Sponsored...) {
		if seen[chat] {
			continue
		}
		seen[chat] = true
		if !ev.Member[chat] {
			missing = append(missing, chat)
		}
	}
	optional := optionalMissing(ev, seen)
	if len(missing) > 0 {
		v := deny(ReasonJoinRequired)
		v.JoinChats = missing
		v.Optional = optional
		return v
	}

	if c.Gates.Entitlement != "" && !ev.Entitled {
		return deny(ReasonEntitlementRequired)
	}

	if ev.SeriesLocked {
		return deny(ReasonSeriesRequired)
	}

	if c.Gates.HasPassword() {
		if !ev.PasswordLockedUntil.IsZero() && ev.Now.Before(ev.PasswordLockedUntil) {
			v := deny(ReasonPasswordLocked)
			v.LockedUntil = ev.PasswordLockedUntil
			return v
		}
		if !ev.PasswordVerified {
			return deny(ReasonPasswordRequired)
		}
	}

	if c.Gates.MaxDownloadsPerUser > 0 && ev.Deliveries >= c.Gates.MaxDownloadsPerUser {
		return deny(ReasonLimitReached)
	}

	return Verdict{Allowed: true, Reason: ReasonOK, AutoDeleteAfter: c.Gates.AutoDeleteAfter, Optional: optional}
}

// optionalMissing is the optional chats the user is not in. A chat that is
// also required (by the code or the platform) is not optional; it is already
// accounted for in required.
func optionalMissing(ev Evidence, required map[int64]bool) []int64 {
	var out []int64
	listed := map[int64]bool{}
	for _, chat := range ev.Optional {
		if required[chat] || listed[chat] || ev.Member[chat] {
			continue
		}
		listed[chat] = true
		out = append(out, chat)
	}
	return out
}

// ── lockout policy ─────────────────────────────────────────────────────────

// FreeAttempts is how many wrong passwords a user gets before lockouts start.
// Small, because a code's password is typically short — a four-digit PIN has
// ten thousand possibilities, and an attacker who gets a hundred free tries
// has already covered one percent of them.
const FreeAttempts = 3

// MaxLockout caps how long a lockout grows to.
const MaxLockout = 24 * time.Hour

// Lockout returns how long a user is locked out after the given number of
// consecutive failures. Zero means not locked.
//
// It doubles from one minute: 1m, 2m, 4m, ... capped at MaxLockout. The
// doubling is what makes an online guess hopeless — after ten failures the
// user has been locked out for a cumulative seventeen minutes and the next
// lockout is over an hour. A fixed delay, however long, is just a rate.
func Lockout(failures int) time.Duration {
	if failures <= FreeAttempts {
		return 0
	}
	d := time.Minute
	for i := FreeAttempts + 1; i < failures; i++ {
		d *= 2
		if d >= MaxLockout {
			return MaxLockout
		}
	}
	return d
}
