package bot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

func TestAPausedBroadcastWaitsAndGoesOnAfterTheLastPerson(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	for _, u := range []int64{601, 602} {
		r.say(u, "hello")
	}
	bc, err := r.st.CreateBroadcast(ctx, store.Broadcast{Text: "later", CreatedBy: owner})
	if err != nil {
		t.Fatal(err)
	}
	previousRun(t, r.st, bc.ID, 1)
	if err := r.st.PauseBroadcast(ctx, bc.ID); err != nil {
		t.Fatal(err)
	}
	r.tg.reset()
	r.bot.RunOneBroadcast(ctx)
	if row, _ := r.st.Broadcast(ctx, bc.ID); len(r.tg.out) != 0 || row.Status != store.BroadcastPaused {
		t.Fatalf("a paused broadcast sent: %v %+v", r.tg.out, row)
	}
	if err := r.st.ResumeBroadcast(ctx, bc.ID); err != nil {
		t.Fatal(err)
	}
	r.bot.RunOneBroadcast(ctx)
	if len(r.tg.out) == 0 || r.tg.out[0].chat != 602 {
		t.Fatalf("resume: %v", r.tg.out)
	}
}

func TestTheBroadcastSwitchStopsNewAndRunningOnes(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.say(601, "hello")
	bc, err := r.st.CreateBroadcast(ctx, store.Broadcast{Text: "queued", CreatedBy: owner})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.st.SetSetting(ctx, broadcastSwitch(), "0"); err != nil {
		t.Fatal(err)
	}
	r.tg.reset()
	r.bot.RunOneBroadcast(ctx)
	if len(r.tg.out) != 0 {
		t.Fatalf("sent while off: %v", r.tg.out)
	}
	r.say(owner, "/bc text hello")
	if got := r.tg.last().text; !strings.Contains(got, "خاموش") {
		t.Fatalf("answer while off: %q", got)
	}
	// It stays queued and goes out when the switch is back on.
	if err := r.st.SetSetting(ctx, broadcastSwitch(), "1"); err != nil {
		t.Fatal(err)
	}
	r.tg.reset()
	r.bot.RunOneBroadcast(ctx)
	if row, _ := r.st.Broadcast(ctx, bc.ID); row.Status != store.BroadcastDone {
		t.Fatalf("after turning on: %+v", row)
	}
}

func broadcastSwitch() string {
	f, _ := switches.Catalogue.Find(switches.Broadcast)
	return f.SettingKey()
}
