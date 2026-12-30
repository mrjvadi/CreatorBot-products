package banner_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mrjvadi/products/promo/internal/banner"
)

func cycleOf(c banner.Campaign, b banner.Banner) banner.Cycle {
	return banner.PlanCycle(c, b, at(10, 0))
}

func repeating(everyMin, replies int) banner.Banner {
	b := plain(1)
	b.ReplyMode, b.RepeatEvery = banner.Repeat, min(everyMin)
	for i := range replies {
		b.Replies = append(b.Replies, banner.Reply{Message: int64(10 + i), Duration: min(1)})
	}
	return b
}

func TestABannerWithItsOwnLifetimeEndsBeforeTheCyclesDeleteAfter(t *testing.T) {
	c := banner.Campaign{Interval: min(60), DeleteAfter: min(30)}
	b := plain(1)
	b.Lifetime = min(10)
	cy := cycleOf(c, b)
	if !cy.End.Equal(at(10, 10)) || !cy.Delete || cy.Cut {
		t.Fatalf("lifetime 10 in a 30 minute cycle: %+v", cy)
	}
	if !cy.Next.Equal(at(11, 0)) {
		t.Fatal("the next cycle still follows one interval later:", cy.Next)
	}
}

func TestABannerThatStaysTheFullCycleLastsUntilDeleteAfter(t *testing.T) {
	cy := cycleOf(banner.Campaign{Interval: min(60), DeleteAfter: min(30)}, plain(1))
	if !cy.End.Equal(at(10, 30)) || !cy.Delete {
		t.Fatalf("%+v", cy)
	}
}

func TestALifetimeLongerThanTheCyclesCapIsCappedAndRefusedByTheCheck(t *testing.T) {
	c := banner.Campaign{Interval: min(60), DeleteAfter: min(30)}
	b := plain(1)
	b.Lifetime = min(45)
	if cy := cycleOf(c, b); !cy.End.Equal(at(10, 30)) {
		t.Fatal("the planner never outlives the campaign's cycle:", cy.End)
	}
	var f *banner.FieldError
	if err := banner.CheckLifetime(c, b); !errors.As(err, &f) || f.Field != "lifetime_minutes" {
		t.Fatal("the editor must be told:", err)
	}
	b.Lifetime = min(30)
	if err := banner.CheckLifetime(c, b); err != nil {
		t.Fatal("equal to the cycle is fine:", err)
	}
	if err := banner.CheckLifetime(banner.Campaign{Interval: min(60)}, b); err != nil {
		t.Fatal("a campaign with no cap has no cycle to outlive:", err)
	}
}

func TestARepeatListsOneStepEveryPeriodUntilTheBannerIsGone(t *testing.T) {
	b := repeating(5, 2)
	b.Lifetime = min(20)
	cy := cycleOf(banner.Campaign{Interval: min(60)}, b)
	if !cy.Repeat || cy.Every != min(5) || len(cy.Steps) != 4 {
		t.Fatalf("%+v", cy)
	}
	for i, s := range cy.Steps {
		if s.Index != i || !s.At.Equal(at(10, 5*i)) {
			t.Fatalf("step %d: %+v", i, s)
		}
	}
	if !cy.End.Equal(at(10, 20)) {
		t.Fatal(cy.End)
	}
}

func TestARepeatIsCutWithTheEndOfTheWindow(t *testing.T) {
	cy := cycleOf(banner.Campaign{Interval: min(60), Windows: win(10, 11)}, repeating(10, 1))
	if !cy.Delete || !cy.End.Equal(at(11, 0)) || len(cy.Steps) != 6 {
		t.Fatalf("%+v", cy)
	}
}

func TestRepliesNeverSetTheLengthOfARepeatingCycle(t *testing.T) {
	b := repeating(5, 2)
	b.Replies[0].Duration = min(500)
	cy := cycleOf(banner.Campaign{Interval: min(60)}, b)
	if !cy.End.Equal(at(11, 0)) || cy.Delete {
		t.Fatal("replies are repeated, not timed one by one:", cy.End, cy.Delete)
	}
}

func TestARepeatNeverAsksMoreOfOneChatThanItsShare(t *testing.T) {
	cases := []struct{ replies, want int }{{1, 1}, {6, 1}, {7, 2}, {12, 2}, {20, 4}}
	for _, tc := range cases {
		if got := banner.MinRepeatEvery(tc.replies); got != min(tc.want) {
			t.Errorf("%d replies: %v, want %d min", tc.replies, got, tc.want)
		}
	}
	b := repeating(1, 12)
	if banner.EffectiveEvery(b) != min(2) {
		t.Fatal("a period below the share is raised:", banner.EffectiveEvery(b))
	}
	if load := banner.RepeatLoad(b); load > banner.RepeatCallsPerChatMinute {
		t.Fatal("load", load)
	}
}

func TestTheLoadsThatDoNotFitTheGlobalBudgetAreRefusedLastFirst(t *testing.T) {
	refused, total := banner.FitBudget([]float64{400, 400, 100, 200})
	want := []bool{false, true, false, true}
	for i := range want {
		if refused[i] != want[i] {
			t.Fatalf("refused %v, want %v", refused, want)
		}
	}
	if total != 500 {
		t.Fatal("only what was admitted counts:", total)
	}
}

func TestTheSpreadOfAChannelIsStableAndInsideItsPeriod(t *testing.T) {
	for _, every := range []time.Duration{min(1), min(5), min(60)} {
		for chat := int64(-1001); chat > -1060; chat-- {
			s := banner.Spread(chat, every)
			if s != banner.Spread(chat, every) || s < time.Second || s > 30*time.Second || s >= every {
				t.Fatalf("chat %d every %v: %v", chat, every, s)
			}
		}
	}
	a, b := banner.Spread(-1001, min(5)), banner.Spread(-1002, min(5))
	if a == b {
		t.Fatal("neighbouring channels should not share a second")
	}
}

func TestSpecModesAreDefaultedAndChecked(t *testing.T) {
	ok, err := banner.Spec{Name: "x"}.Normalize()
	if err != nil || !ok.StayFullCycle || ok.ReplyMode != banner.Sequential || ok.RepeatEvery != 0 {
		t.Fatalf("defaults: %+v %v", ok, err)
	}
	got, err := banner.Spec{Name: "x", StayFullCycle: true, LifetimeMinutes: 9, ReplyMode: banner.Sequential, RepeatEvery: 7}.Normalize()
	if err != nil || got.LifetimeMinutes != 0 || got.RepeatEvery != 0 {
		t.Fatalf("a full-cycle stay and a sequential banner carry no minutes: %+v %v", got, err)
	}
	bad := map[string]banner.Spec{
		"lifetime_minutes":      {Name: "x", LifetimeMinutes: 10081},
		"reply_mode":            {Name: "x", ReplyMode: "spiral"},
		"repeat_every_minutes":  {Name: "x", ReplyMode: banner.Repeat, RepeatEvery: 0},
		"repeat_delete_minutes": {Name: "x", ReplyMode: banner.Repeat, RepeatEvery: 5, RepeatDelete: -1},
	}
	for field, sp := range bad {
		var f *banner.FieldError
		if _, err := sp.Normalize(); !errors.As(err, &f) || f.Field != field {
			t.Errorf("%s: %v", field, err)
		}
	}
	long := banner.Spec{Name: "x", ReplyMode: banner.Repeat, RepeatEvery: 1441}
	if _, err := long.Normalize(); err == nil {
		t.Error("a repeat longer than a day")
	}
	many := banner.Spec{Name: "x", ReplyMode: banner.Repeat, RepeatEvery: 1}
	for i := range 12 {
		many.Replies = append(many.Replies, banner.ReplySpec{Message: int64(i + 1), Minutes: 1})
	}
	var f *banner.FieldError
	if _, err := many.Normalize(); !errors.As(err, &f) || f.Field != "repeat_every_minutes" {
		t.Error("twelve replies every minute exceed the chat's share:", err)
	}
}

func TestPremiumEmojiGoOutOnlyWhenAskedForAndPossible(t *testing.T) {
	with := banner.Content{Text: "hi 👍", Entities: []banner.Entity{{Type: "bold", Length: 2}, {Type: banner.CustomEmoji, Offset: 3, Length: 2, CustomEmojiID: "1"}}}
	without := banner.Content{Text: "hi", Entities: []banner.Entity{{Type: "bold", Length: 2}}}
	cases := []struct {
		name            string
		c               banner.Content
		wanted, capable bool
		rebuild         bool
	}{
		{"asked and capable: copy keeps them", with, true, true, false},
		{"asked but the bot cannot: normal emoji", with, true, false, true},
		{"not asked: normal emoji", with, false, true, true},
		{"nothing to strip", without, false, false, false},
	}
	for _, tc := range cases {
		if got := banner.NeedsRebuild(tc.c, tc.wanted, tc.capable); got != tc.rebuild {
			t.Errorf("%s: %v", tc.name, got)
		}
	}
	plainOut := with.WithoutCustomEmoji()
	if plainOut.Text != with.Text || len(plainOut.Entities) != 1 || plainOut.Entities[0].Type != "bold" || plainOut.HasCustomEmoji() {
		t.Fatalf("the text and the other formatting stay: %+v", plainOut)
	}
}
