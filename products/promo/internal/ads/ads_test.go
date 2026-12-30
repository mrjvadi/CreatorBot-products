package ads_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/promo/internal/ads"
)

const (
	botA = "aaaaaaaaaaaaaaaaaaaaaaaaaa"
	botB = "bbbbbbbbbbbbbbbbbbbbbbbbbb"
	botC = "cccccccccccccccccccccccccc"
)

func spec() ads.Spec {
	return ads.Spec{ChatID: -100, Title: "News", URL: "https://t.me/news", Target: ads.Target{Kind: ads.TargetAll}}
}

func TestAnAdWithoutALabelGetsTheDefaultOne(t *testing.T) {
	s, err := spec().Normalize()
	if err != nil || s.Label != "عضویت در News" || s.Style != ads.StyleDefault {
		t.Fatal(s, err)
	}
}

func TestEveryRefusedFieldIsNamed(t *testing.T) {
	cases := map[string]func(*ads.Spec){
		"title":            func(s *ads.Spec) { s.Title = "  " },
		"url":              func(s *ads.Spec) { s.URL = "http://t.me/x" },
		"chat_id":          func(s *ads.Spec) { s.ChatID = 5 },
		"label":            func(s *ads.Spec) { s.Label = strings.Repeat("ک", 65) },
		"style":            func(s *ads.Spec) { s.Style = "red" },
		"mandatory":        func(s *ads.Spec) { s.ChatID, s.Mandatory = 0, true },
		"windows":          func(s *ads.Spec) { s.Windows = []linkv1.Window{{Days: 0, From: 1, To: 2}} },
		"windows ":         func(s *ads.Spec) { s.Windows = []linkv1.Window{{Days: 1, From: 0, To: 1440}} },
		"dates":            func(s *ads.Spec) { s.StartsMs, s.EndsMs = 2000, 1000 },
		"priority":         func(s *ads.Spec) { s.Priority = 101 },
		"stop_after_joins": func(s *ads.Spec) { s.StopAfterJoins = -1 },
		"target":           func(s *ads.Spec) { s.Target = ads.Target{Kind: ads.TargetTags} },
		"target ":          func(s *ads.Spec) { s.Target = ads.Target{Kind: ads.TargetBots, Bots: []string{"nope"}} },
		"target  ":         func(s *ads.Spec) { s.Target = ads.Target{Kind: ads.TargetAll, Bots: []string{botA}} },
	}
	for field, mut := range cases {
		s := spec()
		mut(&s)
		_, err := s.Normalize()
		var fe *ads.FieldError
		if !errors.Is(err, ads.ErrInvalid) || !errors.As(err, &fe) || fe.Field != strings.TrimSpace(field) {
			t.Errorf("%q: %v", field, err)
		}
	}
}

func TestTargetListsAreDeduplicatedAndOrdered(t *testing.T) {
	s := spec()
	s.Target = ads.Target{Kind: ads.TargetBots, Bots: []string{botB, botA, botB}}
	n, err := s.Normalize()
	if err != nil || len(n.Target.Bots) != 2 || n.Target.Bots[0] != botA {
		t.Fatal(n.Target, err)
	}
}

func TestAnInviteNameFitsTelegramAndIsStable(t *testing.T) {
	n := ads.InviteName(2147483647, 2147483647)
	if len(n) > linkv1.MaxInviteName || !linkv1.ValidInviteName(n) || n != ads.InviteName(2147483647, 2147483647) {
		t.Fatal(n)
	}
}

var bots = []ads.Consumer{{Address: botA, Tags: []int32{1}}, {Address: botB, Tags: []int32{2}}, {Address: botC}}

func TestATargetReachesAllTaggedOrChosenBots(t *testing.T) {
	cases := map[string]struct {
		t    ads.Target
		want []string
	}{
		"all":        {ads.Target{Kind: ads.TargetAll}, []string{botA, botB, botC}},
		"one tag":    {ads.Target{Kind: ads.TargetTags, Tags: []int32{2}}, []string{botB}},
		"two tags":   {ads.Target{Kind: ads.TargetTags, Tags: []int32{1, 2}}, []string{botA, botB}},
		"no bot has": {ads.Target{Kind: ads.TargetTags, Tags: []int32{9}}, []string{}},
		"chosen":     {ads.Target{Kind: ads.TargetBots, Bots: []string{botC, "unpaired"}}, []string{botC}},
	}
	for name, c := range cases {
		got := ads.Resolve(c.t, bots)
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func ad(id int32, state ads.State, mod func(*ads.Ad)) ads.Ad {
	s, _ := spec().Normalize()
	a := ads.Ad{ID: id, Spec: s, State: state, Version: 1}
	if mod != nil {
		mod(&a)
	}
	return a
}

var now = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

func TestAPlanHoldsOnlyRunningAdsThatReachTheBot(t *testing.T) {
	list := []ads.Ad{
		ad(1, ads.Active, nil),
		ad(2, ads.Paused, nil),
		ad(3, ads.Draft, nil),
		ad(4, ads.Ended, nil),
		ad(5, ads.Active, func(a *ads.Ad) { a.Target = ads.Target{Kind: ads.TargetBots, Bots: []string{botB}} }),
		ad(6, ads.Active, func(a *ads.Ad) { a.EndsMs = now.UnixMilli() - 1 }),
		ad(7, ads.Active, func(a *ads.Ad) { a.StartsMs = now.UnixMilli() + 1000 }), // scheduled: kept, the bot waits for it
	}
	p := ads.BuildPlan(list, bots[0], nil, now.UnixMilli(), 5)
	var ids []int64
	for _, b := range p.Buttons {
		ids = append(ids, b.ID)
	}
	if len(ids) != 2 || ids[0] != 1 || ids[1] != 7 {
		t.Fatal(ids)
	}
	if err := (linkv1.Plan{Rev: p.Rev, Buttons: p.Buttons}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestAPlanIsOrderedByPriorityThenId(t *testing.T) {
	list := []ads.Ad{ad(1, ads.Active, nil), ad(2, ads.Active, func(a *ads.Ad) { a.Priority = 9 }), ad(3, ads.Active, nil)}
	p := ads.BuildPlan(list, bots[0], nil, now.UnixMilli(), 5)
	if p.Buttons[0].ID != 2 || p.Buttons[1].ID != 1 || p.Buttons[2].ID != 3 {
		t.Fatal(p.Buttons)
	}
}

func TestTheBotsOwnInviteLinkReplacesThePlainOne(t *testing.T) {
	inv := ads.Invites{{Ad: 1, Bot: botA}: "https://t.me/+abc"}
	list := []ads.Ad{ad(1, ads.Active, nil)}
	a := ads.BuildPlan(list, bots[0], inv, now.UnixMilli(), 5)
	b := ads.BuildPlan(list, bots[1], inv, now.UnixMilli(), 5)
	if a.Buttons[0].URL != "https://t.me/+abc" || b.Buttons[0].URL != "https://t.me/news" {
		t.Fatal(a.Buttons[0].URL, b.Buttons[0].URL)
	}
}

func TestTheRevChangesWithAnythingVisibleAndWithNothingElse(t *testing.T) {
	base := []ads.Ad{ad(1, ads.Active, nil)}
	rev := func(mod func(*ads.Ad)) int64 {
		l := []ads.Ad{ad(1, ads.Active, mod)}
		return ads.BuildPlan(l, bots[0], nil, now.UnixMilli(), 5).Rev
	}
	same := ads.BuildPlan(base, bots[0], nil, now.UnixMilli()+999999, 5).Rev
	if same != rev(nil) || rev(nil) <= 0 {
		t.Fatal("the same plan must have the same positive rev")
	}
	for name, mod := range map[string]func(*ads.Ad){
		"label":    func(a *ads.Ad) { a.Label = "x" },
		"url":      func(a *ads.Ad) { a.URL = "https://t.me/other" },
		"style":    func(a *ads.Ad) { a.Style = ads.StylePrimary },
		"priority": func(a *ads.Ad) { a.Priority = 3 },
		"window":   func(a *ads.Ad) { a.Windows = []linkv1.Window{{Days: 1, From: 1, To: 2}} },
		"ends":     func(a *ads.Ad) { a.EndsMs = now.UnixMilli() + 5 },
		"mand":     func(a *ads.Ad) { a.Mandatory = true },
	} {
		if rev(mod) == rev(nil) {
			t.Errorf("%s did not change the rev", name)
		}
	}
	if ads.BuildPlan(nil, bots[0], nil, 0, 5).Rev == rev(nil) {
		t.Error("an empty plan shares a rev with a full one")
	}
}

func TestTheOwnersCapTravelsInThePlanAndChangesItsRev(t *testing.T) {
	list := []ads.Ad{ad(1, ads.Active, nil), ad(2, ads.Active, nil)}
	three := ads.BuildPlan(list, bots[0], nil, now.UnixMilli(), 3)
	four := ads.BuildPlan(list, bots[0], nil, now.UnixMilli(), 4)
	if three.MaxButtons != 3 || four.MaxButtons != 4 || three.Rev == four.Rev || len(three.Buttons) != 2 {
		t.Fatal(three, four)
	}
}

func TestACapOfZeroMeansNoAdButtonsAtAll(t *testing.T) {
	list := []ads.Ad{ad(1, ads.Active, nil)}
	p := ads.BuildPlan(list, bots[0], nil, now.UnixMilli(), 0)
	if len(p.Buttons) != 0 || p.MaxButtons != 0 || p.Rev <= 0 {
		t.Fatal(p)
	}
}

func TestAPlanNeverHoldsMoreThanTheWireAllows(t *testing.T) {
	var list []ads.Ad
	for i := int32(1); i <= linkv1.MaxPlanButtons+5; i++ {
		list = append(list, ad(i, ads.Active, nil))
	}
	if n := len(ads.BuildPlan(list, bots[0], nil, now.UnixMilli(), 5).Buttons); n != linkv1.MaxPlanButtons {
		t.Fatal(n)
	}
}

func TestPausingAndEndingWorkOnlyWhereTheyApply(t *testing.T) {
	cases := []struct {
		from  ads.State
		act   ads.Action
		to    ads.State
		fails bool
	}{
		{ads.Draft, ads.Resume, ads.Active, false},
		{ads.Paused, ads.Resume, ads.Active, false},
		{ads.Active, ads.Pause, ads.Paused, false},
		{ads.Active, ads.End, ads.Ended, false},
		{ads.Paused, ads.End, ads.Ended, false},
		{ads.Draft, ads.End, ads.Ended, false},
		{ads.Active, ads.Resume, ads.Active, true},
		{ads.Draft, ads.Pause, ads.Draft, true},
		{ads.Ended, ads.Resume, ads.Ended, true},
		{ads.Ended, ads.End, ads.Ended, true},
	}
	for _, c := range cases {
		got, reason, err := ads.Apply(c.from, c.act, 0, 1)
		if (err != nil) != c.fails || got != c.to || (!c.fails && c.to == ads.Ended && reason != ads.EndManual) {
			t.Errorf("%s %s: %s %s %v", c.from, c.act, got, reason, err)
		}
	}
}

func TestAnAdPastItsEndDateCannotBeStarted(t *testing.T) {
	_, _, err := ads.Apply(ads.Paused, ads.Resume, 1000, 2000)
	if !errors.Is(err, ads.ErrExpired) {
		t.Fatal(err)
	}
}

func TestTheScheduleIsTheKitsOwnWindowsAndDates(t *testing.T) {
	// 2026-12-12 is a Saturday; 10:00 UTC is 13:30 in Tehran.
	night := ad(1, ads.Active, func(a *ads.Ad) { a.Windows = []linkv1.Window{{Days: 0x7f, From: 20 * 60, To: 2 * 60}} })
	day := ad(2, ads.Active, func(a *ads.Ad) { a.Windows = []linkv1.Window{{Days: 0x7f, From: 8 * 60, To: 22 * 60}} })
	future := ad(3, ads.Active, func(a *ads.Ad) { a.StartsMs = now.UnixMilli() + 3600_000 })
	paused := ad(4, ads.Paused, nil)
	if night.ShownAt(now) || !day.ShownAt(now) || future.ShownAt(now) || paused.ShownAt(now) {
		t.Fatal("wrong on/off at 13:30 Tehran")
	}
	if !night.ShownAt(now.Add(8 * time.Hour)) { // 21:30 Tehran
		t.Fatal("the night window is not on at 21:30")
	}
	ch := ads.NextChanges([]ads.Ad{night, day, future, paused}, now, 2)
	if len(ch) != 2 || !ch[0].At.Before(ch[1].At) || ch[0].AdID != 3 && ch[0].AdID != 1 && ch[0].AdID != 2 {
		t.Fatal(ch)
	}
	for _, c := range ch {
		if c.AdID == 4 {
			t.Fatal("a paused ad has no next change")
		}
	}
}
