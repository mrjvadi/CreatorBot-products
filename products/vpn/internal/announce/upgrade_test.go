package announce_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"

	productv1 "github.com/mrjvadi/platform-contracts/product/v1"

	"github.com/mrjvadi/products/kit/broadcast"
	"github.com/mrjvadi/products/kit/migrate"
	kitdb "github.com/mrjvadi/products/kit/pgstore/testdb"
	"github.com/mrjvadi/products/vpn/internal/testdb"
	"github.com/mrjvadi/products/vpn/migrations"
)

// The statements the previous release sends with, as it wrote them.
const (
	oldClaim = `update broadcast_recipients r set state = 'sending' where r.broadcast_id = $1 and r.telegram_id = (
		select n.telegram_id from broadcast_recipients n where n.broadcast_id = $1 and n.state = 'pending'
		and exists (select 1 from broadcasts b where b.id = $1 and b.status = 'running')
		order by n.telegram_id for update skip locked limit 1) returning r.telegram_id`
	oldSettle = `update broadcast_recipients set state = 'sent' where broadcast_id = $1 and telegram_id = $2 and state = 'sending'`
)

// beforeFeed is a database as the previous release left it, and the step that
// upgrades it.
func beforeFeed(t *testing.T) (kitdb.DB, func()) {
	t.Helper()
	old := fstest.MapFS{}
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if n >= "0011" {
			continue
		}
		b, err := fs.ReadFile(migrations.FS, n)
		if err != nil {
			t.Fatal(err)
		}
		old[n] = &fstest.MapFile{Data: b}
	}
	db := kitdb.New(t, kitdb.Spec{Product: "vpn", EnvOwner: testdb.EnvOwner, AppRole: "vpn_app", FS: old})
	return db, func() {
		r := &migrate.Runner{DSN: db.OwnerDSN, LockKey: productv1.MigrateLockKey("vpn"), LockTimeout: time.Minute,
			FS: migrations.FS, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Product: "vpn"}
		if _, err := r.Up(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

// previous is one person sent by the previous release; 0 when it finds nobody.
func previous(t *testing.T, r *rig, id int64) int64 {
	t.Helper()
	ctx := context.Background()
	var user int64
	if err := r.st.Pool().QueryRow(ctx, oldClaim, id).Scan(&user); errors.Is(err, pgx.ErrNoRows) {
		return 0
	} else if err != nil {
		t.Fatal(err)
	}
	r.tg.got[user]++
	if _, err := r.st.Pool().Exec(ctx, oldSettle, id, user); err != nil {
		t.Fatal(err)
	}
	return user
}

func TestARunningBroadcastSurvivesTheUpgradeARollbackAndAnotherUpgrade(t *testing.T) {
	ctx := context.Background()
	db, upgrade := beforeFeed(t)
	r := &rig{t: t, st: open(t, db.AppDSN, "inst_A"), tg: &telegram{got: map[int64]int{}}}
	for _, u := range []int64{10, 11, 12, 13, 14} {
		addUser(t, r.st, u)
	}
	exec := func(q string) {
		t.Helper()
		if _, err := r.st.Pool().Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`insert into broadcasts (client_key, audience, body, status, created_by) values ('old', 'all', 'سلام', 'running', 1)`)
	exec(`insert into broadcast_recipients (broadcast_id, telegram_id) select 1, telegram_id from users`)
	exec(`insert into broadcasts (client_key, audience, body, status, created_by, finished_at) values ('done', 'all', 'قدیمی', 'done', 1, now())`)
	previous(t, r, 1) // 10
	upgrade()
	addUser(t, r.st, 9) // joined later: not on the frozen list
	r.s = r.service()

	list, err := r.s.List(ctx)
	if err != nil || len(list) != 2 {
		t.Fatal("history must stay visible", list, err)
	}
	running := list[1]
	if running.Status != broadcast.PostRunning || running.Total != 5 || running.Sent != 1 {
		t.Fatalf("%+v", running)
	}
	if again, created, err := r.s.Start(ctx, text(1, "old", "all")); err != nil || created || again.ID != running.ID {
		t.Fatal("a repeated request made a second broadcast", created, err)
	}
	// the new release sends one more, then is rolled back
	stop, cancel := context.WithCancel(ctx)
	r.tg.fail = func(int64, int) error { cancel(); return nil }
	if err := r.s.Drive(stop); err != nil && stop.Err() == nil {
		t.Fatal(err)
	}
	r.tg.fail = nil
	if previous(t, r, 1) != 12 {
		t.Fatal("the previous release does not go on where the new one stopped")
	}
	// and upgraded again
	if err := r.service().Drive(ctx); err != nil {
		t.Fatal(err)
	}
	for _, u := range []int64{10, 11, 12, 13, 14} {
		if r.tg.times(u) != 1 {
			t.Error(u, "got", r.tg.times(u))
		}
	}
	got := r.read(running.ID)
	if r.tg.times(9) != 0 || got.Status != broadcast.PostDone || got.Sent != 5 {
		t.Fatalf("%+v", got)
	}
	var status string
	if err := r.st.Pool().QueryRow(ctx, `select status from broadcasts where id = 1`).Scan(&status); err != nil || status != "done" {
		t.Fatal("the previous release still sees it open", status, err)
	}
}

func TestPausingAfterTheUpgradeHoldsThePreviousReleaseToo(t *testing.T) {
	ctx := context.Background()
	db, upgrade := beforeFeed(t)
	r := &rig{t: t, st: open(t, db.AppDSN, "inst_A"), tg: &telegram{got: map[int64]int{}}}
	addUser(t, r.st, 10)
	for _, q := range []string{
		`insert into broadcasts (client_key, audience, body, status, created_by) values ('old', 'all', 'سلام', 'running', 1)`,
		`insert into broadcast_recipients (broadcast_id, telegram_id) values (1, 10)`,
	} {
		if _, err := r.st.Pool().Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	upgrade()
	r.s = r.service()
	list, err := r.s.List(ctx)
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	if _, err := r.s.Pause(ctx, list[0].ID); err != nil {
		t.Fatal(err)
	}
	if previous(t, r, 1) != 0 {
		t.Fatal("a paused broadcast was sent by the previous release")
	}
	// resumed by the previous release, finished by the new one
	if _, err := r.st.Pool().Exec(ctx, `update broadcasts set status = 'running' where id = 1`); err != nil {
		t.Fatal(err)
	}
	if err := r.service().Drive(ctx); err != nil {
		t.Fatal(err)
	}
	if got := r.read(list[0].ID); got.Status != broadcast.PostDone || r.tg.times(10) != 1 {
		t.Fatalf("%+v", got)
	}
}
