package store_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/backup"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// ownerSQL runs statements as the instance, to set up history no public call
// can write at will.
func ownerSQL(t *testing.T, instance string, statements ...string) {
	t.Helper()
	_, owner := dsns(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `select set_config('uploader.instance', $1, false)`, instance); err != nil {
		t.Fatal(err)
	}
	for _, q := range statements {
		if _, err := conn.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

func ownerCount(t *testing.T, instance, query string) int {
	t.Helper()
	_, owner := dsns(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var n int
	if _, err := conn.Exec(ctx, `select set_config('uploader.instance', $1, false)`, instance); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `select count(*) from (`+query+`) q where true`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestDiscountsAndInvitationsSurviveBackupAndRestore(t *testing.T) {
	a := open(t, "inst_A")
	ctx := context.Background()
	for _, inst := range []string{"inst_A", "inst_B"} {
		ownerSQL(t, inst, `delete from payments`, `delete from sub_plans`)
	}
	ownerSQL(t, "inst_A",
		`insert into users (telegram_id) values (10)`,
		`insert into users (telegram_id, invited_by) values (11, 10), (12, 10)`,
		`insert into discount_codes (code, percent, per_user) values ('OFF10', 10, 0)`,
		`insert into sub_plans (title, price_minor, currency, duration_days, active) values ('p', 1000, 'IRT', 30, true)`,
		`insert into payments (telegram_id, plan_id, method, currency, amount_minor, status, discount_code)
			select t, (select id from sub_plans limit 1), 'card', 'IRT', 900, s, 'OFF10' from (values (11, 'confirmed'), (12, 'pending')) v(t, s)`,
		`insert into discount_uses (order_id, code_id, user_id) select 'p:' || p.id, c.id, p.telegram_id from payments p, discount_codes c`,
		`insert into referral_rewards (order_id, inviter_id, invitee_id, amount_minor, currency)
			select 'p:' || id, 10, 11, 90, 'IRT' from payments where status = 'confirmed'`)

	var buf bytes.Buffer
	if _, err := a.WriteBackup(ctx, &buf, store.BackupMeta{Instance: "inst_A", Fingerprint: fp, Now: at}); err != nil {
		t.Fatal(err)
	}
	doc, err := backup.ParseBytes(buf.Bytes())
	if err != nil {
		t.Fatalf("%v\n%s", err, buf.String())
	}
	if len(doc.Discounts) != 1 || len(doc.DiscountUses) != 1 || len(doc.Invitations) != 2 || len(doc.ReferralRewards) != 1 {
		t.Fatalf("file: %+v", doc.Growth)
	}

	restore := func(s *store.Store, dry bool) store.RestoreResult {
		res, err := s.Restore(ctx, doc, store.RestoreOptions{Policy: store.PolicySkip, DryRun: dry, Fingerprint: fp, By: 1, Now: at})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	b := openSecond(t, "inst_B")
	if res := restore(b, true); res.DiscountsSet != 1 || res.InvitationsAdded != 2 {
		t.Fatalf("preview: %+v", res)
	}
	if list, _ := b.Discounts(ctx); len(list) != 0 {
		t.Fatal("a preview wrote")
	}
	res := restore(b, false)
	if res.DiscountsSet != 1 || res.DiscountUsesAdded != 1 || res.InvitationsAdded != 2 || res.RewardsAdded != 1 || len(res.Problems) != 0 {
		t.Fatalf("restore: %+v", res)
	}
	list, err := b.Discounts(ctx)
	if err != nil || len(list) != 1 || list[0].Code != "OFF10" || list[0].Used != 1 {
		t.Fatalf("codes: %+v %v", list, err)
	}
	if n := ownerCount(t, "inst_B", `select 1 from discount_uses where order_id like 'x:p%' and instance_id = 'inst_B'`); n != 1 {
		t.Fatalf("an order this instance does not have must be renamed: %d", n)
	}
	if n := ownerCount(t, "inst_B", `select 1 from users where invited_by = 10 and instance_id = 'inst_B'`); n != 2 {
		t.Fatalf("invitations: %d", n)
	}
	if res := restore(b, false); res.DiscountUsesAdded != 0 || res.InvitationsAdded != 0 || res.RewardsAdded != 0 || res.DiscountsSet != 0 {
		t.Fatalf("a second restore repeated rows: %+v", res)
	}
	// where the payment exists, its use keeps its name so a refund frees it
	if res := restore(a, false); res.DiscountUsesAdded != 0 || res.RewardsAdded != 0 {
		t.Fatalf("restore on the same instance: %+v", res)
	}
}

func TestABackupWithoutGrowthSectionsStillRestores(t *testing.T) {
	doc, err := backup.ParseBytes([]byte(`{"format":"uploader-backup/2","codes":[]}`))
	if err != nil || len(doc.Discounts) != 0 || len(doc.Invitations) != 0 {
		t.Fatalf("%+v %v", doc, err)
	}
}
