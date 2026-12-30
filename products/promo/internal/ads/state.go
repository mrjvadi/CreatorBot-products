package ads

import (
	"errors"
	"fmt"
)

// State is where an ad is in its life.
type State string

// The four states.
const (
	Draft  State = "draft"
	Active State = "active"
	Paused State = "paused"
	Ended  State = "ended"
)

// EndReason says why an ad ended.
type EndReason string

// The reasons.
const (
	EndNone   EndReason = ""
	EndDate   EndReason = "date"
	EndJoins  EndReason = "joins"
	EndManual EndReason = "manual"
	// EndViews is read, never stored: the row says manual and views_reached.
	EndViews EndReason = "views"
)

// Action is a change of state the editor asks for.
type Action string

// The actions.
const (
	Resume Action = "resume" // draft or paused -> active
	Pause  Action = "pause"  // active -> paused
	End    Action = "end"    // anything but ended -> ended (manual)
)

// PlanDelay is how long a pause or an end may take to reach a bot: its next
// pull of the plan.
const PlanDelaySeconds = 60

// ErrBadTransition: the action does not apply to the state the ad is in.
var ErrBadTransition = errors.New("ads: that change does not apply to this state")

// ErrExpired: the ad's end date has passed, so it cannot be started.
var ErrExpired = errors.New("ads: the end date has passed")

// Apply decides the state after action. nowMs is the clock in unix ms and
// endsMs the ad's end date: an ad whose end has passed cannot be resumed.
func Apply(s State, a Action, endsMs, nowMs int64) (State, EndReason, error) {
	switch {
	case a == Resume && (s == Draft || s == Paused):
		if endsMs > 0 && endsMs <= nowMs {
			return s, EndNone, ErrExpired
		}
		return Active, EndNone, nil
	case a == Pause && s == Active:
		return Paused, EndNone, nil
	case a == End && s != Ended:
		return Ended, EndManual, nil
	}
	return s, EndNone, fmt.Errorf("%w: %s on %s", ErrBadTransition, a, s)
}

// Editable reports whether the ad's content may still be changed.
func (s State) Editable() bool { return s != Ended }

// Ad is a stored ad.
type Ad struct {
	ID int32
	Spec
	State       State
	EndedReason EndReason
	// Version is bumped by every change; an editor that saves with an older
	// one is refused (B7).
	Version   int64
	CreatedBy int64
}

// EndedByDate reports whether a running ad has passed its end date.
func (a Ad) EndedByDate(nowMs int64) bool {
	return (a.State == Active || a.State == Paused) && a.EndsMs > 0 && a.EndsMs <= nowMs
}
