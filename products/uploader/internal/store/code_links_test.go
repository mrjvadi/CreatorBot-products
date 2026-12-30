package store_test

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/uploader/internal/backup"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/codelink"
	"github.com/mrjvadi/products/uploader/internal/store"
)

func savedCode(t *testing.T, s *store.Store, id, slug string) code.Code {
	t.Helper()
	c := newCode(t, id, slug, "title "+slug)
	if err := s.SaveCode(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	return c
}

func savedLink(t *testing.T, s *store.Store, c code.Code, max int) codelink.Link {
	t.Helper()
	l, err := s.CreateLink(context.Background(), codelink.Link{CodeID: c.ID, Name: "ch", MaxPeople: max})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestTheLimitOfPeopleHoldsWhenManyArriveAtOnce(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	l := savedLink(t, s, savedCode(t, s, "cA", "alpha"), 5)
	var wg sync.WaitGroup
	var mu sync.Mutex
	got, full := 0, 0
	for i := range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := s.ClaimLinkPlace(ctx, l.ID, int64(i+1), at)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				got++
			case errors.Is(err, store.ErrLinkFull):
				full++
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got != 5 || full != 25 {
		t.Fatalf("got %d full %d", got, full)
	}
}

func TestSomeoneAlreadyCountedIsNotCountedAgain(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	c := savedCode(t, s, "cA", "alpha")
	l := savedLink(t, s, c, 1)
	for range 3 {
		if err := s.ClaimLinkPlace(ctx, l.ID, 7, at); err != nil {
			t.Fatal(err)
		}
		if err := s.RecordLinkDelivery(ctx, l.ID, 7, 0, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.ReleaseLinkPlace(ctx, l.ID, 7); err != nil { // after a delivery the place stays
		t.Fatal(err)
	}
	stats, err := s.LinkStats(ctx, c.ID)
	if err != nil || stats[l.ID] != (codelink.Stats{Opened: 1, Received: 1, Downloads: 3, Taken: 1}) {
		t.Fatalf("%+v %v", stats, err)
	}
	if err := s.ClaimLinkPlace(ctx, l.ID, 8, at); !errors.Is(err, store.ErrLinkFull) {
		t.Fatalf("second person: %v", err)
	}
}

func TestNoNewCodeFolderOrRenameMayTakeALinksPayload(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	c := savedCode(t, s, "cA", "alpha")
	l := savedLink(t, s, c, 0)
	if err := s.SaveCode(ctx, newCode(t, "cB", l.Payload, "thief")); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("new code: %v", err)
	}
	if err := s.RenameCode(ctx, c.ID, code.Slug(l.Payload)); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("rename: %v", err)
	}
	if err := s.SaveCode(ctx, c); err != nil {
		t.Fatalf("saving the code itself again: %v", err)
	}
}

func TestSavingACodeKeepsItsOwnLinkClosedAndDeletingItDropsItsLinks(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	c := savedCode(t, s, "cA", "alpha")
	l := savedLink(t, s, c, 0)
	if err := s.SetNamedLinksOnly(ctx, c.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}
	if only, err := s.NamedLinksOnly(ctx, c.ID); err != nil || !only {
		t.Fatal("saving a code reopened its own link", err)
	}
	if err := s.DeleteCode(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LinkByPayload(ctx, l.Payload); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestLinksAndRequestsBelongToOneInstance(t *testing.T) {
	a := open(t, "inst_A")
	b := openSecond(t, "inst_B")
	ctx := context.Background()
	c := savedCode(t, a, "cA", "alpha")
	l := savedLink(t, a, c, 0)
	if err := a.ClaimLinkPlace(ctx, l.ID, 7, at); err != nil {
		t.Fatal(err)
	}
	if err := a.AddJoinRequest(ctx, -600, 7, at); err != nil {
		t.Fatal(err)
	}
	if _, err := b.LinkByPayload(ctx, l.Payload); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B resolved A's link: %v", err)
	}
	if _, err := b.Link(ctx, l.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B read A's link: %v", err)
	}
	if got, _ := b.CodeLinks(ctx, c.ID); len(got) != 0 {
		t.Fatal("B listed A's links")
	}
	if got, _ := b.LinkStats(ctx, c.ID); len(got) != 0 {
		t.Fatal("B read A's numbers")
	}
	if err := b.ClaimLinkPlace(ctx, l.ID, 8, at); !errors.Is(err, store.ErrLinkOff) {
		t.Fatalf("B took a place on A's link: %v", err)
	}
	off := false
	if _, err := b.PatchLink(ctx, c.ID, l.ID, store.LinkPatch{Active: &off}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B changed A's link: %v", err)
	}
	if err := b.DeleteLink(ctx, c.ID, l.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B deleted A's link: %v", err)
	}
	if exists, _, _ := b.JoinRequest(ctx, -600, 7); exists {
		t.Fatal("B saw A's join request")
	}
	if err := b.DropJoinRequest(ctx, -600, 7); err != nil {
		t.Fatal(err)
	}
	if n, _ := a.JoinRequestCounts(ctx, []int64{-600}); n[-600] != 1 {
		t.Fatal("B dropped A's join request")
	}
}

func TestABackupCarriesLinksAndTheRequestSwitch(t *testing.T) {
	for name, tc := range map[string]struct {
		fingerprint string
		wantSwitch  bool
	}{"same bot": {fp, true}, "another token": {"ffffffffffffffff", false}} {
		t.Run(name, func(t *testing.T) {
			a := open(t, "inst_A")
			ctx := context.Background()
			c := savedCode(t, a, "cA", "alpha")
			l := savedLink(t, a, c, 3)
			if err := a.SetNamedLinksOnly(ctx, c.ID, true); err != nil {
				t.Fatal(err)
			}
			lk, err := a.UpsertLock(ctx, forcejoin.Lock{Kind: forcejoin.KindChat, Mode: forcejoin.Mandatory, ChatID: -600, Title: "P"})
			if err != nil {
				t.Fatal(err)
			}
			on, url := true, "https://t.me/+req"
			if _, err := a.PatchLock(ctx, lk.ID, store.LockPatch{JoinRequest: &on, RequestURL: &url}); err != nil {
				t.Fatal(err)
			}
			var file bytes.Buffer
			if _, err := a.WriteBackup(ctx, &file, store.BackupMeta{Instance: "inst_A", Fingerprint: fp, Now: at}); err != nil {
				t.Fatal(err)
			}
			doc, err := backup.ParseBytes(file.Bytes())
			if err != nil {
				t.Fatal(err)
			}
			b := open(t, "inst_A") // an emptied instance
			res, err := b.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicySkip, Fingerprint: tc.fingerprint, By: 1, Now: at})
			if err != nil {
				t.Fatal(err)
			}
			got, err := b.LinkByPayload(ctx, l.Payload)
			if err != nil || got.MaxPeople != 3 {
				t.Fatalf("link: %+v %v %+v", got, err, res.Problems)
			}
			if only, _ := b.NamedLinksOnly(ctx, got.CodeID); !only {
				t.Fatal("the own link came back open")
			}
			restored, err := b.LockForChat(ctx, -600)
			if err != nil || restored.JoinRequest != tc.wantSwitch {
				t.Fatalf("switch: %+v %v", restored, err)
			}
		})
	}
}

func TestABackupFromBeforeLinksStillRestores(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	doc, err := backup.ParseBytes([]byte(`{"format":"uploader-backup/2","instance":"x","codes":[{"slug":"old","title":"Old","enabled":true,"locks":[],"limit":0,"expires_at":null,
		"items":[{"position":0,"kind":"document","file_id":"F","file_unique_id":"U","token_fingerprint":"` + fp + `","caption":""}]}],
		"locks":[{"kind":"chat","mode":"mandatory","chat_id":-600,"title":"P","active":true}]}`))
	if err != nil {
		t.Fatal(err)
	}
	res, err := s.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicySkip, Fingerprint: fp, By: 1, Now: at})
	if err != nil || res.CodesCreated != 1 || res.LocksAdded != 1 || len(res.Problems) != 0 {
		t.Fatalf("%+v %v", res, err)
	}
}
