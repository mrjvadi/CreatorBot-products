package jobs_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/jobs"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/fake"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

type said struct {
	mu    sync.Mutex
	list  []string
	renew []int64 // services whose reminder carried the «تمدید» button
}

// Tell renders the default words, and records the service its «تمدید» button
// opens.
func (s *said) Speaking(ctx context.Context, _ int64) context.Context { return ctx }

func (s *said) Tell(ctx context.Context, u int64, note botcopy.Note) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.list = append(s.list, fmt.Sprintf("%d:%s", u, shipped.HTML(ctx, u, note.Key, note.Values)))
	if note.Renew != 0 {
		s.renew = append(s.renew, note.Renew)
	}
}
func (s *said) n() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.list) }

type rig struct {
	t    *testing.T
	st   *store.Store
	j    *jobs.Jobs
	drv  *fake.Panel
	pid  int
	now  time.Time
	said *said
}

func newRig(t *testing.T) *rig {
	t.Helper()
	ctx := context.Background()
	box, _ := secretbox.New(strings.Repeat("ee", 32))
	st, err := store.Open(ctx, testdb.New(t).AppDSN, "inst_J", box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	r := &rig{t: t, st: st, now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC), said: &said{}}
	r.drv = fake.New(func() time.Time { return r.now })
	p, err := st.CreatePanel(ctx, store.PanelInput{Name: "p", Kind: panel.KindMarzban, Enabled: true, Inbounds: []string{"vless"},
		Secrets: store.Secrets{BaseURL: "https://x.example.com", Username: "a", Password: "b"}})
	if err != nil {
		t.Fatal(err)
	}
	r.pid = p.ID
	if _, _, err := st.EnsureUser(ctx, 7, "u"); err != nil {
		t.Fatal(err)
	}
	r.j = jobs.New(st, func(context.Context, store.Panel) (panel.Panel, error) { return r.drv, nil }, r.said,
		func() time.Time { return r.now }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return r
}

// sell makes a service and its account: volume GiB, days from now.
func (r *rig) sell(name string, gb int64, days int) store.Service {
	r.t.Helper()
	ctx := context.Background()
	exp := r.now.AddDate(0, 0, days)
	if _, err := r.drv.CreateUser(ctx, panel.CreateRequest{Username: name, DataLimit: gb << 30, ExpiresAt: exp}); err != nil {
		r.t.Fatal(err)
	}
	v, _, err := r.st.CreateService(ctx, store.NewService{UserID: 7, ProductTitle: "ماهانه", Currency: "IRT", PanelID: r.pid,
		Username: name, Status: store.SvcActive, VolumeBytes: gb << 30, ExpiresAt: &exp})
	if err != nil {
		r.t.Fatal(err)
	}
	return v
}

func (r *rig) get(id int64) store.Service {
	r.t.Helper()
	v, err := r.st.Service(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}
	return v
}

func TestSyncCopiesUsageAndState(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	v := r.sell("vpn_aaa111", 10, 30)
	r.drv.Use("vpn_aaa111", 3<<30)
	rep := r.j.Sync(ctx)
	if rep.Updated != 1 || rep.Missing != 0 {
		t.Fatalf("%+v", rep)
	}
	got := r.get(v.ID)
	if got.UsedBytes != 3<<30 || got.Status != store.SvcActive || got.SyncedAt == nil {
		t.Fatalf("%+v", got)
	}
	r.drv.Use("vpn_aaa111", 8<<30)
	r.j.Sync(ctx)
	if got := r.get(v.ID); got.Status != store.SvcLimited {
		t.Fatalf("status %s", got.Status)
	}
	// an account that vanished from the panel is counted, not deleted by a guess
	_ = r.drv.DeleteUser(ctx, "vpn_aaa111")
	if rep := r.j.Sync(ctx); rep.Missing != 1 || r.get(v.ID).Status == store.SvcRemoved {
		t.Fatalf("%+v", rep)
	}
}

// V6: a panel that lowered the limit or the end date does not shrink what was
// paid for, and the panel is put right.
func TestSyncNeverShrinksAPaidLimitAndPutsItBack(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	v := r.sell("vpn_bbb222", 10, 30)
	low, soon := int64(2<<30), r.now.AddDate(0, 0, 3)
	if _, err := r.drv.UpdateUser(ctx, "vpn_bbb222", panel.UpdateRequest{DataLimit: &low, ExpiresAt: &soon}); err != nil {
		t.Fatal(err)
	}
	rep := r.j.Sync(ctx)
	if rep.Restored != 1 {
		t.Fatalf("%+v", rep)
	}
	got := r.get(v.ID)
	if got.VolumeBytes != 10<<30 || !got.ExpiresAt.Equal(*v.ExpiresAt) {
		t.Fatalf("stored limits shrank: %+v", got)
	}
	acct := r.drv.Users()["vpn_bbb222"]
	if acct.DataLimit != 10<<30 || !acct.ExpiresAt.Equal(*v.ExpiresAt) {
		t.Fatalf("the panel was not put right: %+v", acct)
	}
	// a limit RAISED on the panel is kept
	high := int64(50 << 30)
	_, _ = r.drv.UpdateUser(ctx, "vpn_bbb222", panel.UpdateRequest{DataLimit: &high})
	r.j.Sync(ctx)
	if got := r.get(v.ID); got.VolumeBytes != 50<<30 {
		t.Fatalf("a raised limit was ignored: %d", got.VolumeBytes)
	}
}

func TestRemindersGoOutOnceAtTheThresholdsAndAgainAfterARenewal(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	_ = r.st.SetSetting(ctx, "reminder_days", "3")
	_ = r.st.SetSetting(ctx, "reminder_percent", "80")
	v := r.sell("vpn_ccc333", 10, 10)
	if n := r.j.Remind(ctx); n != 0 {
		t.Fatalf("an early reminder: %d", n)
	}
	// 7 days later: 3 days left → the expiry warning, once
	r.now = r.now.AddDate(0, 0, 7)
	if n := r.j.Remind(ctx); n != 1 {
		t.Fatalf("expiry reminder: %d", n)
	}
	if n := r.j.Remind(ctx); n != 0 {
		t.Fatalf("a repeated reminder: %d", n)
	}
	// usage reaches 80%: the volume warning, once
	r.drv.Use("vpn_ccc333", 8<<30)
	r.j.Sync(ctx)
	if n := r.j.Remind(ctx); n != 1 {
		t.Fatalf("volume reminder: %d", n)
	}
	if n := r.j.Remind(ctx); n != 0 || r.said.n() != 2 {
		t.Fatalf("n=%d said=%d", n, r.said.n())
	}
	if len(r.said.renew) != 2 || r.said.renew[0] != v.ID || r.said.renew[1] != v.ID {
		t.Fatalf("both reminders must carry the renew button of service %d: %v", v.ID, r.said.renew)
	}
	// a renewal resets the memory
	exp := r.now.AddDate(0, 0, 30)
	vol := int64(30 << 30)
	_ = r.st.ApplyServiceChange(ctx, v.ID, store.ServiceChange{VolumeBytes: &vol, ExpiresAt: &exp, ResetReminders: true})
	if got := r.get(v.ID); got.RemindedExpiry || got.RemindedVolume {
		t.Fatal("reminders not reset")
	}
}

func TestExpiredAccountsAreSwitchedOffThenRemovedAfterTheGrace(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	_ = r.st.SetSetting(ctx, "grace_days", "3")
	v := r.sell("vpn_ddd444", 10, 5)
	keep := r.sell("vpn_eee555", 10, 60)

	r.now = r.now.AddDate(0, 0, 4)
	if n := r.j.Expire(ctx); n != 0 {
		t.Fatalf("expired too early: %d", n)
	}
	r.now = r.now.AddDate(0, 0, 2) // day 6: the 5-day service ended yesterday
	// the panel is down: nothing changes, nothing is said, it is tried again
	r.drv.Fail(panel.ErrUnavailable)
	if n := r.j.Expire(ctx); n != 0 || r.said.n() != 0 || r.get(v.ID).Status != store.SvcActive {
		t.Fatalf("n=%d said=%d status=%s", n, r.said.n(), r.get(v.ID).Status)
	}
	r.drv.Fail(nil)
	if n := r.j.Expire(ctx); n != 1 {
		t.Fatalf("expire: %d", n)
	}
	if got := r.get(v.ID); got.Status != store.SvcExpired || r.drv.Users()["vpn_ddd444"].Status != panel.StatusDisabled {
		t.Fatalf("service %s, account %s", got.Status, r.drv.Users()["vpn_ddd444"].Status)
	}
	if r.get(keep.ID).Status != store.SvcActive {
		t.Fatal("a running service was expired")
	}
	if n := r.j.Expire(ctx); n != 0 {
		t.Fatalf("expired twice: %d", n)
	}
	// inside the grace: kept
	if n := r.j.Remove(ctx); n != 0 {
		t.Fatalf("removed inside the grace: %d", n)
	}
	r.now = r.now.AddDate(0, 0, 3)
	if n := r.j.Remove(ctx); n != 1 {
		t.Fatalf("remove: %d", n)
	}
	if got := r.get(v.ID); got.Status != store.SvcRemoved {
		t.Fatalf("%+v", got)
	}
	if _, ok := r.drv.Users()["vpn_ddd444"]; ok {
		t.Fatal("the account is still on the panel")
	}
	if _, ok := r.drv.Users()["vpn_eee555"]; !ok {
		t.Fatal("the running account went away")
	}
	if r.said.n() != 2 { // «ended» and «removed», nothing more
		t.Fatalf("said = %v", r.said.list)
	}
}

// shipped is the words as they ship, built once.
var shipped = botcopy.Default()
