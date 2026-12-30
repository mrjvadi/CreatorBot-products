package banner

import (
	"fmt"
	"time"
)

// What the repeats may cost Telegram. A repeat of R replies is R copies and
// R deletes; one chat takes about 18 calls a minute, and the rest of the
// banner's work needs room, so repeats get 12 of them. Across the bot the
// limit is 20 calls a second; repeats get half of the minute's worth.
const (
	RepeatCallsPerChatMinute = 12
	RepeatCallsGlobalMinute  = 600
	// MaxRepeatEvery is a day.
	MaxRepeatEvery = 1440
	// maxPreviewRepeats bounds the repeats listed for one cycle.
	maxPreviewRepeats = 1440
	maxSpread         = 30 * time.Second
)

// IsRepeat reports whether the banner repeats its replies.
func (b Banner) IsRepeat() bool { return b.ReplyMode == Repeat && len(b.Replies) > 0 }

// MinRepeatEvery is the shortest period a set of n replies may repeat at
// without taking more than its share of one chat's calls.
func MinRepeatEvery(n int) time.Duration {
	mins := (n + RepeatCallsPerChatMinute/2 - 1) / (RepeatCallsPerChatMinute / 2)
	return time.Duration(max(mins, 1)) * time.Minute
}

// EffectiveEvery is the period the banner really repeats at: what was asked,
// raised to the shortest the budget allows (replies may have been added after
// the period was chosen).
func EffectiveEvery(b Banner) time.Duration {
	return max(b.RepeatEvery, MinRepeatEvery(len(b.Replies)), time.Minute)
}

// RepeatLoad is the Telegram calls a minute one channel gets from the banner's
// repeats.
func RepeatLoad(b Banner) float64 {
	if !b.IsRepeat() {
		return 0
	}
	return float64(2*len(b.Replies)) / EffectiveEvery(b).Minutes()
}

// OverBudget says the repeats of running campaigns ask for more calls than the
// bot may spend on them.
type OverBudget struct {
	Load, Budget float64
}

func (e *OverBudget) Error() string {
	return fmt.Sprintf("banner: repeats need %.0f calls a minute, the budget is %.0f", e.Load, e.Budget)
}

// CampaignLoad is the calls a minute a campaign's repeats put on Telegram when
// its busiest banner runs in every channel it reaches.
func CampaignLoad(c Campaign, bs map[int32]Banner, channels int) float64 {
	var worst float64
	for _, id := range c.BannerIDs {
		worst = max(worst, RepeatLoad(bs[id]))
	}
	return worst * float64(channels)
}

// FitBudget adds loads in order and says which of them no longer fit: the
// loads that come first keep their place. refused[i] is true when loads[i]
// would take the total over the budget.
func FitBudget(loads []float64) (refused []bool, total float64) {
	refused = make([]bool, len(loads))
	for i, l := range loads {
		if total+l > RepeatCallsGlobalMinute {
			refused[i] = true
			continue
		}
		total += l
	}
	return refused, total
}

// RepeatStride splits a job's argument into the repeat number and the reply
// inside it: arg = repeat*RepeatStride + reply. One job per reply keeps the
// rate limiter's one-message-a-second gap between the copies of a set.
const RepeatStride = 32

// RepeatArg is the job argument of reply i of repeat k.
func RepeatArg(k, i int) int64 { return int64(k)*RepeatStride + int64(i) }

// SplitRepeat is the repeat number and the reply index of a job argument.
func SplitRepeat(arg int64) (k, i int) { return int(arg / RepeatStride), int(arg % RepeatStride) }

// Spread is a small, stable shift of a channel's repeats (1 to 30 s, and
// under a quarter of the period) so that channels on the same period do not
// all call Telegram in the same second. It is the same every time it is asked.
func Spread(chat int64, every time.Duration) time.Duration {
	span := min(maxSpread, every/4)
	secs := int64(span / time.Second)
	if secs < 1 {
		return time.Second
	}
	if chat < 0 {
		chat = -chat
	}
	return time.Duration(chat%secs+1) * time.Second
}

// RepeatAt is when repeat number k of a send that started at start runs in chat.
func RepeatAt(start time.Time, chat int64, every time.Duration, k int) time.Time {
	return start.Add(time.Duration(k)*every + Spread(chat, every))
}

// LifetimeFits reports whether the banner's own stay fits the campaign's cycle.
func LifetimeFits(c Campaign, b Banner) bool {
	return c.DeleteAfter <= 0 || b.Lifetime <= c.DeleteAfter
}

// CheckLifetime refuses a banner whose stay is longer than the campaign's
// cycle: the campaign would delete it first, which is not what the banner says.
func CheckLifetime(c Campaign, b Banner) error {
	if !LifetimeFits(c, b) {
		return &FieldError{"lifetime_minutes", "longer than the campaign's cycle"}
	}
	return nil
}

// repeatSteps lists the repeats that start before end, at most maxPreviewRepeats.
func repeatSteps(every time.Duration, start, end time.Time) []Step {
	var out []Step
	for k := 0; len(out) < maxPreviewRepeats; k++ {
		at := start.Add(time.Duration(k) * every)
		if !at.Before(end) {
			break
		}
		out = append(out, Step{Index: k, At: at})
	}
	return out
}
