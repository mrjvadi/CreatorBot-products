package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

// Every table of the schema: this list must name them all (the next test
// proves it), and for each one what instance A writes B never sees.
var tenantTables = []string{"admins", "panels", "locations", "location_panels", "categories", "products",
	"product_locations", "users", "services", "orders", "payments", "stock_items", "settings", "audit_log", "wallet_balances", "wallet_ledger", "payment_messages", "service_actions", "sub_page",
	"discount_codes", "discount_uses", "trial_claims", "referral_rewards",
	"broadcasts", "broadcast_recipients", "posts", "broadcast_messages", "code_tries", "api_tokens", "backup_config", "share_alerts",
	"configs", "config_locations", "config_categories", "config_hosts", "service_configs",
	"bot_text_state", "bot_texts", "bot_text_history", "bot_text_failures", "locks", "bot_user_lang",
	"subs", "sub_items", "sub_info_lines", "service_accounts",
	"pay_methods", "pay_cards", "pay_access", "pay_details", "pay_deposits", "pay_events"}

func TestTwoTenantsNeverSeeEachOther(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	a, b := open(t, db, "inst_A"), open(t, db, "inst_B")

	_ = a.EnsureOwner(ctx, 1)
	p, _ := a.CreatePanel(ctx, input("de-1"))
	m, _ := a.CreatePanel(ctx, store.PanelInput{Name: "stock", Kind: panel.KindManual, Enabled: true})
	_, _ = a.ImportStock(ctx, m.ID, []string{"vless://x"})
	loc, _ := a.CreateLocation(ctx, store.LocationInput{Label: "Germany", Visible: true, PanelIDs: []int{p.ID}})
	cat, _ := a.CreateCategory(ctx, store.CategoryInput{Title: "Monthly", Visible: true})
	prod, _ := a.CreateProduct(ctx, store.ProductInput{CategoryID: &cat.ID, Title: "x", Days: 30, PriceMinor: 1, Currency: "IRT", LocationIDs: []int{loc.ID}})
	_ = a.SetSetting(ctx, "grace_days", "9")
	mustExec(t, a.Pool(), `insert into bot_user_lang (user_id, lang) values (7, 'en')`)
	mustExec(t, a.Pool(), `insert into configs (panel_id, remote_ref) select id, 'x' from panels limit 1`)
	mustExec(t, a.Pool(), `insert into config_locations (config_id, location_id) select c.id, l.id from configs c, locations l on conflict do nothing`)
	mustExec(t, a.Pool(), `insert into config_categories (config_id, category_id) select c.id, k.id from configs c, categories k limit 1`)
	mustExec(t, a.Pool(), `insert into config_hosts (config_id, remark) select id, 'h' from configs limit 1`)
	_ = a.Audit(ctx, 1, "panel.create", "panel:1", nil)
	if err := seedService(t, a, p.ID, 7, "vpn_abc123"); err != nil {
		t.Fatal(err)
	}
	pool := a.Pool()
	mustExec(t, pool, `insert into orders (user_id, kind, idempotency_key, amount_minor, currency) values (7,'buy','k1',1,'IRT')`)
	mustExec(t, pool, `insert into payments (order_id, method, amount_minor, currency) select id, 'card', 1, 'IRT' from orders`)
	mustExec(t, pool, `insert into service_actions (key, service_id, action, actor) select 'key-seed-001', id, 'add_gb', 1 from services`)
	mustExec(t, pool, `insert into payment_messages (payment_id, chat_id, message_id, role) select id, 7, 1, 'user' from payments`)
	if _, _, err := a.AdjustWallet(ctx, 7, "IRT", 5, 1, "seed"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, pool, `insert into discount_codes (code, percent) values ('SEED', 10)`)
	mustExec(t, pool, `insert into discount_uses (order_id, code_id, user_id) select o.id, c.id, 7 from orders o, discount_codes c`)
	mustExec(t, pool, `insert into trial_claims (user_id) values (7)`)
	mustExec(t, pool, `insert into referral_rewards (order_id, inviter_id, invitee_id, amount_minor, currency) select id, 7, 8, 1, 'IRT' from orders`)

	mustExec(t, pool, `insert into broadcasts (client_key, audience, body, status, created_by) values ('seed', 'all', 'x', 'paused', 1)`)
	mustExec(t, pool, `insert into broadcast_recipients (broadcast_id, telegram_id) select id, 7 from broadcasts`)
	// posts mirrors the row above (the upgrade's trigger)
	mustExec(t, pool, `insert into broadcast_messages (broadcast_id, telegram_id, message_id) select id, 7, 1 from posts`)
	mustExec(t, pool, `insert into locks (chat_id) values (-100)`)
	mustExec(t, pool, `insert into code_tries (user_id, at) values (7, now())`)
	mustExec(t, pool, `insert into api_tokens (name, prefix, hash, created_by) values ('seed', 'vpn_x', decode(repeat('ab', 32), 'hex'), 1)`)
	mustExec(t, pool, `insert into backup_config (every_hours) values (0)`)
	mustExec(t, pool, `insert into service_configs (service_id, config_id) select s.id, c.id from services s, configs c limit 1`)
	mustExec(t, pool, `insert into subs (name) values ('seed')`)
	mustExec(t, pool, `insert into sub_items (sub_id, config_id) select b.id, c.id from subs b, configs c limit 1`)
	mustExec(t, pool, `insert into sub_info_lines (sub_id, text) select id, 'x' from subs limit 1`)
	mustExec(t, pool, `insert into service_accounts (service_id, panel_id, username) select id, panel_id, remote_username from services`)
	mustExec(t, pool, `insert into share_alerts (service_id, addresses, alerted_at) select id, 3, now() from services`)

	mustExec(t, pool, `insert into bot_text_state (version) values (1)`)
	mustExec(t, pool, `insert into bot_texts (key, value) values ('welcome', 'a')`)
	mustExec(t, pool, `insert into bot_text_history (key, value, hidden, actor) values ('welcome', 'a', false, 1)`)
	mustExec(t, pool, `insert into bot_text_failures (key, reason) values ('welcome', 'invalid')`)

	if err := a.SaveSubPage(ctx, store.SubPage{Brand: "A brand", Look: store.LookNight, Logo: []byte("a-logo")}, false); err != nil {
		t.Fatal(err)
	}
	var svcID int64
	if err := pool.QueryRow(ctx, `select id from services limit 1`).Scan(&svcID); err != nil {
		t.Fatal(err)
	}
	token, err := a.SubToken(ctx, svcID)
	if err != nil {
		t.Fatal(err)
	}

	seedPayTables(t, pool)

	// A has a row in every table …
	for _, tb := range tenantTables {
		if n := count(t, a, tb); n == 0 {
			t.Errorf("setup: A has no row in %s", tb)
		}
		// … and B sees none of them.
		if n := count(t, b, tb); n != 0 {
			t.Errorf("B sees %d rows of A's %s", n, tb)
		}
	}
	// B cannot change or remove A's rows by id, through the store
	if _, err := b.Panel(ctx, p.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B reads A's panel", err)
	}
	if _, err := b.UpdatePanel(ctx, p.ID, store.PanelPatch{Name: "hijack", Enabled: true}); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B updated A's panel", err)
	}
	if _, err := b.PanelConfig(ctx, p.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B read A's panel secrets", err)
	}
	if err := b.DeletePanel(ctx, p.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B deleted A's panel", err)
	}
	if _, err := b.Product(ctx, prod.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B reads A's product", err)
	}
	if _, err := b.Location(ctx, loc.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B reads A's location", err)
	}
	if _, err := b.Stock(m.ID).Claim(ctx, "thief_01"); !errors.Is(err, panel.ErrOutOfStock) {
		t.Fatal("B claimed A's stock", err)
	}
	if _, err := b.ChangeAdmin(ctx, 1, 2, &admin.Perms{}); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B changed A's admins", err)
	}
	// the public page: B resolves no token of A's and keeps its own design
	if _, err := b.ServiceBySubToken(ctx, token); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B resolved A's page token", err)
	}
	if _, err := b.RotateSubToken(ctx, svcID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("B replaced A's page token", err)
	}
	if got, err := b.SubPage(ctx); err != nil || got.Brand != "" || got.Logo != nil {
		t.Fatal("B reads A's page design", got.Brand, err)
	}
	if err := b.SaveSubPage(ctx, store.SubPage{Brand: "B brand", Look: store.LookLight}, false); err != nil {
		t.Fatal(err)
	}
	if got, err := a.SubPage(ctx); err != nil || got.Brand != "A brand" || string(got.Logo) != "a-logo" {
		t.Fatal("B's design replaced A's", got.Brand, err)
	}
	if _, err := a.ServiceBySubToken(ctx, token); err != nil {
		t.Fatal("A lost its own page", err)
	}
	// B cannot even plant a row under A's name
	if _, err := b.Pool().Exec(ctx, `insert into settings (instance_id, key, value) values ('inst_A', 'k', 'v')`); err == nil {
		t.Fatal("B wrote a row for instance A")
	}
	// A kept everything
	if n := count(t, a, "panels"); n != 2 {
		t.Fatalf("A lost panels: %d", n)
	}
	// the same names in two tenants are two rows
	if _, err := b.CreatePanel(ctx, input("de-1")); err != nil {
		t.Fatal("B cannot reuse A's panel name", err)
	}
}

func mustExec(t *testing.T, pool *pgxpool.Pool, q string) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), q); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, s *store.Store, table string) int {
	t.Helper()
	var n int
	if err := s.Pool().QueryRow(context.Background(), `select count(*) from `+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A new table cannot ship without isolation: every table that has an
// instance_id column must have RLS enabled AND forced, and a policy.
func TestEveryTableIsUnderForcedRowLevelSecurityAndTheListAboveIsComplete(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	c, err := pgx.Connect(ctx, db.OwnerDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	rows, err := c.Query(ctx, `select c.relname, c.relrowsecurity, c.relforcerowsecurity,
		(select count(*) from pg_policy p where p.polrelid = c.oid)
		from pg_class c join pg_namespace n on n.oid = c.relnamespace
		where n.nspname = 'public' and c.relkind = 'r' and c.relname <> 'schema_migrations' order by 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	known := map[string]bool{}
	for _, tb := range tenantTables {
		known[tb] = true
	}
	for rows.Next() {
		var name string
		var rls, force bool
		var policies int
		if err := rows.Scan(&name, &rls, &force, &policies); err != nil {
			t.Fatal(err)
		}
		if !rls || !force || policies == 0 {
			t.Errorf("table %s: rls=%v forced=%v policies=%d", name, rls, force, policies)
		}
		if !known[name] {
			t.Errorf("table %s is not in tenantTables: add it so its isolation is tested", name)
		}
		delete(known, name)
	}
	for name := range known {
		t.Errorf("tenantTables names %s, which the schema does not have", name)
	}
}

// seedPayTables puts one row in each table of the payment engine.
func seedPayTables(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	mustExec(t, pool, `insert into pay_methods (kind, public_id) values ('card', 'seedseedseedseed1')`)
	mustExec(t, pool, `insert into pay_cards (method_id, number) select id, '6037' from pay_methods`)
	mustExec(t, pool, `insert into pay_access (method_id, user_id, mode) select id, 7, 'allow' from pay_methods`)
	mustExec(t, pool, `insert into pay_details (payment_id, order_ref, user_id, kind, price_minor, currency, asked_minor,
		asked_currency, state) select id, '1', 7, 'card', 1, 'IRT', 1, 'IRT', 'open' from payments limit 1`)
	mustExec(t, pool, `insert into pay_deposits (source, external_id, received_at, status) values ('forapp', 'x', now(), 'ignored')`)
	mustExec(t, pool, `insert into pay_events (payment_id, kind) select id, 'seed' from payments limit 1`)
}
