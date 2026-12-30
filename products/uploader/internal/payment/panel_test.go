package payment_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/payments/bankfeed"
	"github.com/mrjvadi/products/kit/payments/payhttp"
)

// A method switched off on the panel stays off in the row an earlier version
// reads, and the change is in the audit log by field name.
func TestAPanelChangeIsLoggedAndItsSwitchMirrored(t *testing.T) {
	r := newRig(t, false)
	ctx := context.Background()
	save := func(kind string, on bool, values map[string]string) payments.Method {
		t.Helper()
		old, err := r.svc.Engine().Method(ctx, kind)
		if err != nil && !strings.Contains(err.Error(), "not found") {
			t.Fatal(err)
		}
		m, err := r.svc.Engine().SaveMethod(ctx, payments.MethodInput{Kind: kind, Enabled: on, Values: values, Version: old.Version})
		if err != nil {
			t.Fatal(err)
		}
		r.svc.PanelChanged(ctx, 77, payhttp.Change{Action: payhttp.ChangedMethod, Kind: kind, Fields: []string{"enabled"}, Method: &m})
		return m
	}
	row := func(key string) string {
		t.Helper()
		v, err := r.st.Setting(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	// the log is append-only: only the rows after this one are ours
	last := int64(0)
	if seen, err := r.st.AuditLog(ctx, 1, 0); err != nil {
		t.Fatal(err)
	} else if len(seen) == 1 {
		last = seen[0].ID
	}

	save(payments.KindCard, true, nil)
	if row("pay.on.card") != "0" {
		t.Fatal("on without a card", row("pay.on.card"))
	}
	id, err := r.svc.Engine().SaveCard(ctx, payments.CardInput{Number: testCard, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	r.svc.PanelChanged(ctx, 77, payhttp.Change{Action: payhttp.ChangedCard, Kind: payments.KindCard, ID: id, Fields: []string{"number"}})
	if row("pay.on.card") != "1" {
		t.Fatal("not mirrored on", row("pay.on.card"))
	}
	save(payments.KindCard, false, nil)
	if row("pay.on.card") != "0" {
		t.Fatal("not mirrored off")
	}
	save(payments.KindWallet, false, nil)
	if row("pay.on.wallet") != "" {
		t.Fatal("an earlier version has no wallet row")
	}

	log, err := r.st.AuditLog(ctx, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, a := range log {
		if a.ID <= last {
			continue
		}
		got = append(got, a.Action+"|"+a.Target+"|"+a.Detail)
		if a.Actor != 77 || strings.Contains(a.Detail+a.Target, testCard) {
			t.Fatal(a)
		}
	}
	if len(got) != 4 || got[0] != "pay.method|wallet|enabled" || got[3] != "pay.method|card|enabled" {
		t.Fatalf("%q", got)
	}
}

func TestTheBankSMSPageIsInTheMenuWhileItHasAUse(t *testing.T) {
	r := newRig(t, false)
	ctx := context.Background()
	if r.svc.DepositsInMenu(ctx) {
		t.Fatal("offered with SMS off and nothing waiting")
	}
	if err := r.st.SetSetting(ctx, "feature."+payments.FeatureSMS, "1"); err != nil {
		t.Fatal(err)
	}
	if !r.svc.DepositsInMenu(ctx) {
		t.Fatal("not offered with SMS on")
	}
	m, err := r.svc.Engine().SaveMethod(ctx, payments.MethodInput{Kind: payments.KindCard})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Engine().TakeDeposit(ctx, m, bankfeed.Deposit{Source: bankfeed.ForApp, ExternalID: "d1",
		AmountRial: 1_234_560, Recognised: true, ReceivedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.SetSetting(ctx, "feature."+payments.FeatureSMS, "0"); err != nil {
		t.Fatal(err)
	}
	if !r.svc.DepositsInMenu(ctx) {
		list, _ := r.svc.Engine().Deposits(ctx, "", 0)
		t.Fatalf("an unhandled deposit is hidden: %+v", list)
	}
}
