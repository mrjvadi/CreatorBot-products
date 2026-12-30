package jobs

import (
	"context"
	"time"

	"github.com/mrjvadi/products/promo/internal/banner"
)

// Reservation states.
const (
	Planned   = "planned"   // jobs exist, nothing posted yet
	Live      = "live"      // the main post is up
	Closed    = "done"      // ran its course
	CutShort  = "cut"       // closed early (window end, pause, end, lost channel)
	Cancelled = "cancelled" // never posted
	Failed    = "failed"    // could not be posted
)

// Reservation is one send of one banner in one channel and how far it got.
type Reservation struct {
	ID         int64
	Campaign   int32
	Banner     int32
	Chat       int64
	At, End    time.Time
	State      string
	Main       int64   // the main post's message id once posted
	ReplyIndex int     // the reply on display, -1 for none
	Live       []int64 // messages visible now: the main post and at most one reply
	Posted     []int64 // every message this send ever made
	Pinned     int64
}

// Progress is what a step changes in a reservation: the fields replace, except
// NewPosted which is added to the posted ones.
type Progress struct {
	State      string
	Main       int64
	ReplyIndex int
	Live       []int64
	NewPosted  []int64
	Pinned     int64
	// EndFlight clears the in-flight mark without a new message (an uncertain
	// step given up). A save with NewPosted clears it too.
	EndFlight bool
}

// Flight is the answer to "may this step create a message now".
type Flight int

// The answers of BeginFlight.
const (
	FlightGo        Flight = iota // marked; go ahead
	FlightUncertain               // this very job already started the step and never reported: do not post again
	FlightBusy                    // another job holds the mark; try again shortly
)

// Locked is a reservation held for one step, so two jobs of the same send
// cannot interleave.
type Locked interface {
	Get() Reservation
	Save(ctx context.Context, p Progress) error
}

// LiveRes is a banner on display in a channel, for the keep-last rule.
type LiveRes struct {
	Reservation int64
	Chat        int64
	Banner      banner.Banner
	Live        []int64
	Posted      []int64
}

// AsLive is the rule's view of it.
func (l LiveRes) AsLive() banner.Live {
	return banner.Live{LiveIDs: l.Live, Posted: l.Posted, Banner: l.Banner}
}
