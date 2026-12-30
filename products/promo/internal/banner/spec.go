package banner

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
)

// Limits of what an admin may enter.
const (
	MaxName       = 64
	MaxMinutes    = 10080 // a week
	MaxReplies    = 20
	maxWindows    = 8
	maxDayMinutes = 24 * 60
)

// ReplySpec is a reply as the admin gives it: the message the bot received
// and how many minutes it stays.
type ReplySpec struct {
	Message int64 `json:"message_id"`
	Minutes int   `json:"minutes"`
	// Content is what the admin sent; empty when the editor does not know it
	// (the store then keeps what it has).
	Content Content `json:"-"`
}

// Spec is what an admin sets on a banner besides where its content is.
type Spec struct {
	Name           string
	KeepAsLast     bool
	Pin            bool
	DeletePrevious bool
	Buttons        [][]Button
	Replies        []ReplySpec
	// StayFullCycle keeps the banner up for the whole cycle; otherwise it is
	// deleted after LifetimeMinutes. Zero minutes means the whole cycle.
	StayFullCycle   bool
	LifetimeMinutes int
	// ReplyMode is Sequential (the default) or Repeat; a repeat posts the
	// replies again every RepeatEvery minutes and removes each copy after
	// RepeatDelete minutes (0: when the next repeat comes).
	ReplyMode    ReplyMode
	RepeatEvery  int
	RepeatDelete int
	Premium      bool
	// Content is the main post as the admin sent it, set at creation.
	Content Content
}

func cleanName(s string) (string, *FieldError) {
	s = strings.TrimSpace(s)
	if n := utf8.RuneCountInString(s); n < 1 || n > MaxName {
		return "", &FieldError{"name", "1 to 64 characters"}
	}
	return s, nil
}

// Normalize trims and checks a banner spec.
func (s Spec) Normalize() (Spec, error) {
	name, ferr := cleanName(s.Name)
	if ferr != nil {
		return s, ferr
	}
	s.Name = name
	if s.Buttons == nil {
		s.Buttons = [][]Button{}
	}
	if err := ValidateButtons(s.Buttons); err != nil {
		return s, err
	}
	if len(s.Replies) > MaxReplies {
		return s, &FieldError{"replies", "too many"}
	}
	for _, r := range s.Replies {
		if r.Message <= 0 || r.Minutes < 1 || r.Minutes > MaxMinutes {
			return s, &FieldError{"replies", "each reply needs a message and 1 to 10080 minutes"}
		}
	}
	return s.normalizeModes()
}

// normalizeModes defaults and checks how long the banner stays and how its
// replies are shown.
func (s Spec) normalizeModes() (Spec, error) {
	if s.LifetimeMinutes == 0 {
		s.StayFullCycle = true
	}
	if s.StayFullCycle {
		s.LifetimeMinutes = 0
	} else if s.LifetimeMinutes < 1 || s.LifetimeMinutes > MaxMinutes {
		return s, &FieldError{"lifetime_minutes", "1 to 10080"}
	}
	switch s.ReplyMode {
	case "", Sequential:
		s.ReplyMode, s.RepeatEvery, s.RepeatDelete = Sequential, 0, 0
	case Repeat:
		return s.normalizeRepeat()
	default:
		return s, &FieldError{"reply_mode", "sequential or repeat"}
	}
	return s, nil
}

func (s Spec) normalizeRepeat() (Spec, error) {
	if s.RepeatEvery < 1 || s.RepeatEvery > MaxRepeatEvery {
		return s, &FieldError{"repeat_every_minutes", "1 to 1440"}
	}
	if s.RepeatDelete < 0 || s.RepeatDelete > MaxMinutes {
		return s, &FieldError{"repeat_delete_minutes", "0 to 10080"}
	}
	if least := MinRepeatEvery(len(s.Replies)); time.Duration(s.RepeatEvery)*time.Minute < least {
		return s, &FieldError{"repeat_every_minutes", fmt.Sprintf("at least %d minutes for %d replies", int(least/time.Minute), len(s.Replies))}
	}
	return s, nil
}

// CampaignSpec is what an admin sets on a campaign.
type CampaignSpec struct {
	Name            string
	Windows         []linkv1.Window
	IntervalMinutes int
	Order           Order
	RotationMinutes int
	DeleteAfterMins int
	StartAt         time.Time // zero: at once
	EndAt           time.Time // zero: none
	MaxSends        int       // 0: no limit
	MinMembers      int
	Banners         []int32 // in order
	Tags            []int32
	Chats           []int64
}

// maxSends bounds a campaign's send limit.
const maxSends = 1_000_000

// Normalize trims, defaults and checks a campaign spec: the interval defaults
// to an hour and the order to rotation.
func (s CampaignSpec) Normalize() (CampaignSpec, error) {
	name, ferr := cleanName(s.Name)
	if ferr != nil {
		return s, ferr
	}
	s.Name = name
	if s.IntervalMinutes == 0 {
		s.IntervalMinutes = 60
	}
	if s.Order == "" {
		s.Order = Rotate
	}
	if err := s.checkNumbers(); err != nil {
		return s, err
	}
	if s.Windows == nil {
		s.Windows = []linkv1.Window{}
	}
	if err := validWindows(s.Windows); err != nil {
		return s, err
	}
	s.Banners, s.Tags, s.Chats = dedupe(s.Banners), dedupe(s.Tags), dedupe(s.Chats)
	return s, nil
}

func (s CampaignSpec) checkNumbers() error {
	switch {
	case s.IntervalMinutes < 1 || s.IntervalMinutes > MaxMinutes:
		return &FieldError{"interval_minutes", "1 to 10080"}
	case s.Order != Rotate && s.Order != Random:
		return &FieldError{"order", "rotate or random"}
	case s.RotationMinutes < 0 || s.RotationMinutes > MaxMinutes:
		return &FieldError{"rotation_minutes", "0 to 10080"}
	case s.DeleteAfterMins < 0 || s.DeleteAfterMins > MaxMinutes:
		return &FieldError{"delete_after_minutes", "0 to 10080"}
	}
	return s.checkLimits()
}

// checkLimits are what ends a campaign or keeps a channel out of it.
func (s CampaignSpec) checkLimits() error {
	switch {
	case s.MinMembers < 0:
		return &FieldError{"min_member_count", "0 or more"}
	case s.MaxSends < 0 || s.MaxSends > maxSends:
		return &FieldError{"max_sends", "0 to 1000000"}
	case !s.StartAt.IsZero() && !s.EndAt.IsZero() && !s.EndAt.After(s.StartAt):
		return &FieldError{"start_at", "before the end date"}
	}
	return nil
}

func validWindows(ws []linkv1.Window) error {
	if len(ws) > maxWindows {
		return &FieldError{"windows", "too many"}
	}
	for _, w := range ws {
		if w.Days <= 0 || w.Days > 0x7f || w.From < 0 || w.From >= maxDayMinutes || w.To < 0 || w.To >= maxDayMinutes {
			return &FieldError{"windows", "days 1 to 127, minutes 0 to 1439"}
		}
	}
	return nil
}

func dedupe[T comparable](in []T) []T {
	var out []T
	for _, v := range in {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// State is where a campaign is in its life.
type State string

// The states of a campaign.
const (
	Draft   State = "draft"
	Running State = "running"
	Paused  State = "paused"
	Ended   State = "ended"
)

// EndReason says why a campaign ended.
type EndReason string

// Reasons.
const (
	ByDate   EndReason = "date"
	ByHand   EndReason = "manual"
	NotEnded EndReason = ""
)

// Action is what an admin does to a campaign's state.
type Action string

// The actions. Resume also starts a draft.
const (
	Resume Action = "resume"
	Pause  Action = "pause"
	End    Action = "end"
)

// ErrBadTransition is an action the state does not allow.
var ErrBadTransition = errors.New("banner: the campaign cannot do that now")

// Apply moves a campaign to its next state.
func Apply(cur State, act Action) (State, EndReason, error) {
	switch {
	case cur == Ended:
		return cur, ByHand, ErrBadTransition
	case act == Resume && (cur == Draft || cur == Paused):
		return Running, NotEnded, nil
	case act == Pause && cur == Running:
		return Paused, NotEnded, nil
	case act == End:
		return Ended, ByHand, nil
	}
	return cur, NotEnded, ErrBadTransition
}
