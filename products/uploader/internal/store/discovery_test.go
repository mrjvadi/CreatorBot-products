package store_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/bulk"
	"github.com/mrjvadi/products/uploader/internal/store"
)

func clearD(t *testing.T) {
	t.Helper()
	_, owner := dsns(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, inst := range []string{"inst_A", "inst_B"} {
		_, _ = conn.Exec(ctx, `select set_config('uploader.instance', $1, false)`, inst)
		if _, err := conn.Exec(ctx, `delete from reports; delete from audit_log`); err != nil {
			t.Fatal(err)
		}
	}
}

func TestListingsReturnUngatedCodesOnlyAndOtherInstancesSeeNothing(t *testing.T) {
	a := open(t, "inst_A")
	b := openSecond(t, "inst_B")
	clearD(t)
	t.Cleanup(func() { clearD(t) })
	ctx := context.Background()

	if err := a.SaveCode(ctx, newCode(t, "c1", "free", "Free")); err != nil {
		t.Fatal(err)
	}
	locked := newCode(t, "c2", "locked", "Locked")
	locked.Gates.RequireMembership = []int64{-100}
	if err := a.SaveCode(ctx, locked); err != nil {
		t.Fatal(err)
	}
	for _, k := range []store.ListKind{store.ListNewest, store.ListPopular, store.ListTop} {
		if _, err := a.RecordDelivery(ctx, "c1", 5, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := a.RecordDelivery(ctx, "c2", 5, nil); err != nil {
			t.Fatal(err)
		}
		got, err := a.ListUngated(ctx, k, 10)
		if err != nil || len(got) != 1 || got[0].Slug != "free" {
			t.Fatalf("%s: %+v %v", k, got, err)
		}
	}
	if got, _ := a.SearchUngated(ctx, "lock", 10); len(got) != 0 {
		t.Fatalf("search found a gated code: %+v", got)
	}
	if got, _ := b.ListUngated(ctx, store.ListNewest, 10); len(got) != 0 {
		t.Fatalf("instance B saw A's codes: %+v", got)
	}

	// Votes and reports are per instance; the audit log is append-only.
	if _, c, err := a.Vote(ctx, "c1", 5, 1); err != nil || c.Likes != 1 {
		t.Fatalf("%+v %v", c, err)
	}
	c, _ := a.Code(ctx, "c1")
	if _, created, err := a.AddReport(ctx, c, 5); err != nil || !created {
		t.Fatal(err)
	}
	if rs, _ := b.Reports(ctx, false, 10); len(rs) != 0 {
		t.Fatal("instance B saw A's reports")
	}
	if err := a.WriteAudit(ctx, store.Audit{Actor: 1, Action: "t"}); err != nil {
		t.Fatal(err)
	}
	if rows, _ := b.AuditLog(ctx, 10, 0); len(rows) != 0 {
		t.Fatal("instance B saw A's audit rows")
	}
	if _, err := a.RunBulk(ctx, 1, bulk.DeleteAll, 0, "DELETE 99"); err != store.ErrNotConfirmed {
		t.Fatalf("a wrong phrase must be refused: %v", err)
	}
	if n, _ := a.CountCodes(ctx); n != 2 {
		t.Fatal("a refused bulk deleted codes")
	}
}
