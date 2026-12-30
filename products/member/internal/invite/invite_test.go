package invite_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/member/internal/invite"
	"github.com/mrjvadi/products/member/internal/settings"
	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/testdb"
)

type fakeTG struct {
	calls atomic.Int32
	names []string
	err   error
}

func (f *fakeTG) CreateChatInviteLink(_ context.Context, _ int64, o tg.InviteLinkOpts) (tg.ChatInviteLink, error) {
	n := f.calls.Add(1)
	f.names = append(f.names, o.Name)
	if f.err != nil {
		return tg.ChatInviteLink{}, f.err
	}
	return tg.ChatInviteLink{InviteLink: "https://t.me/+made" + string(rune('0'+int(n))), Name: o.Name}, nil
}

var t0 = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func setup(t *testing.T, rights store.Rights, admin bool) (*invite.Service, *fakeTG, *store.Store) {
	t.Helper()
	st, err := store.Open(context.Background(), testdb.New(t).AppDSN, "inst_A")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if _, err := st.Observe(context.Background(), store.Observation{ChatID: -100, Title: "News", OK: true, IsAdmin: admin,
		Rights: rights, By: 1, At: t0}); err != nil {
		t.Fatal(err)
	}
	f := &fakeTG{}
	sw, err := features.New(settings.Features(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	return invite.New(f, st, sw), f, st
}

func TestTheSameNameGivesTheSameLinkAndTelegramIsAskedOnce(t *testing.T) {
	s, f, _ := setup(t, store.Rights{InviteUsers: true}, true)
	a, err := s.Link(t.Context(), -100, "p1b2")
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.Link(t.Context(), -100, "p1b2")
	if err != nil || a != b || f.calls.Load() != 1 || f.names[0] != "p1b2" {
		t.Fatal(a, b, err, f.calls.Load(), f.names)
	}
	if c, _ := s.Link(t.Context(), -100, "p1b3"); c == a {
		t.Fatal("another name must be another link")
	}
}

func TestALinkIsOnlyMadeInAChannelTheBotAdministersWithTheInviteRight(t *testing.T) {
	for name, c := range map[string]struct {
		r     store.Rights
		admin bool
	}{"no invite right": {store.Rights{}, true}, "not admin": {store.Rights{InviteUsers: true}, false}} {
		s, f, _ := setup(t, c.r, c.admin)
		if _, err := s.Link(t.Context(), -100, "a"); !errors.Is(err, invite.ErrNoInviteRight) || f.calls.Load() != 0 {
			t.Errorf("%s: %v, telegram asked %d times", name, err, f.calls.Load())
		}
	}
	s, f, _ := setup(t, store.Rights{InviteUsers: true}, true)
	if _, err := s.Link(t.Context(), -999, "a"); !errors.Is(err, invite.ErrUnknownChannel) || f.calls.Load() != 0 {
		t.Fatalf("a chat that is not the bot's: %v", err)
	}
}

func TestATelegramFailureMakesNoLinkAndStoresNothing(t *testing.T) {
	s, f, st := setup(t, store.Rights{InviteUsers: true}, true)
	f.err = errors.New("flood")
	if _, err := s.Link(t.Context(), -100, "a"); !errors.Is(err, invite.ErrTelegram) {
		t.Fatal(err)
	}
	if _, err := st.InviteLink(t.Context(), -100, "a"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("a failed call left a link", err)
	}
}

func TestAStoredLinkSurvivesTheBotLosingTheRight(t *testing.T) {
	s, _, st := setup(t, store.Rights{InviteUsers: true}, true)
	a, _ := s.Link(t.Context(), -100, "a")
	if _, err := st.Observe(t.Context(), store.Observation{ChatID: -100, Title: "News", OK: false, Reason: "not_admin", By: 1, At: t0}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Link(t.Context(), -100, "a"); err != nil || got != a {
		t.Fatal(got, err)
	}
}

func TestStatsReportJoinsPerNameAndDay(t *testing.T) {
	s, _, st := setup(t, store.Rights{InviteUsers: true}, true)
	_ = st.Bump(t.Context(), t0, -100, store.KindJoined, "a")
	rows, err := s.Stats(t.Context(), []string{"a"}, "2026-12-01")
	if err != nil || len(rows) != 1 || rows[0] != (invite.Row{Name: "a", Day: "2026-12-10", Joined: 1}) {
		t.Fatal(rows, err)
	}
}

func TestWithNamedLinksOffNoNewLinkIsMadeAndOldOnesStillAnswer(t *testing.T) {
	s, f, st := setup(t, store.Rights{InviteUsers: true}, true)
	old, err := s.Link(t.Context(), -100, "a")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting(t.Context(), "feature.named_links", "0"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Link(t.Context(), -100, "a"); err != nil || got != old {
		t.Fatal("a link already handed out must keep working", got, err)
	}
	if _, err := s.Link(t.Context(), -100, "b"); !errors.Is(err, invite.ErrOff) || f.calls.Load() != 1 {
		t.Fatal(err, f.calls.Load())
	}
}
