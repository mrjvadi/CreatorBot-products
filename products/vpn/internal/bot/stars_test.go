package bot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/stars"
	"github.com/mrjvadi/products/vpn/internal/bot"
)

type answerer struct{ answers []bool }

func (a *answerer) AnswerPreCheckout(_ context.Context, _ string, ok bool, _ string) error {
	a.answers = append(a.answers, ok)
	return nil
}

func TestStarsEventsFromTheSnifferAnswerTheCheckoutAndServeThePaymentOnce(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	_ = r.st.SetSetting(ctx, "stars_rate", "300")
	r.say(cust, "/start")
	r.press(cust, "b:l")
	r.press(cust, find(t, r.tg.last(cust), "b:p:"))
	r.press(cust, find(t, r.tg.last(cust), "b:c:"))
	r.press(cust, find(t, r.tg.last(cust), "y:s:"))
	ans := &answerer{}
	sink := bot.StarsSink{Sales: r.sales, API: ans}
	sink.OnPreCheckout(ctx, stars.PreCheckout{ID: "q1", FromID: cust, Currency: "XTR", TotalAmount: 4, Payload: "pay:1"})
	sink.OnPreCheckout(ctx, stars.PreCheckout{ID: "q2", FromID: cust, Currency: "XTR", TotalAmount: 1, Payload: "pay:1"})
	if len(ans.answers) != 2 || !ans.answers[0] || ans.answers[1] {
		t.Fatalf("answers = %v", ans.answers)
	}
	paid := stars.Paid{FromID: cust, Currency: "XTR", TotalAmount: 4, Payload: "pay:1", ChargeID: "CH-9"}
	sink.OnPaid(ctx, paid)
	sink.OnPaid(ctx, paid)
	if r.accounts() != 1 || countKind(r, "photo") != 1 {
		t.Fatalf("accounts %d photos %d", r.accounts(), countKind(r, "photo"))
	}
	if !strings.Contains(r.tg.to(cust)[len(r.tg.to(cust))-1].text, "vpn_") {
		t.Fatal("the customer did not get the account")
	}
}
