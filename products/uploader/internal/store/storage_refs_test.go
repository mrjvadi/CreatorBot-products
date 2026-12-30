package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// storageItemCode saves a one-item code whose item carries the given token
// fingerprint (16 characters, as code.Item.Validate requires) and no storage
// copy yet.
func storageItemCode(t *testing.T, s *store.Store, id, slug, token string) {
	t.Helper()
	c, err := code.New(code.ID(id), code.Slug(slug), "T "+slug, 1001, at)
	if err != nil {
		t.Fatal(err)
	}
	c, err = c.WithItem(code.Item{Kind: code.KindDocument, FileID: "F" + id, FileUniqueID: "U" + id, TokenFingerprint: token}, at)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCode(context.Background(), c); err != nil {
		t.Fatal(err)
	}
}

// Two 16-character fingerprints standing in for tokens other than the
// running one (fp, from store_test.go).
const (
	foreignFP1 = "1111111111111111"
	foreignFP2 = "2222222222222222"
)

func TestStorageStatsCoversEveryCombination(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	const chat, other = int64(-100111), int64(-100222)

	storageItemCode(t, s, "sa", "s-a", fp)         // own token, no copy
	storageItemCode(t, s, "sb", "s-b", fp)         // own token, copy in the configured chat
	storageItemCode(t, s, "sc", "s-c", foreignFP1) // foreign token, no copy: undeliverable
	storageItemCode(t, s, "sd", "s-d", foreignFP2) // foreign token, copy in the configured chat: deliverable
	storageItemCode(t, s, "se", "s-e", fp)         // own token, copy in a DIFFERENT chat

	if err := s.SetItemStorage(ctx, "sb", 0, chat, 10); err != nil {
		t.Fatal(err)
	}
	if err := s.SetItemStorage(ctx, "sd", 0, chat, 11); err != nil {
		t.Fatal(err)
	}
	if err := s.SetItemStorage(ctx, "se", 0, other, 12); err != nil {
		t.Fatal(err)
	}

	st, err := s.StorageStats(ctx, fp, chat)
	if err != nil {
		t.Fatal(err)
	}
	want := store.StorageStats{Items: 5, WithCopy: 3, WithoutCopy: 2, ForeignWithoutCopy: 1, ForeignWithCopy: 1, OtherChat: 1}
	if st != want {
		t.Fatalf("stats = %+v, want %+v", st, want)
	}
}

func TestSetItemStorageRejectsZeroChatOrMessage(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	storageItemCode(t, s, "z1", "z-one", fp)

	if err := s.SetItemStorage(ctx, "z1", 0, 0, 5); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("chat 0: %v", err)
	}
	if err := s.SetItemStorage(ctx, "z1", 0, -100, 0); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("message 0: %v", err)
	}
	if err := s.SetItemStorage(ctx, "z1", 0, -100, -1); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("negative message: %v", err)
	}
	// Neither rejected call left a half-written reference behind.
	st, _ := s.StorageStats(ctx, fp, -100)
	if st.WithCopy != 0 {
		t.Fatalf("a rejected call still set something: %+v", st)
	}
}

func TestClearItemStorageForgetsOnlyThatMessage(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	storageItemCode(t, s, "c1", "c-one", fp)
	storageItemCode(t, s, "c2", "c-two", fp)
	if err := s.SetItemStorage(ctx, "c1", 0, -500, 20); err != nil {
		t.Fatal(err)
	}
	if err := s.SetItemStorage(ctx, "c2", 0, -500, 21); err != nil {
		t.Fatal(err)
	}

	n, err := s.ClearItemStorage(ctx, -500, 20)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("cleared %d items, want exactly 1", n)
	}
	st, _ := s.StorageStats(ctx, fp, -500)
	if st.WithCopy != 1 {
		t.Fatalf("the other item's copy was forgotten too: %+v", st)
	}
	// Clearing an already-cleared (chat, message) touches nothing.
	n, err = s.ClearItemStorage(ctx, -500, 20)
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("cleared %d items the second time, want 0", n)
	}
}

func TestUnarchivedItemsListsOnlyOwnUncopiedItemsInOrder(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	storageItemCode(t, s, "u1", "u-one", fp)
	storageItemCode(t, s, "u2", "u-two", foreignFP1) // another token's: never listed for sync
	storageItemCode(t, s, "u3", "u-three", fp)
	storageItemCode(t, s, "u4", "u-four", fp)
	if err := s.SetItemStorage(ctx, "u3", 0, -900, 1); err != nil {
		t.Fatal(err) // already archived: must drop out of the list
	}

	got, err := s.UnarchivedItems(ctx, fp, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d items, want 2: %+v", len(got), got)
	}
	if got[0].CodeID != "u1" || got[1].CodeID != "u4" {
		t.Fatalf("order = [%s %s], want [u1 u4] (stable, oldest first)", got[0].CodeID, got[1].CodeID)
	}

	limited, err := s.UnarchivedItems(ctx, fp, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(limited) != 1 || limited[0].CodeID != "u1" {
		t.Fatalf("limit=1 got %+v, want just u1", limited)
	}
}

// Delivery never deletes a reference; it marks it. The owner clears marked
// references on purpose, and only those.
func TestMissingCopyIsMarkedClearedByWorkAndForgottenOnlyOnPurpose(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	storageItemCode(t, s, "m1", "m-one", fp)
	storageItemCode(t, s, "m2", "m-two", fp)
	for i, id := range []string{"m1", "m2"} {
		if err := s.SetItemStorage(ctx, id, 0, -500, int64(30+i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.NoteStorageCopy(ctx, "m1", 0, false); err != nil {
		t.Fatal(err)
	}
	st, _ := s.StorageStats(ctx, fp, -500)
	if st.WithCopy != 2 || st.MissingCopy != 1 {
		t.Fatalf("a marked reference is still a reference: %+v", st)
	}
	// A copy that worked clears the mark.
	if err := s.NoteStorageCopy(ctx, "m1", 0, true); err != nil {
		t.Fatal(err)
	}
	if st, _ = s.StorageStats(ctx, fp, -500); st.MissingCopy != 0 {
		t.Fatalf("a working copy is still marked: %+v", st)
	}
	// The owner forgets the marked ones: only them.
	_ = s.NoteStorageCopy(ctx, "m2", 0, false)
	n, err := s.ForgetMissingCopies(ctx)
	if err != nil || n != 1 {
		t.Fatalf("forgot %d (%v), want exactly the 1 marked reference", n, err)
	}
	if st, _ = s.StorageStats(ctx, fp, -500); st.WithCopy != 1 || st.MissingCopy != 0 {
		t.Fatalf("after forgetting: %+v", st)
	}
	// A re-archived item starts clean.
	_ = s.NoteStorageCopy(ctx, "m1", 0, false)
	if err := s.SetItemStorage(ctx, "m1", 0, -500, 99); err != nil {
		t.Fatal(err)
	}
	if st, _ = s.StorageStats(ctx, fp, -500); st.MissingCopy != 0 {
		t.Fatalf("a fresh copy inherited the old mark: %+v", st)
	}
}
