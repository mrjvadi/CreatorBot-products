package ads

import (
	"crypto/sha256"
	"encoding/binary"
	"slices"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
)

// Consumer is one connected bot: its address and the tags it carries.
type Consumer struct {
	Address string
	Tags    []int32
}

// Reaches reports whether the ad's target includes the consumer.
func (t Target) Reaches(c Consumer) bool {
	switch t.Kind {
	case TargetAll:
		return true
	case TargetTags:
		return slices.ContainsFunc(c.Tags, func(id int32) bool { return slices.Contains(t.Tags, id) })
	case TargetBots:
		return slices.Contains(t.Bots, c.Address)
	}
	return false
}

// Resolve is the set of bot addresses an ad reaches among the connected bots,
// in the order given.
func Resolve(t Target, all []Consumer) []string {
	out := []string{}
	for _, c := range all {
		if t.Reaches(c) {
			out = append(out, c.Address)
		}
	}
	return out
}

// Invites maps (ad id, bot address) to the named invite link, when there is one.
type Invites map[InviteKey]string

// InviteKey names one invite.
type InviteKey struct {
	Ad  int32
	Bot string
}

// Plan is what one connected bot is told to show.
type Plan struct {
	Rev     int64
	Buttons []linkv1.PlanButton
	// MaxButtons is the owner's cap per bot, told to the bot (0: no cap).
	MaxButtons int
}

// BuildPlan resolves the ads for one consumer: only ads that are active, not
// past their end date, and that reach it; a button leads to the bot's own
// named invite link when there is one. They come ordered by priority (higher
// first) then id. The bot evaluates windows and dates itself on every
// request, so those are passed on, not applied. maxButtons is the owner's cap
// per bot: it is told to the bot, which applies it to what is active at that
// moment; 0 means the owner wants no ad buttons at all, so the plan is empty.
// Rev is a hash of the cap and the buttons.
func BuildPlan(ads []Ad, c Consumer, inv Invites, nowMs int64, maxButtons int) Plan {
	buttons := []linkv1.PlanButton{}
	if maxButtons <= 0 {
		return Plan{Rev: revOf(buttons, 0), Buttons: buttons}
	}
	for _, a := range ads {
		if a.State != Active || (a.EndsMs > 0 && a.EndsMs <= nowMs) || !a.Target.Reaches(c) {
			continue
		}
		buttons = append(buttons, button(a, inv[InviteKey{a.ID, c.Address}]))
	}
	slices.SortFunc(buttons, func(x, y linkv1.PlanButton) int {
		if x.Priority != y.Priority {
			return y.Priority - x.Priority
		}
		return int(x.ID - y.ID)
	})
	if len(buttons) > linkv1.MaxPlanButtons {
		buttons = buttons[:linkv1.MaxPlanButtons]
	}
	return Plan{Rev: revOf(buttons, maxButtons), Buttons: buttons, MaxButtons: maxButtons}
}

func button(a Ad, invite string) linkv1.PlanButton {
	url := a.URL
	if invite != "" {
		url = invite
	}
	style := string(a.Style)
	if a.Style == StyleDefault {
		style = linkv1.StyleDefault
	}
	ws := a.Windows
	if ws == nil {
		ws = []linkv1.Window{}
	}
	return linkv1.PlanButton{ID: int64(a.ID), ChatID: a.ChatID, Title: a.Label, URL: url, Style: style,
		Mandatory: a.Mandatory, Priority: a.Priority, Windows: ws, StartsAt: a.StartsMs, EndsAt: a.EndsMs}
}

// revOf hashes the cap and the buttons into a positive number: the same plan always gives
// the same rev, any visible difference gives another.
func revOf(bs []linkv1.PlanButton, maxButtons int) int64 {
	h := sha256.New()
	put := func(s string) { _, _ = h.Write([]byte(s)); _, _ = h.Write([]byte{0}) }
	num := func(n int64) { _ = binary.Write(h, binary.BigEndian, n) }
	num(int64(maxButtons))
	for _, b := range bs {
		num(b.ID)
		num(b.ChatID)
		put(b.Title)
		put(b.URL)
		put(b.Style)
		if b.Mandatory {
			num(1)
		} else {
			num(0)
		}
		num(int64(b.Priority))
		num(b.StartsAt)
		num(b.EndsAt)
		for _, w := range b.Windows {
			num(int64(w.Days)<<32 | int64(w.From)<<16 | int64(w.To))
		}
		num(-1)
	}
	sum := h.Sum(nil)
	rev := int64(binary.BigEndian.Uint32(sum[:4]))<<31 | int64(binary.BigEndian.Uint32(sum[4:8])>>1)
	if rev == 0 {
		rev = 1
	}
	return rev
}
