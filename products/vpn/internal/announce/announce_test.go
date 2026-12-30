package announce_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/broadcast"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

func TestARestartResumesAndNobodyGetsItTwice(t *testing.T) {
	const big = int64(1) << 33
	r := setup(t, 10, 11, 12, big)
	ctx, stop := context.WithCancel(context.Background())
	// the process dies while Telegram is taking the second message
	r.tg.fail = func(chat int64, _ int) error {
		if chat == 11 {
			stop()
			return tg.ErrTimeout
		}
		return nil
	}
	b := r.start(r.s, "k1", store.AudienceAll)
	_ = r.s.Drive(ctx)
	r.tg.fail = nil
	if err := r.service().Drive(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, u := range []int64{10, 11, 12, big} {
		if r.tg.times(u) != 1 {
			t.Error(u, "got", r.tg.times(u))
		}
	}
	got := r.read(b.ID)
	if got.Status != broadcast.PostDone || got.Sent != 3 || got.Unknown != 1 || got.Total != 4 {
		t.Fatalf("%+v", got)
	}
}

func TestA429KeepsThePersonAndHonoursTheWaitEvenAfterARestart(t *testing.T) {
	r := setup(t, 10, 11)
	ctx, stop := context.WithCancel(context.Background())
	r.tg.fail = func(chat int64, n int) error {
		if chat == 10 && n == 1 {
			stop() // restarted during the wait
			return &tg.APIError{Code: 429, RetryAfter: 30 * time.Second}
		}
		return nil
	}
	b := r.start(r.s, "k1", store.AudienceAll)
	_ = r.s.Drive(ctx)
	if got := r.read(b.ID); got.Sent != 0 || got.Total != 2 || got.LimitedUntil.IsZero() {
		t.Fatalf("%+v", got)
	}
	r.slept = nil
	if err := r.service().Drive(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(r.slept) == 0 || r.slept[0] < 25*time.Second || r.tg.times(10) != 2 || r.read(b.ID).Sent != 2 {
		t.Fatal(r.slept, r.tg.times(10))
	}
}

func TestWhoBlockedTheBotIsMarkedAndLeftOutUntilTheyReturn(t *testing.T) {
	ctx := context.Background()
	r := setup(t, 10, 11)
	r.tg.fail = func(chat int64, _ int) error {
		if chat == 11 {
			return &tg.APIError{Code: 403, Description: "Forbidden: bot was blocked by the user"}
		}
		return nil
	}
	b := r.start(r.s, "k1", store.AudienceAll)
	if err := r.s.Drive(ctx); err != nil {
		t.Fatal(err)
	}
	u, _ := r.st.User(ctx, 11)
	n, _ := r.s.Audiences(ctx)
	if !u.BotBlocked || n[store.AudienceAll] != 1 || r.read(b.ID).Blocked != 1 {
		t.Fatal(u.BotBlocked, n)
	}
	if err := r.st.Seen(ctx, 11); err != nil {
		t.Fatal(err)
	}
	if n, _ = r.s.Audiences(ctx); n[store.AudienceAll] != 2 {
		t.Fatal(n)
	}
}

func TestPauseStopsResumeContinuesAndCancelIsFinal(t *testing.T) {
	ctx := context.Background()
	r := setup(t, 10, 11, 12)
	b := r.start(r.s, "k1", store.AudienceAll)
	r.tg.fail = func(chat int64, _ int) error {
		if chat == 10 {
			if _, err := r.s.Pause(ctx, b.ID); err != nil {
				t.Error(err)
			}
		}
		return nil
	}
	if err := r.s.Drive(ctx); err != nil {
		t.Fatal(err)
	}
	if got := r.read(b.ID); got.Status != broadcast.PostPaused || got.Sent != 1 || r.tg.times(11) != 0 {
		t.Fatalf("%+v", got)
	}
	// only one runs at a time
	second := r.start(r.s, "k2", store.AudienceAll)
	if _, err := r.s.Resume(ctx, b.ID); !errors.Is(err, broadcast.ErrBusy) {
		t.Fatal(err)
	}
	if _, _, err := r.s.Start(ctx, text(1, "k3", store.AudienceAll)); !errors.Is(err, broadcast.ErrBusy) {
		t.Fatal(err)
	}
	if _, err := r.s.Cancel(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.Resume(ctx, second.ID); !errors.Is(err, broadcast.ErrState) {
		t.Fatal(err)
	}
	if _, err := r.s.Resume(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	r.tg.fail = nil
	if err := r.s.Drive(ctx); err != nil {
		t.Fatal(err)
	}
	if got := r.read(b.ID); got.Status != broadcast.PostDone || got.Sent != 3 || r.tg.times(10) != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestOneRequestStartsOneBroadcast(t *testing.T) {
	r := setup(t, 10)
	first := r.start(r.s, "same", store.AudienceAll)
	if err := r.s.Drive(context.Background()); err != nil {
		t.Fatal(err)
	}
	b, created, err := r.s.Start(context.Background(), text(1, "same", store.AudienceAll))
	if err != nil || created || b.ID != first.ID || r.tg.times(10) != 1 {
		t.Fatal(b.ID, created, err)
	}
}

func TestEachAudienceHoldsExactlyWhoItNames(t *testing.T) {
	ctx := context.Background()
	r := setup(t, 1, 2, 3, 4, 5, 6)
	pool := r.st.Pool()
	exec := func(q string) {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`insert into panels (name, kind) values ('m', 'manual')`)
	service := `insert into services (user_id, panel_id, remote_username, status, is_trial, product_title, price_minor, currency) select %s, id, '%s', '%s', %s, 'p', 1, 'IRT' from panels`
	for _, s := range [][4]string{
		{"1", "user1", "active", "false"}, {"2", "user2", "expired", "false"},
		{"3", "user3", "expired", "false"}, {"3", "user3b", "active", "false"},
		{"4", "user4", "active", "true"}, // only a trial: never bought
	} {
		exec(fmt.Sprintf(service, s[0], s[1], s[2], s[3]))
	}
	exec(`insert into orders (user_id, kind, idempotency_key, status, amount_minor, currency) values (5, 'buy', 'o', 'fulfilled', 1, 'IRT')`)
	exec(`update users set blocked = true where telegram_id = 6`)
	n, err := r.s.Audiences(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// 1 and 3 are active, 2 is expired, 4 never bought; 5 bought and holds nothing; 6 is blocked
	want := map[string]int{store.AudienceAll: 5, store.AudienceActive: 2, store.AudienceExpired: 1, store.AudienceNever: 1}
	for k, v := range want {
		if n[k] != v {
			t.Error(k, n[k], "want", v)
		}
	}
	if _, _, err := r.s.Start(ctx, text(1, "k", "everyone")); !errors.Is(err, broadcast.ErrInvalid) {
		t.Fatal(err)
	}
}

func TestOneShopNeverSeesOrSendsAnothersBroadcast(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	a := &rig{t: t, st: open(t, db.AppDSN, "inst_A"), tg: &telegram{got: map[int64]int{}}}
	b := &rig{t: t, st: open(t, db.AppDSN, "inst_B"), tg: &telegram{got: map[int64]int{}}}
	a.s, b.s = a.service(), b.service()
	addUser(t, a.st, 10)
	addUser(t, b.st, 20)
	first := a.start(a.s, "k", store.AudienceAll)
	b.start(b.s, "k", store.AudienceAll) // the same key and one running each
	if err := b.s.Drive(ctx); err != nil {
		t.Fatal(err)
	}
	if b.tg.times(10) != 0 || b.tg.times(20) != 1 || a.tg.times(10) != 0 {
		t.Fatal("crossed", b.tg.got)
	}
	list, _ := b.s.List(ctx)
	if _, err := b.s.Pause(ctx, first.ID); len(list) != 1 || (!errors.Is(err, broadcast.ErrNotFound) && !errors.Is(err, broadcast.ErrState)) {
		t.Fatal(len(list), err)
	}
	if got := a.read(first.ID); got.Status != broadcast.PostQueued {
		t.Fatal(got.Status)
	}
}

func TestACopiedMessageIsPinnedAndCanBeDeletedFromEveryChat(t *testing.T) {
	ctx := context.Background()
	r := setup(t, 10, 11)
	d, err := r.s.Draft(ctx, broadcast.Post{Kind: broadcast.KindCopy, Audience: store.AudienceAll, CreatedBy: 1, Pin: true})
	if err != nil {
		t.Fatal(err)
	}
	if taken, err := r.st.TakeBroadcastSource(ctx, 1, 1, 77, "عکس"); err != nil || !taken {
		t.Fatal(taken, err)
	}
	if _, err := r.s.Confirm(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.s.Drive(ctx); err != nil {
		t.Fatal(err)
	}
	got := r.read(d.ID)
	if got.Status != broadcast.PostDone || got.Sent != 2 || got.Messages != 2 || len(r.tg.pinned) != 2 || r.tg.copies[0] != 77 {
		t.Fatalf("%+v", got)
	}
	if _, err := r.s.DeleteMessages(ctx, d.ID); err != nil {
		t.Fatal(err)
	}
	r.s.Sweep(ctx)
	if got := r.read(d.ID); got.Deleted != 2 || len(r.tg.deleted) != 2 {
		t.Fatalf("%+v", got)
	}
}
