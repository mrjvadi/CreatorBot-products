package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/pgstore/testdb"

	"github.com/mrjvadi/memberbot/migrations"
)

func fresh(t *testing.T) (*Store, testdb.DB) {
	t.Helper()
	db := testdb.New(t, testdb.Spec{Product: "memberbot", EnvOwner: "MEMBERBOT_TEST_OWNER_DSN", AppRole: "memberbot_app",
		FS: migrations.FS, ProbeTable: "pool_bots"})
	s, err := Open(context.Background(), db.AppDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, db
}

func TestEveryChangeIsAuditedAndARemovedBotKeepsItsRowWithoutItsToken(t *testing.T) {
	s, db := fresh(t)
	ctx := context.Background()
	bot := Bot{ID: 5, Username: "five_bot", Token: []byte("sealed")}
	if err := s.Add(ctx, 1, bot); err != nil {
		t.Fatal(err)
	}
	if err := s.Add(ctx, 1, bot); !errors.Is(err, ErrExists) {
		t.Fatalf("second add: %v", err)
	}
	if err := s.SetSuggest(ctx, 2, 5, false); err != nil {
		t.Fatal(err)
	}
	got, err := s.Bots(ctx)
	if err != nil || len(got) != 1 || got[0].Suggest || string(got[0].Token) != "sealed" {
		t.Fatalf("bots=%+v err=%v", got, err)
	}
	if err := s.Remove(ctx, 3, 5); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, 3, 5); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second remove: %v", err)
	}
	if got, err = s.Bots(ctx); err != nil || len(got) != 0 {
		t.Fatalf("bots=%+v err=%v", got, err)
	}

	owner, err := pgx.Connect(ctx, db.OwnerDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = owner.Close(ctx) }()
	var actions []string
	var wiped bool
	if err := owner.QueryRow(ctx, `select array_agg(action || ':' || actor order by id) from pool_audit`).Scan(&actions); err != nil {
		t.Fatal(err)
	}
	if err := owner.QueryRow(ctx, `select token is null from pool_bots where bot_id = 5`).Scan(&wiped); err != nil {
		t.Fatal(err)
	}
	want := []string{"add:1", "suggest_off:2", "remove:3"}
	if len(actions) != len(want) || !wiped {
		t.Fatalf("actions=%v wiped=%v", actions, wiped)
	}
	for i := range want {
		if actions[i] != want[i] {
			t.Fatalf("actions=%v", actions)
		}
	}

	// Coming back is a new add with the offer on again.
	if err := s.Add(ctx, 4, bot); err != nil {
		t.Fatal(err)
	}
	if got, err = s.Bots(ctx); err != nil || len(got) != 1 || !got[0].Suggest {
		t.Fatalf("bots=%+v err=%v", got, err)
	}
}

func TestTheAuditCannotBeRewritten(t *testing.T) {
	s, _ := fresh(t)
	ctx := context.Background()
	if err := s.Audit(ctx, 1, ActionTest, 5, "five_bot"); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{`delete from pool_audit`, `update pool_audit set actor = 9`, `delete from pool_bots`} {
		if _, err := s.pool.Exec(ctx, sql); err == nil {
			t.Errorf("%q was allowed", sql)
		}
	}
}

func TestDemandKeepsTheNewestAskOfEachCaller(t *testing.T) {
	s, _ := fresh(t)
	ctx := context.Background()
	now := time.Now()
	for _, at := range []time.Time{now, now.Add(-time.Hour)} {
		if err := s.Demanded(ctx, -1, "ads", at); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Demanded(ctx, -2, "inst:x", now.Add(-40*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, err := s.DemandSince(ctx, now.Add(-time.Minute), 100)
	if err != nil || len(got) != 1 || got[0] != (Demand{Chat: -1, Caller: "ads"}) {
		t.Fatalf("got=%+v err=%v", got, err)
	}
}
