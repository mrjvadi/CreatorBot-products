// Package banner is the planning of banners in channels, as pure functions:
// when a campaign shows a banner in a channel, how long each reply stays,
// where a running cycle is cut, which channel a campaign reaches, and what a
// post by someone else does to a banner that wants to stay last. No clock,
// network or database in here: time is a parameter and randomness is a
// function the caller passes, so every rule is a table.
package banner

import (
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/channels"
)

// Order is how a campaign chooses the banner of the next slot.
type Order string

// The two orders.
const (
	// Rotate changes the banner every Rotation minutes of the window.
	Rotate Order = "rotate"
	// Random picks one, never repeating before every banner was shown.
	Random Order = "random"
)

// Button is a link button under a banner or under a channel's other posts.
type Button struct {
	Text string `json:"text"`
	URL  string `json:"url"`
	// Style is Telegram's button colour: "", primary, success or danger.
	Style string `json:"style,omitempty"`
	// Icon is the id of a custom emoji shown on the button.
	Icon string `json:"icon_custom_emoji_id,omitempty"`
}

// Reply is a message that sits under the main post for Duration, then gives
// way to the next one (in repeat mode Duration is not used: the repeat period
// decides).
type Reply struct {
	Message  int64
	Duration time.Duration
	// Content is the reply as the admin sent it; zero when unknown.
	Content Content
}

// ReplyMode is how a banner's replies are shown.
type ReplyMode string

// The two modes.
const (
	// Sequential shows each reply for its own minutes, deleted when the next
	// one comes.
	Sequential ReplyMode = "sequential"
	// Repeat posts the whole reply set again every period while the banner is
	// up; each repeat replaces the previous one.
	Repeat ReplyMode = "repeat"
)

// Banner is a main post and its sequential replies, copied from messages the
// admin sent to the bot.
type Banner struct {
	ID             int32
	Name           string
	Source         int64 // the admin's chat with the bot
	Main           int64 // message id there
	Replies        []Reply
	KeepAsLast     bool
	Pin            bool
	DeletePrevious bool // on a keep-last repost, delete the earlier copy
	Buttons        [][]Button

	// Lifetime is how long the banner stays when it is shorter than its cycle;
	// 0 means it stays for the whole cycle.
	Lifetime time.Duration
	// ReplyMode is how the replies are shown; the zero value is Sequential.
	ReplyMode ReplyMode
	// RepeatEvery is the period of the repeats (Repeat mode only).
	RepeatEvery time.Duration
	// RepeatDelete deletes each repeat of the replies this long after it was
	// posted; 0 keeps it until the next repeat replaces it.
	RepeatDelete time.Duration
	// Premium asks for the source's custom emoji to be kept; it only works
	// when the bot can post them (see internal/premium).
	Premium bool
	// Content is the main post as the admin sent it; zero when unknown.
	Content Content
}

// Campaign is when and how banners are shown. Windows are in Tehran time; no
// windows means all day.
type Campaign struct {
	ID          int32
	Windows     []linkv1.Window
	Interval    time.Duration // between the starts of two cycles in one channel
	Order       Order
	Rotation    time.Duration // Rotate: how long a banner holds the window; 0 = never changes
	DeleteAfter time.Duration // hard cap on one cycle; 0 = none
	EndAt       time.Time     // zero = none
	MinMembers  int
	BannerIDs   []int32 // in the admin's order
}

// Step is one reply of a cycle at its moment.
type Step struct {
	Index int
	At    time.Time
}

// Cycle is what one send of one banner does over time.
type Cycle struct {
	Start time.Time
	// Steps are the replies that fit before End, in order. The first comes
	// right after the main post.
	Steps []Step
	// End is when the cycle closes.
	End time.Time
	// Next is the earliest start of the following cycle in the same channel:
	// one interval later, and not before a cycle that ran long has ended.
	Next time.Time
	// Delete says closing deletes the live messages; otherwise they stay.
	Delete bool
	// Repeat says Steps are the repeats of the reply set (each replaces the
	// one before), not one reply after another.
	Repeat bool
	// Every is the period of the repeats.
	Every time.Duration
	// Cut says End was brought forward by the end of the window or of the
	// campaign, not by the banner's own timing.
	Cut bool
}

// Need is what the bot must be allowed to do in a channel to run banners
// there: post, edit (which is also what pinning asks of a channel) and delete.
const Need = channels.NeedPost | channels.NeedEdit | channels.NeedDelete
