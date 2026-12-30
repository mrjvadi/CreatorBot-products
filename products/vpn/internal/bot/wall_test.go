package bot_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/membership"
	"github.com/mrjvadi/products/vpn/internal/bot"
	"github.com/mrjvadi/products/vpn/internal/switches"
)

// channel is one locked channel whose members are the users in the map.
type channel struct {
	in    map[int64]bool
	broke bool
}

func (c *channel) Check(_ context.Context, _, user int64) membership.Result {
	switch {
	case c.broke:
		return membership.Result{Verdict: membership.Unknown}
	case c.in[user]:
		return membership.Result{Verdict: membership.In}
	}
	return membership.Result{Verdict: membership.Out}
}

// wallRig is a shop with one locked channel. whole says the lock covers the
// whole bot.
func wallRig(t *testing.T, whole bool) (*rig, *channel) {
	t.Helper()
	r := newRig(t)
	ch := &channel{in: map[int64]bool{}}
	lock := &bot.ForceJoin{Members: ch,
		Locks: func(context.Context) ([]forcejoin.Lock, error) {
			return []forcejoin.Lock{{ID: 1, Kind: forcejoin.KindChat, Mode: forcejoin.Mandatory, ChatID: -100, Title: "خبر",
				URL: "https://t.me/news", Active: true}}, nil
		},
		On: func(_ context.Context, key string) bool { return key == switches.ForceJoin || whole }}
	b, err := bot.New(r.tg, r.st, r.sales, bot.Config{Username: "my_vpn_bot", ForceJoin: lock}, func() time.Time { return r.now }, nil)
	if err != nil {
		t.Fatal(err)
	}
	r.b = b
	return r, ch
}

func walled(m *shown) bool { return len(find2(m, "fj")) == 1 }

func TestTheWallStopsEverythingButWhatWasPaidForAndSupport(t *testing.T) {
	r, ch := wallRig(t, true)
	for _, ask := range []func(){
		func() { r.say(cust, "/start") },
		func() { r.say(cust, "/buy") },
		func() { r.say(cust, "hello") },
		func() { r.press(cust, "b:l") },
		func() { r.press(cust, "tr") },
		func() { r.press(cust, "cu:1") },
		func() { r.press(cust, "h") },
		func() { r.press(cust, "f") },
		func() { r.press(cust, "rf") },
	} {
		ask()
		if !walled(r.tg.last(cust)) {
			t.Fatalf("passed: %q", r.tg.text(cust))
		}
	}
	for _, open := range []func(){
		func() { r.say(cust, "/services") },
		func() { r.say(cust, "/support") },
		func() { r.say(cust, "/wallet") },
		func() { r.press(cust, "m:l:0") },
		func() { r.press(cust, "m:r:999") },
		func() { r.press(cust, "s") },
		func() { r.press(cust, "w:h") },
		func() { r.press(cust, "y:b:999") },
		func() { r.photo(cust, "p", "pu") },
	} {
		open()
		if walled(r.tg.last(cust)) {
			t.Fatalf("locked: %q", r.tg.text(cust))
		}
	}
	r.say(owner, "/start")
	if walled(r.tg.last(owner)) {
		t.Fatal("an admin is never locked")
	}

	// the wall has the channel, «joined», services and support
	r.press(cust, "b:l")
	m := r.tg.last(cust)
	if m.kb.InlineKeyboard[0][0].URL != "https://t.me/news" || len(find2(m, "m:l:0")) != 1 || len(find2(m, "s")) != 1 {
		t.Fatalf("wall buttons: %+v", m.kb.InlineKeyboard)
	}
	r.press(cust, "fj")
	if !walled(r.tg.last(cust)) || !strings.Contains(r.tg.text(cust), "هنوز") {
		t.Fatalf("not joined: %q", r.tg.text(cust))
	}
	ch.in[cust] = true
	r.press(cust, "fj")
	if walled(r.tg.last(cust)) || len(find2(r.tg.last(cust), "b:p:")) == 0 {
		t.Fatalf("«joined» must carry on with buying: %q %v", r.tg.text(cust), buttons(r.tg.last(cust)))
	}
}

func TestAWallForBuyingOnlyLeavesTheRestOpen(t *testing.T) {
	r, _ := wallRig(t, false)
	r.say(cust, "/start")
	if walled(r.tg.last(cust)) {
		t.Fatal("home locked in the buying scope")
	}
	r.press(cust, "b:l")
	if !walled(r.tg.last(cust)) {
		t.Fatalf("buying open: %q", r.tg.text(cust))
	}
	// «joined» without joining opens nothing, by button or by command
	r.press(cust, "fj")
	if !walled(r.tg.last(cust)) {
		t.Fatalf("a press opened buying: %q", r.tg.text(cust))
	}
	r.say(cust, "/buy")
	r.press(cust, "fj")
	if !walled(r.tg.last(cust)) {
		t.Fatalf("/buy opened buying: %q", r.tg.text(cust))
	}
}

func TestAChannelNobodyCanCheckNeverOpensAndTellsTheAdmins(t *testing.T) {
	r, ch := wallRig(t, true)
	ch.broke = true
	before := len(r.tg.to(owner))
	r.say(cust, "/start")
	r.say(cust, "/start")
	if !walled(r.tg.last(cust)) {
		t.Fatal("an unknown answer opened the lock")
	}
	got := r.tg.to(owner)[before:]
	if len(got) != 1 || !strings.Contains(got[0].text, "خبر") {
		t.Fatalf("%d notices", len(got))
	}
}
