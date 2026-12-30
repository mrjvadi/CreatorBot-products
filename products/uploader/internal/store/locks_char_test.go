package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Pinned before the lock store moved to kit/forcejoin: the sentences the panel
// translates and what adding a chat twice keeps.

func TestLockRefusalSentences(t *testing.T) {
	s := openLocks(t, "inst_A")
	ctx := context.Background()
	base := chatLock(-100, forcejoin.Mandatory, 0)
	for want, change := range map[string]func(*forcejoin.Lock){
		"a channel or group lock needs a chat": func(l *forcejoin.Lock) { l.ChatID = 0 },
		"a link lock has no chat":              func(l *forcejoin.Lock) { l.Kind, l.Mode = forcejoin.KindLink, forcejoin.Optional },
		"a link lock needs a link": func(l *forcejoin.Lock) {
			l.Kind, l.Mode, l.ChatID, l.URL = forcejoin.KindLink, forcejoin.Optional, 0, ""
		},
		"a link cannot be checked, so it can only be optional": func(l *forcejoin.Lock) { l.Kind, l.ChatID = forcejoin.KindLink, 0 },
		"a link cannot have a member cap": func(l *forcejoin.Lock) {
			l.Kind, l.ChatID, l.Mode, l.MemberCap = forcejoin.KindLink, 0, forcejoin.Optional, 3
		},
		`unknown lock kind "no"`:            func(l *forcejoin.Lock) { l.Kind = "no" },
		`unknown lock mode "no"`:            func(l *forcejoin.Lock) { l.Mode = "no" },
		"the member cap cannot be negative": func(l *forcejoin.Lock) { l.MemberCap = -1 },
		"only a channel or group with a request link can accept join requests": func(l *forcejoin.Lock) { l.JoinRequest = true },
		"the title is longer than 64 characters":                               func(l *forcejoin.Lock) { l.Title = strings.Repeat("a", 65) },
		"the link must start with https:// or tg://":                           func(l *forcejoin.Lock) { l.URL = "http://x.y" },
		"the link must not contain spaces":                                     func(l *forcejoin.Lock) { l.URL = "https://x y" },
	} {
		l := base
		change(&l)
		_, err := s.UpsertLock(ctx, l)
		if !errors.Is(err, store.ErrInvalid) || err.Error() != want+": invalid" {
			t.Errorf("got %v, want %q", err, want)
		}
	}
	saved, err := s.UpsertLock(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	bad := "ftp://x"
	if _, err := s.PatchLock(ctx, saved.ID, store.LockPatch{URL: &bad}); !errors.Is(err, store.ErrInvalid) ||
		err.Error() != "the link must start with https:// or tg://: invalid" {
		t.Fatalf("patch: %v", err)
	}
	if _, err := s.PatchLock(ctx, saved.ID+99, store.LockPatch{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("patch unknown: %v", err)
	}
	if err := s.DeleteLock(ctx, saved.ID+99); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete unknown: %v", err)
	}
	if _, err := s.Lock(ctx, saved.ID+99); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("read unknown: %v", err)
	}
}

func TestAddingALockAgainKeepsWhatWasNotGivenAndSwitchesItOn(t *testing.T) {
	s := openLocks(t, "inst_A")
	ctx := context.Background()
	first, err := s.UpsertLock(ctx, chatLock(-100, forcejoin.Mandatory, 1))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.RecordMembership(ctx, -100, 5, true, first.CapFrom.Add(1e9)); err != nil {
		t.Fatal(err)
	}
	if off, err := s.EnforceCap(ctx, first.ID); err != nil || !off {
		t.Fatal(off, err)
	}
	// The same chat again, with no title or link, and a cap already met.
	again, err := s.UpsertLock(ctx, forcejoin.Lock{Kind: forcejoin.KindChat, Mode: forcejoin.Optional, ChatID: -100, MemberCap: 1, CreatedBy: 9})
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != first.ID || !again.Active || again.OffReason != "" || again.Title != "T" || again.URL != "https://t.me/x" ||
		again.Mode != forcejoin.Optional || again.CreatedBy != 1 || !again.CapFrom.Equal(first.CapFrom) {
		t.Fatalf("%+v", again)
	}
	added := updatedAt(t, first.ID)
	if !added.After(first.CreatedAt) {
		t.Fatal("updated_at did not move on a repeat add")
	}
	title, url := "  N  ", " https://t.me/y "
	patched, err := s.PatchLock(ctx, first.ID, store.LockPatch{Title: &title, URL: &url})
	if err != nil || patched.Title != "N" || patched.URL != "https://t.me/y" || !updatedAt(t, first.ID).After(added) {
		t.Fatalf("%+v %v", patched, err)
	}
	if v, _ := s.Setting(ctx, store.ChatSettingKey(-100)); v != "N\nhttps://t.me/y" {
		t.Fatalf("setting = %q", v)
	}
}

func updatedAt(t *testing.T, id int64) time.Time {
	t.Helper()
	_, owner := dsns(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var at time.Time
	if err := conn.QueryRow(ctx, "select updated_at from instance_locks where instance_id = 'inst_A' and id = $1", id).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}
