package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mrjvadi/products/uploader/internal/store"
)

func TestBroadcastKindsValidateTheirShape(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	bad := []store.Broadcast{
		{Kind: "album", Text: "x", CreatedBy: 1},
		{Kind: store.KindText, CreatedBy: 1},
		{Kind: store.KindCopy, CreatedBy: 1}, // no source, not a draft
		{Kind: store.KindCode, CreatedBy: 1}, // no code
		{Kind: store.KindForward, Status: store.BroadcastAwaiting, ButtonTitle: "a", ButtonURL: "https://t.me/x", CreatedBy: 1}, // forward has no buttons
		{Kind: store.KindText, Text: "x", Status: store.BroadcastAwaiting, CreatedBy: 1},                                        // only copy/forward wait
		{Kind: store.KindText, Text: "x", Status: store.BroadcastDone, CreatedBy: 1},
		{Kind: store.KindText, Text: "x", SrcChatID: 1, SrcMessageID: 2, CreatedBy: 1},
	}
	for i, b := range bad {
		if _, err := s.CreateBroadcast(ctx, b); !errors.Is(err, store.ErrInvalid) {
			t.Fatalf("case %d accepted: %v", i, err)
		}
	}
}

func TestADraftWaitsForTheAdminsNextMessage(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	d1, err := s.CreateBroadcast(ctx, store.Broadcast{Kind: store.KindCopy, Status: store.BroadcastAwaiting, CreatedBy: 7})
	if err != nil {
		t.Fatal(err)
	}
	// A second draft by the same admin replaces the first.
	d2, err := s.CreateBroadcast(ctx, store.Broadcast{Kind: store.KindForward, Status: store.BroadcastAwaiting, CreatedBy: 7})
	if err != nil {
		t.Fatal(err)
	}
	if old, _ := s.Broadcast(ctx, d1.ID); old.Status != store.BroadcastCancelled {
		t.Fatalf("the replaced draft: %+v", old)
	}
	// Someone else's message is not theirs to give.
	if _, err := s.AttachBroadcastSource(ctx, 8, 8, 100, "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("another admin's message was taken: %v", err)
	}
	got, err := s.AttachBroadcastSource(ctx, 7, 7, 100, "hello")
	if err != nil || got.ID != d2.ID || got.Status != store.BroadcastReady || got.SrcChatID != 7 || got.SrcMessageID != 100 {
		t.Fatalf("attach: %+v %v", got, err)
	}
	// Once ready it takes no more messages.
	if _, err := s.AttachBroadcastSource(ctx, 7, 7, 101, "again"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a ready draft took a second message: %v", err)
	}
	// It does not run until confirmed, and confirming twice queues once.
	if _, ok, err := s.Queue().Running(ctx); ok || err != nil {
		t.Fatalf("a draft was picked up: %v", err)
	}
	if _, err := s.ConfirmBroadcast(ctx, d2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ConfirmBroadcast(ctx, d2.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second confirm: %v", err)
	}
	if next, ok, err := s.Queue().Running(ctx); err != nil || !ok || next.ID != d2.ID {
		t.Fatalf("next: %+v %v", next, err)
	}
}

func TestFailedAndDeletedBroadcastsStop(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	b, err := s.CreateBroadcast(ctx, store.Broadcast{Text: "x", CreatedBy: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.FailBroadcast(ctx, b.ID, "the message to send no longer exists"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Broadcast(ctx, b.ID)
	if got.Status != store.BroadcastFailed || got.LastError == "" || got.Open() {
		t.Fatalf("failed: %+v", got)
	}
	// A draft cannot have its messages deleted (it sent none).
	d, _ := s.CreateBroadcast(ctx, store.Broadcast{Kind: store.KindCopy, Status: store.BroadcastAwaiting, CreatedBy: 1})
	if _, err := s.RequestBroadcastDelete(ctx, d.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete on a draft: %v", err)
	}
	// Messages recorded after delete-now are due immediately.
	if _, err := s.RequestBroadcastDelete(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordBroadcastMessage(ctx, b.ID, 9, 1, 0); err != nil {
		t.Fatal(err)
	}
	if p, _ := s.PendingBroadcastDeletes(ctx, 10); len(p) != 1 {
		t.Fatalf("late message not due: %+v", p)
	}
	_ = time.Second
}
