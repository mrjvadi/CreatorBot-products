package app_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/channel-post/internal/app"
	"github.com/mrjvadi/products/channel-post/internal/domain"
)

// TestInstanceIsolation is the mandatory two-instance test: instance B
// must not see, use, or affect anything belonging to instance A, even
// when it knows A's ids.
func TestInstanceIsolation(t *testing.T) {
	f := newFixture(domain.PlanBusiness)
	ctx := context.Background()
	chA := f.setup(t, "inst-a", 1)
	chB := f.setup(t, "inst-b", 2)

	// Same chat id in both instances is fine; rows stay separate.
	if chA.ID == chB.ID && len(f.svc.Store.Channels("inst-a")) != 1 {
		t.Fatal("channel lists leaked")
	}
	if got := f.svc.Store.Channels("inst-b"); len(got) != 1 || got[0].InstanceID != "inst-b" {
		t.Fatalf("inst-b channels=%+v", got)
	}

	// A's content/template/inbox are invisible to B.
	cA, err := f.svc.CreateContent(ctx, "inst-a", 1, domain.Content{Text: "محتوای الف"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Store.Content("inst-b", cA.ID); err == nil {
		t.Fatal("cross-instance content read succeeded")
	}
	tplA, err := f.svc.SaveTemplate(ctx, "inst-a", 1, "قالب الف", cA.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Store.Template("inst-b", tplA.ID); err == nil {
		t.Fatal("cross-instance template read succeeded")
	}
	// B's owner cannot publish A's content into B's channel, nor into A's.
	if _, err := f.svc.Publish(ctx, "inst-b", 2, app.PublishRequest{
		ContentID: cA.ID, ChannelIDs: []string{chB.ID}}); err == nil {
		t.Fatal("cross-instance publish succeeded")
	}
	cB, _ := f.svc.CreateContent(ctx, "inst-b", 2, domain.Content{Text: "محتوای ب"})
	if _, err := f.svc.Publish(ctx, "inst-b", 2, app.PublishRequest{
		ContentID: cB.ID, ChannelIDs: []string{chA.ID}}); err == nil {
		// chA.ID may collide with chB.ID naming; ensure the delivery, if
		// created, targets B's own channel row only.
		for _, d := range f.svc.Store.AllDeliveries("inst-b") {
			ch, err := f.svc.Store.Channel("inst-b", d.ChannelID)
			if err != nil || ch.InstanceID != "inst-b" {
				t.Fatalf("delivery escaped instance: %+v", d)
			}
		}
	}
	// A's owner is a stranger in B.
	if _, err := f.svc.Actor("inst-b", 1, ""); err == nil {
		t.Fatal("owner of A must not be admin of B")
	}
	// Inbox: A's code does not work on B, B cannot read A's messages.
	stA, _ := f.svc.Store.Settings("inst-a")
	msg, err := f.svc.SubmitInbox("inst-a", stA.InboxCode, 777, 777, "پیام برای الف", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SubmitInbox("inst-b", stA.InboxCode, 777, 777, "نباید برسد", nil); err == nil {
		t.Fatal("A's inbox code accepted by B")
	}
	if _, err := f.svc.Store.InboxMessage("inst-b", msg.ID); err == nil {
		t.Fatal("cross-instance inbox read succeeded")
	}
	if msgs, _ := f.svc.InboxList("inst-b", 2); len(msgs) != 0 {
		t.Fatalf("B inbox leaked: %+v", msgs)
	}
	// Deliveries/stats stay per-instance.
	f.svc.DeliverPending(ctx, "inst-a")
	if st := f.svc.StatsSince("inst-b", f.now.AddDate(0, 0, -1)); st.Sent != 0 {
		t.Fatalf("B stats leaked A sends: %+v", st)
	}
}
