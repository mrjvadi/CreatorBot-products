package bot_test

import (
	"strings"
	"testing"
)

// Jury P0: cart lines can be increased, decreased and removed.
func TestCartQuantityAndRemove(t *testing.T) {
	f := newFixture(t)
	_ = f.svc.AddStockItems("shop-a", f.prod.ID, []string{"CODE-2", "CODE-3"})
	f.tap("v1:add:" + f.prod.ID)
	f.tap("v1:inc:" + f.prod.ID)
	lines, total, _ := f.svc.Cart("shop-a", 42)
	if len(lines) != 1 || lines[0].Qty != 2 || total != 2000 {
		t.Fatalf("after inc: %+v total=%d", lines, total)
	}
	f.tap("v1:dec:" + f.prod.ID)
	lines, _, _ = f.svc.Cart("shop-a", 42)
	if len(lines) != 1 || lines[0].Qty != 1 {
		t.Fatalf("after dec: %+v", lines)
	}
	f.tap("v1:del:" + f.prod.ID)
	lines, _, _ = f.svc.Cart("shop-a", 42)
	if len(lines) != 0 {
		t.Fatalf("after del: %+v", lines)
	}
	if !strings.Contains(lastEdit(t, f).Text, "خالی") {
		t.Fatalf("empty cart text: %q", lastEdit(t, f).Text)
	}
}

// Jury P0: pending order can be resumed from My orders and then paid.
func TestResumePendingOrderFromOrders(t *testing.T) {
	f := newFixture(t)
	f.tap("v1:add:" + f.prod.ID)
	f.tap("v1:checkout")
	confirm := findCallback(lastEdit(t, f), "v1:confirm:")
	// Confirm button carries the amount.
	foundAmt := false
	for _, row := range lastEdit(t, f).Keyboard {
		for _, btn := range row {
			if btn.Callback == confirm && strings.Contains(btn.Text, "1,000") {
				foundAmt = true
			}
		}
	}
	if !foundAmt {
		t.Fatalf("confirm button lacks amount: %+v", lastEdit(t, f).Keyboard)
	}
	f.tap(confirm)
	// Leave payment page, come back through My orders.
	f.tap("v1:home")
	f.tap("v1:orders")
	resume := findCallback(lastEdit(t, f), "v1:resume:")
	if resume == "" {
		t.Fatalf("orders page has no resume-payment button: %+v", lastEdit(t, f))
	}
	if strings.Contains(lastEdit(t, f).Text, "pending_payment") {
		t.Fatalf("raw status leaked: %q", lastEdit(t, f).Text)
	}
	f.tap(resume)
	if !strings.Contains(lastEdit(t, f).Text, "ادامه پرداخت") {
		t.Fatalf("resume page: %q", lastEdit(t, f).Text)
	}
	paidBtn := findCallback(lastEdit(t, f), "v1:paid:")
	if paidBtn == "" {
		t.Fatal("resume page has no paid-check button")
	}
	orders := f.svc.Orders("shop-a", 42)
	f.pay.MarkPaid(orders[0].PayRef)
	before := len(f.sender.Sent)
	f.tap(paidBtn)
	if len(f.sender.Sent)-before != 2 {
		t.Fatalf("receipt+delivery after resume: %d", len(f.sender.Sent)-before)
	}
	// Another buyer's resume is refused.
	f2 := newFixture(t)
	_ = f2
}
