package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/guardian/internal/admin"
	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/guardian/internal/testdb"
	"github.com/mrjvadi/products/kit/secretbox"
)

// Two instances share one database; neither can see, change or write the
// other's rows, and a connection that never identified itself sees nothing.
func TestIsolation(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	a, b := open(t, db, "inst_A"), open(t, db, "inst_B")
	box, _ := secretbox.New(hexKey)

	_ = a.EnsureOwner(ctx, 1)
	_, _ = a.TouchUser(ctx, 100)
	_ = a.Ban(ctx, 100, 1, "x")
	la, _ := a.AddLock(ctx, -1001, "A", own(""))
	ta, _ := a.AddUploaderTarget(ctx, box, "A", "a_uploader_bot", "up-A")
	ca, _ := a.AddCode(ctx, ta.ID, "slug", "T", "")
	_ = a.SetSetting(ctx, "welcome", "A")
	_ = a.Bump(ctx, store.KindEntered, "", ta.ID, time.Now())

	// B sees nothing of A
	if _, err := b.Admin(ctx, 1); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B sees A's admin", err)
	}
	if _, err := b.User(ctx, 100); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B sees A's user")
	}
	if ls, _ := b.Locks(ctx); len(ls) != 0 {
		t.Fatal("B sees A's locks")
	}
	if ts, _ := b.Targets(ctx); len(ts) != 0 {
		t.Fatal("B sees A's targets")
	}
	if _, _, err := b.TargetKey(ctx, box, ta.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B reads A's key", err)
	}
	if _, n, _ := b.ListCodes(ctx, store.CodeFilter{}); n != 0 {
		t.Fatal("B lists A's codes")
	}
	if _, _, err := b.Resolve(ctx, ca.Code); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B resolves A's code", err)
	}
	if err := b.DeleteCode(ctx, ca.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if v, _ := b.Setting(ctx, "welcome"); v != "" {
		t.Fatal("B sees A's setting")
	}
	if st, _ := b.Stats(ctx, 7, time.Now()); len(st) != 0 {
		t.Fatal("B sees A's stats")
	}
	if us, n, _ := b.ListUsers(ctx, store.UserFilter{}); len(us) != 0 || n != 0 {
		t.Fatal("B lists A's users")
	}
	// B cannot change or delete A's rows by id
	if err := b.DeleteLock(ctx, la.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if err := b.SetTargetEnabled(ctx, ta.ID, false); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if err := b.DeleteTarget(ctx, ta.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if _, err := b.PatchLock(ctx, la.ID, store.LockPatch{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if err := b.Unban(ctx, 100); err != nil { // no-op, not an error: nothing matched
		t.Fatal(err)
	}
	if u, _ := a.User(ctx, 100); !u.Banned {
		t.Fatal("B lifted A's ban")
	}
	// the same chat and username may exist in both (unique is per instance)
	if _, err := b.AddLock(ctx, -1001, "B", own("")); err != nil {
		t.Fatal(err)
	}
	if _, err := b.AddUploaderTarget(ctx, box, "B", "a_uploader_bot", "up-B"); err != nil {
		t.Fatal(err)
	}
	if err := b.EnsureOwner(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ChangeAdmin(ctx, 2, 1, &admin.Perms{}); err != nil {
		t.Fatal(err)
	}
	if o, _ := a.Admin(ctx, 1); !o.IsOwner {
		t.Fatal("B changed A's admin")
	}

	// raw SQL through the app role: forging another instance is refused
	app, _ := pgx.Connect(ctx, db.AppDSN)
	defer app.Close(ctx)
	// unidentified connection: zero rows, for every table
	for _, tbl := range []string{"admins", "users", "targets", "codes", "locks", "settings", "stats_daily"} {
		var n int
		if err := app.QueryRow(ctx, `select count(*) from `+tbl).Scan(&n); err != nil || n != 0 {
			t.Fatalf("unidentified connection sees %d rows of %s (%v)", n, tbl, err)
		}
	}
	_, _ = app.Exec(ctx, `select set_config('guardian.instance','inst_B',false)`)
	for _, q := range []string{
		`insert into users (instance_id, telegram_id) values ('inst_A', 555)`,
		`insert into locks (instance_id, chat_id) values ('inst_A', -77)`,
		`insert into codes (instance_id, code, target_id) values ('inst_A', 'forged1', 1)`,
		`insert into settings (instance_id, key, value) values ('inst_A','k','v')`,
		`insert into admins (instance_id, telegram_id) values ('inst_A', 556)`,
		`insert into stats_daily (instance_id, day, kind) values ('inst_A', now(), 'entered')`,
	} {
		if _, err := app.Exec(ctx, q); err == nil {
			t.Fatalf("forged write accepted: %s", q)
		}
	}
	// B moving its own row to A is refused (with check)
	if _, err := app.Exec(ctx, `update users set instance_id = 'inst_A'`); err == nil {
		// no rows of B's users exist, so nothing to move; try a lock
		if _, err := app.Exec(ctx, `update locks set instance_id = 'inst_A'`); err == nil {
			t.Fatal("moved a row to another instance")
		}
	}
	// the app role is not the owner and cannot bypass RLS or change schema
	var super, bypass bool
	_ = app.QueryRow(ctx, `select rolsuper, rolbypassrls from pg_roles where rolname = current_user`).Scan(&super, &bypass)
	if super || bypass {
		t.Fatal("the app role bypasses RLS")
	}
	if _, err := app.Exec(ctx, `alter table users disable row level security`); err == nil {
		t.Fatal("the app role can switch RLS off")
	}
	if _, err := app.Exec(ctx, `drop table users`); err == nil {
		t.Fatal("the app role can drop tables")
	}
	// every table has FORCE RLS
	owner, _ := pgx.Connect(ctx, db.OwnerDSN)
	defer owner.Close(ctx)
	var unforced int
	_ = owner.QueryRow(ctx, `select count(*) from pg_class c join pg_namespace n on n.oid=c.relnamespace
		where n.nspname='public' and c.relkind='r' and c.relname <> 'schema_migrations' and not (c.relrowsecurity and c.relforcerowsecurity)`).Scan(&unforced)
	if unforced != 0 {
		t.Fatalf("%d tables without forced RLS", unforced)
	}
}
