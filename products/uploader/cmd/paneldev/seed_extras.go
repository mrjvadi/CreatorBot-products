package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/store/storetest"
)

// seedExtras writes what the later lanes show: text overrides, reports, audit
// rows, plans, payments in every status, subscribers and one paywalled code.
func seedExtras(ctx context.Context, st *store.Store, exec func(string, ...any) error, owner int64, fp string, ids []code.ID, log *slog.Logger) error {
	// Texts and menu: a few overrides so the page shows "changed" rows.
	if err := st.SetSettings(ctx, map[string]string{
		"text.help":         "برای دریافت فایل، کد را همین‌جا بفرستید. اگر مشکلی بود با پشتیبانی تماس بگیرید.",
		"text.not_found":    "این کد پیدا نشد؛ دوباره بررسی کنید.",
		"menu.on":           "1",
		"menu.newest.on":    "1",
		"menu.search.label": "جستجوی کد",
		"buttons.like":      "1",
		"buttons.report":    "1",
		"spam.delay_s":      "3",
		"start.buttons":     "کانال ما|https://t.me/demo\nپشتیبانی|https://t.me/demo_support",
	}); err != nil {
		return fmt.Errorf("texts: %w", err)
	}

	// Reports: one open, one open on a second code, one handled.
	for i, reporter := range []int64{100020, 100021, 100022} {
		c, err := st.Code(ctx, ids[i+1])
		if err != nil {
			return err
		}
		r, _, err := st.AddReport(ctx, c, reporter)
		if err != nil {
			return fmt.Errorf("report: %w", err)
		}
		if i == 2 {
			if _, err := st.HandleReport(ctx, r.ID, owner, store.ReportDismiss); err != nil {
				return err
			}
		}
	}

	// Audit rows (the table is append-only, so only seed it once).
	if rows, _ := st.AuditLog(ctx, 1, 0); len(rows) == 0 {
		for _, a := range []store.Audit{
			{Actor: owner, Action: "code.delete", Target: "old-pack", Detail: "4 فایل"},
			{Actor: owner, Action: "bulk.protect", Target: "all codes", Detail: "25 کد"},
			{Actor: 7001, Action: "report.dismiss", Target: "demo-02"},
			{Actor: owner, Action: "payment.confirm", Target: "payment 3", Detail: "card"},
			{Actor: owner, Action: "subscriber.revoke", Target: "100030", Detail: "plan 1"},
		} {
			if err := st.WriteAudit(ctx, a); err != nil {
				return err
			}
		}
	}

	// Plans.
	mkPlan := func(title string, price int64, cur pay.Currency, days int, active bool, order int) (pay.Plan, error) {
		return st.CreatePlan(ctx, pay.Plan{Title: title, PriceMinor: price, Currency: cur, DurationDays: days, Active: active, SortOrder: order})
	}
	monthly, err := mkPlan("اشتراک ماهانه", 150000, pay.IRT, 30, true, 1)
	if err != nil {
		return fmt.Errorf("plan: %w", err)
	}
	yearly, err := mkPlan("اشتراک سالانه", 1200000, pay.IRT, 365, true, 2)
	if err != nil {
		return err
	}
	tonPlan, err := mkPlan("بستهٔ TON", 1_500_000_000, pay.TON, 30, true, 3)
	if err != nil {
		return err
	}
	if _, err := mkPlan("طرح قدیمی", 90000, pay.IRT, 7, false, 4); err != nil {
		return err
	}

	// Payments in every status. Created now, then backdated.
	mk := func(user int64, plan pay.Plan, m pay.Method, age time.Duration) (store.Payment, error) {
		p, err := storetest.CreatePayment(ctx, st, user, plan.ID, m, "")
		if err != nil {
			return p, fmt.Errorf("payment: %w", err)
		}
		return p, exec(`update payments set created_at=$2 where id=$1`, p.ID, time.Now().Add(-age))
	}
	now := time.Now()
	// pending card, reference typed
	p1, err := mk(100030, monthly, pay.Card, 3*time.Hour)
	if err != nil {
		return err
	}
	if _, err := storetest.SubmitReceipt(ctx, st, p1.ID, 100030, demoReceiptID, "demo-unique-1", "photo"); err != nil {
		return err
	}
	// pending card, the older kind: a typed reference (still shown as text)
	pOld, err := mk(100040, monthly, pay.Card, 5*time.Hour)
	if err != nil {
		return err
	}
	if _, err := storetest.SubmitReference(ctx, st, pOld.ID, 100040, "4471"); err != nil {
		return err
	}
	// pending card, still waiting for the reference
	if _, err := mk(100031, yearly, pay.Card, 20*time.Minute); err != nil {
		return err
	}
	// pending TON with a tx hash
	p3, err := mk(100032, tonPlan, pay.TONWal, 50*time.Minute)
	if err != nil {
		return err
	}
	if _, err := storetest.SubmitReference(ctx, st, p3.ID, 100032, "9f2c61a4be7d0e3c5a18d4f2b6c07e91"); err != nil {
		return err
	}
	// confirmed (gateway-like and by hand)
	for i, u := range []int64{100033, 100034, 100035} {
		p, err := mk(u, monthly, pay.Card, time.Duration(2+i)*24*time.Hour)
		if err != nil {
			return err
		}
		if _, _, err := storetest.ConfirmPayment(ctx, st, p.ID, owner, fmt.Sprintf("ref-%d", 8000+i), now); err != nil {
			return err
		}
	}
	// rejected, failed, refunded
	pr, err := mk(100036, yearly, pay.Card, 5*24*time.Hour)
	if err != nil {
		return err
	}
	if _, _, err := storetest.RejectPayment(ctx, st, pr.ID, owner, now); err != nil {
		return err
	}
	pf, err := mk(100037, monthly, pay.Zarinpal, 6*24*time.Hour)
	if err != nil {
		return err
	}
	if _, _, err := storetest.FailPayment(ctx, st, pf.ID, now); err != nil {
		return err
	}
	pd, err := mk(100038, monthly, pay.Card, 8*24*time.Hour)
	if err != nil {
		return err
	}
	if _, _, err := storetest.ConfirmPayment(ctx, st, pd.ID, owner, "ref-7001", now); err != nil {
		return err
	}
	if _, _, err := st.RefundPayment(ctx, pd.ID, owner, now); err != nil {
		return err
	}
	// a hand-granted plan
	if _, err := st.GrantPlan(ctx, 100039, yearly.ID, owner, now); err != nil {
		return err
	}
	// a lifetime plan with one subscriber
	forever, err := mkPlan("اشتراک همیشگی", 2500000, pay.IRT, pay.LifetimeDays, true, 5)
	if err != nil {
		return err
	}
	if _, err := st.GrantPlan(ctx, 100041, forever.ID, owner, now); err != nil {
		return err
	}

	// One code behind the paywall (plan) and one for any subscription.
	if err := st.SetEntitlement(ctx, string(ids[14]), fmt.Sprintf("plan:%d", monthly.ID)); err != nil {
		return fmt.Errorf("paywall: %w", err)
	}
	if err := st.SetEntitlement(ctx, string(ids[15]), "any"); err != nil {
		return err
	}
	log.Info("seeded extras", "plans", 4)
	return seedWalletSeries(ctx, st, exec, owner, fp, log)
}
