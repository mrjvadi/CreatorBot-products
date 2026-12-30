package storagesync_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/storagesync"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// No database here: Run's logic (the cap, 429 handling, failure bookkeeping,
// cancellation) is exercised against fakes of the two things it depends on.

type setCall struct {
	codeID        string
	position      int
	chat, message int64
}

// fakeStore stands in for the store: UnarchivedItems returns (a prefix of)
// whatever the test seeded, mimicking a SQL LIMIT.
type fakeStore struct {
	items  []store.UnarchivedItem
	setErr map[string]error // codeID -> error from SetItemStorage
	sets   []setCall
}

func (f *fakeStore) UnarchivedItems(_ context.Context, _ string, limit int) ([]store.UnarchivedItem, error) {
	if limit > len(f.items) {
		limit = len(f.items)
	}
	return f.items[:limit], nil
}

func (f *fakeStore) SetItemStorage(_ context.Context, codeID string, position int, chat, message int64) error {
	if err, ok := f.setErr[codeID]; ok {
		return err
	}
	f.sets = append(f.sets, setCall{codeID, position, chat, message})
	return nil
}

// fakeSender stands in for the Telegram client: SendFileOpts fails for
// whatever file_id the test put in failFor, and otherwise succeeds.
type fakeSender struct {
	sent    int
	failFor map[string]error
	nextMsg int64
}

func (f *fakeSender) SendFileOpts(_ context.Context, _ int64, _, fileID, _ string, _ tg.SendOpts) (tg.Message, error) {
	f.sent++
	if err, ok := f.failFor[fileID]; ok {
		return tg.Message{}, err
	}
	f.nextMsg++
	return tg.Message{MessageID: f.nextMsg}, nil
}

func items(n int) []store.UnarchivedItem {
	out := make([]store.UnarchivedItem, n)
	for i := range out {
		out[i] = store.UnarchivedItem{CodeID: fmt.Sprintf("c%03d", i), Position: 0, Kind: "document", FileID: fmt.Sprintf("F%03d", i)}
	}
	return out
}

func TestMaxPerRunCapSetsRemaining(t *testing.T) {
	st := &fakeStore{items: items(storagesync.MaxPerRun + 5)}
	snd := &fakeSender{failFor: map[string]error{}}

	res, err := storagesync.Run(context.Background(), st, snd, -900, "fp", 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.Copied != storagesync.MaxPerRun || !res.Remaining {
		t.Fatalf("copied=%d remaining=%v, want %d and true", res.Copied, res.Remaining, storagesync.MaxPerRun)
	}
	if snd.sent != storagesync.MaxPerRun {
		t.Fatalf("sent %d requests, want exactly the cap (%d)", snd.sent, storagesync.MaxPerRun)
	}
}

func TestA429StopsTheRunAndReportsRetryAtWithoutCountingAFailure(t *testing.T) {
	st := &fakeStore{items: items(3)}
	snd := &fakeSender{failFor: map[string]error{
		"F001": &tg.APIError{Code: 429, Description: "Too Many Requests", RetryAfter: 7 * time.Second},
	}}

	res, err := storagesync.Run(context.Background(), st, snd, -900, "fp", 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.Copied != 1 || res.Failed != 0 {
		t.Fatalf("copied=%d failed=%d, want 1 and 0 (the item that hit the 429 is retried later, not failed)", res.Copied, res.Failed)
	}
	if res.RetryAt != 7*time.Second || !res.Remaining {
		t.Fatalf("retryAt=%v remaining=%v, want 7s and true", res.RetryAt, res.Remaining)
	}
	// The item after the 429 was never attempted: the run stops, it does not skip ahead.
	if snd.sent != 2 {
		t.Fatalf("sent %d requests, want 2 (the first item, then the 429 on the second)", snd.sent)
	}
}

func TestAFailedSendCountsAsFailedAndForcesRemaining(t *testing.T) {
	st := &fakeStore{items: items(2)}
	snd := &fakeSender{failFor: map[string]error{"F000": errors.New("boom")}}

	res, err := storagesync.Run(context.Background(), st, snd, -900, "fp", 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.Failed != 1 || res.Copied != 1 {
		t.Fatalf("failed=%d copied=%d, want 1 and 1", res.Failed, res.Copied)
	}
	if !res.Remaining {
		t.Fatal("a failed item must leave Remaining true: it is still unarchived and will be listed again")
	}
}

func TestASetItemStorageErrorCountsAsFailed(t *testing.T) {
	st := &fakeStore{items: items(2), setErr: map[string]error{"c000": errors.New("db down")}}
	snd := &fakeSender{failFor: map[string]error{}}

	res, err := storagesync.Run(context.Background(), st, snd, -900, "fp", 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.Failed != 1 || res.Copied != 1 {
		t.Fatalf("failed=%d copied=%d, want 1 and 1 (the send worked; recording the copy did not)", res.Failed, res.Copied)
	}
	if !res.Remaining {
		t.Fatal("a SetItemStorage failure must also leave Remaining true")
	}
	if len(st.sets) != 1 || st.sets[0].codeID != "c001" {
		t.Fatalf("only the item whose SetItemStorage succeeded should be recorded: %+v", st.sets)
	}
}

func TestACancelledContextStopsWithRemaining(t *testing.T) {
	st := &fakeStore{items: items(3)}
	snd := &fakeSender{failFor: map[string]error{}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // already done before the first item is even attempted

	res, err := storagesync.Run(ctx, st, snd, -900, "fp", 0)
	if err == nil {
		t.Fatal("a cancelled context should surface as an error, not a quiet empty result")
	}
	if !res.Remaining {
		t.Fatal("Remaining must be set when the run stops early from cancellation")
	}
	if snd.sent != 0 {
		t.Fatalf("sent %d requests after the context was already cancelled, want 0", snd.sent)
	}
}
