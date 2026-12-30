package web_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/kit/wallet"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/store"
)

func TestBroadcastsAreForAdminsOfTheCustomersOnly(t *testing.T) {
	r := setup(t)
	r.addAdmin(2, admin.Perms{Stats: true, Settings: true, Payments: true, Catalog: true})
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/broadcasts"}, {"POST", "/api/broadcasts"}, {"POST", "/api/broadcasts/preview"},
		{"POST", "/api/broadcasts/1/pause"}, {"POST", "/api/broadcasts/1/resume"}, {"POST", "/api/broadcasts/1/cancel"},
		{"POST", "/api/broadcasts/draft"}, {"POST", "/api/broadcasts/1/confirm"}, {"POST", "/api/broadcasts/1/delete-messages"},
	} {
		r.refused(2, c.method, c.path, map[string]any{"text": "x"}, 403, "forbidden")
		r.refused(99, c.method, c.path, map[string]any{"text": "x"}, 403, "")
	}
	if len(r.said.to(2)) != 0 {
		t.Fatal("a refused preview was sent")
	}
}

func TestABroadcastIsPreviewedCountedSentAndAudited(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	for _, u := range []int64{10, 11} {
		if _, _, err := r.st.EnsureUser(ctx, u, ""); err != nil {
			t.Fatal(err)
		}
	}
	list := r.ok(owner, "GET", "/api/broadcasts", nil)
	if list["audiences"].(map[string]any)["all"] != float64(2) || len(list["items"].([]any)) != 0 {
		t.Fatal(list)
	}
	r.refused(owner, "POST", "/api/broadcasts/preview", map[string]any{"text": " "}, 400, "invalid")
	r.ok(owner, "POST", "/api/broadcasts/preview", map[string]any{"text": "سلام"})
	if len(r.said.to(owner)) != 1 || len(r.said.to(10)) != 0 {
		t.Fatal("the preview goes to the asking admin only")
	}
	body := map[string]any{"key": "k1", "audience": "all", "text": "سلام"}
	b := r.ok(owner, "POST", "/api/broadcasts", body)["broadcast"].(map[string]any)
	if b["total"] != float64(2) || b["left"] != float64(2) || b["status"] != "running" {
		t.Fatal(b)
	}
	r.refused(owner, "POST", "/api/broadcasts", map[string]any{"key": "k2", "audience": "all", "text": "x"}, 409, "busy")
	r.refused(owner, "POST", "/api/broadcasts", map[string]any{"key": "k3", "audience": "never", "text": ""}, 400, "invalid")
	r.ok(owner, "POST", "/api/broadcasts/1/pause", nil)
	r.refused(owner, "POST", "/api/broadcasts/1/pause", nil, 409, "state")
	r.ok(owner, "POST", "/api/broadcasts/1/resume", nil)
	if err := r.news.Drive(ctx); err != nil {
		t.Fatal(err)
	}
	items := r.ok(owner, "GET", "/api/broadcasts", nil)["items"].([]any)
	got := items[0].(map[string]any)
	if got["status"] != "done" || got["sent"] != float64(2) || got["left"] != float64(0) {
		t.Fatal(got)
	}
	r.refused(owner, "POST", "/api/broadcasts/1/cancel", nil, 409, "state")
	r.refused(owner, "POST", "/api/broadcasts/9/cancel", nil, 404, "not_found")
	if audits(r, "broadcast.start") != 1 || audits(r, "broadcast.pause") != 1 || audits(r, "broadcast.resume") != 1 {
		t.Fatal("one audit line per change")
	}
}

func TestTheGeneralSettingsRouteCannotWriteSalesValues(t *testing.T) {
	r := setup(t)
	// one at a time they would slip past «least ≤ most»
	out := r.refused(owner, "PUT", "/api/settings", map[string]any{"values": map[string]string{"custom_gb_min": "500"}}, 400, "invalid")
	if out["field"] != "custom_gb_min" {
		t.Fatal(out)
	}
	for _, key := range []string{"custom_on", "trial_mb", "referral_percent"} {
		r.refused(owner, "PUT", "/api/settings", map[string]any{"values": map[string]string{key: "1", "grace_days": "9"}}, 400, "invalid")
	}
	stored, err := r.st.Settings(context.Background())
	if err != nil || len(stored) != 0 {
		t.Fatal("nothing may be written", stored, err)
	}
}

func TestReferralMoneyIsNeverShownOrCountedAsTopUpOrSale(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	if _, _, err := r.st.EnsureUser(ctx, 10, "inviter"); err != nil {
		t.Fatal(err)
	}
	for _, m := range []wallet.Move{
		{User: 10, Currency: "IRT", Delta: 500, Reason: wallet.ReasonTopup, Ref: store.RefReferral + "1"},
		{User: 10, Currency: "IRT", Delta: -200, Reason: wallet.ReasonPurchase, Ref: "referral-reversal:1"},
	} {
		tx, err := r.st.Pool().Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := wallet.Apply(ctx, tx, m); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	ledger := r.ok(owner, "GET", "/api/users/10", nil)["ledger"].([]any)
	if ledger[0].(map[string]any)["reason"] != "referral_reversal" || ledger[1].(map[string]any)["reason"] != "referral_reward" {
		t.Fatal(ledger)
	}
	sum := r.ok(owner, "GET", "/api/summary", nil)
	if len(sum["sales_today"].(map[string]any)) != 0 || len(sum["sales_7d"].(map[string]any)) != 0 {
		t.Fatal(sum)
	}
}

func TestMembersShowWhoInvitedThemAndTheQueueHoldsOnlyWhatWaits(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	if _, _, err := r.st.EnsureUser(ctx, 10, "inviter"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.st.EnsureInvitedUser(ctx, 11, "friend", 10); err != nil {
		t.Fatal(err)
	}
	if err := r.st.Seen(ctx, 11); err != nil {
		t.Fatal(err)
	}
	for _, u := range r.ok(owner, "GET", "/api/users", nil)["items"].([]any) {
		m := u.(map[string]any)
		if m["telegram_id"] == float64(11) && (m["inviter_name"] != "inviter" || m["last_seen_at"] == nil) {
			t.Fatal(m)
		}
	}
	for i, q := range []string{
		`insert into orders (user_id, kind, idempotency_key, amount_minor, currency) values (10, 'buy', 'plain', 1, 'IRT')`,
		`insert into orders (user_id, kind, idempotency_key, amount_minor, currency) values (10, 'buy', 'receipt', 1, 'IRT')`,
		`insert into payments (order_id, method, amount_minor, currency, receipt_file_id)
			select id, 'card', 1, 'IRT', 'f' from orders where idempotency_key = 'receipt'`,
		`insert into orders (user_id, kind, idempotency_key, amount_minor, currency, status) values (10, 'buy', 'paid', 1, 'IRT', 'paid')`,
	} {
		if _, err := r.st.Pool().Exec(ctx, q); err != nil {
			t.Fatal(i, err)
		}
	}
	items := r.ok(owner, "GET", "/api/orders?queue=1", nil)["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["id"] != float64(2) {
		t.Fatal(items)
	}
}

func TestASwitchedOffBroadcastSendsNothingAndCanStillBeStopped(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	if _, _, err := r.st.EnsureUser(ctx, 10, ""); err != nil {
		t.Fatal(err)
	}
	r.ok(owner, "POST", "/api/broadcasts", map[string]any{"key": "k1", "audience": "all", "text": "سلام"})
	r.ok(owner, "PUT", "/api/features/broadcast", map[string]any{"value": "0"})
	if err := r.news.Drive(ctx); err != nil {
		t.Fatal(err)
	}
	if len(r.said.to(10)) != 0 {
		t.Fatal("sent while off")
	}
	r.refused(owner, "POST", "/api/broadcasts/preview", map[string]any{"text": "x"}, 403, "off")
	r.refused(owner, "POST", "/api/broadcasts", map[string]any{"key": "k2", "audience": "all", "text": "x"}, 403, "off")
	r.ok(owner, "POST", "/api/broadcasts/1/pause", nil)
	r.refused(owner, "POST", "/api/broadcasts/1/resume", nil, 403, "off")
	r.ok(owner, "POST", "/api/broadcasts/1/cancel", nil)
}

func TestACopyIsDraftedTakenFromTheBotAndConfirmed(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	if _, _, err := r.st.EnsureUser(ctx, 10, ""); err != nil {
		t.Fatal(err)
	}
	draft := map[string]any{"kind": "copy", "audience": "all", "pin": true, "auto_delete_minutes": 30}
	r.refused(owner, "POST", "/api/broadcasts/draft", map[string]any{"kind": "text", "audience": "all"}, 400, "invalid")
	b := r.ok(owner, "POST", "/api/broadcasts/draft", draft)["broadcast"].(map[string]any)
	if b["status"] != "awaiting" || b["pin"] != true || b["auto_delete_minutes"] != float64(30) {
		t.Fatal(b)
	}
	r.refused(owner, "POST", "/api/broadcasts/1/confirm", nil, 409, "state")
	if taken, err := r.st.TakeBroadcastSource(ctx, owner, owner, 5, "عکس"); err != nil || !taken {
		t.Fatal(taken, err)
	}
	if taken, err := r.st.TakeBroadcastSource(ctx, owner, owner, 6, "دومی"); err != nil || taken {
		t.Fatal("a second message was taken", err)
	}
	got := r.ok(owner, "POST", "/api/broadcasts/1/confirm", nil)["broadcast"].(map[string]any)
	if got["status"] != "running" || got["text"] != "عکس" {
		t.Fatal(got)
	}
	r.ok(owner, "POST", "/api/broadcasts/1/cancel", nil)
}
