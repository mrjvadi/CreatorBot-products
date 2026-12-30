package payment_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/payments/payhttp"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
)

const (
	secondCard = "6219861034529007"
	thirdCard  = "5022291088888886"
)

// oldRows are the rows an earlier version reads.
func (r *rig) oldRows(t *testing.T, keys ...string) []string {
	t.Helper()
	out := make([]string, len(keys))
	for i, k := range keys {
		v, err := r.st.Setting(context.Background(), k)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = v
	}
	return out
}

func (r *rig) wantCardRows(t *testing.T, when, number, on string) {
	t.Helper()
	got := r.oldRows(t, payment.KeyCardNumber, "pay.on.card")
	if got[0] != number || got[1] != on {
		t.Fatalf("%s: rows %q, want %q %q", when, got, number, on)
	}
}

// oldWrites is an earlier version saving its own settings after a rollback.
func (r *rig) oldWrites(t *testing.T, rows map[string]string) {
	t.Helper()
	for k, v := range rows {
		if err := r.st.SetSetting(context.Background(), k, v); err != nil {
			t.Fatal(err)
		}
	}
}

func (r *rig) panelCard(t *testing.T, in payments.CardInput) int64 {
	t.Helper()
	ctx := context.Background()
	id, err := r.svc.Engine().SaveCard(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if in.ID != 0 {
		id = in.ID
	}
	r.svc.PanelChanged(ctx, 1, payhttp.Change{Action: payhttp.ChangedCard, Kind: payments.KindCard, ID: id})
	return id
}

func (r *rig) enabledNumbers(t *testing.T) (out []string) {
	t.Helper()
	cards, err := r.svc.Engine().Cards(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cards {
		if c.Enabled {
			out = append(out, c.Number)
		}
	}
	return out
}

func (r *rig) methodOn(t *testing.T, kind string) bool {
	t.Helper()
	m, err := r.svc.Engine().Method(context.Background(), kind)
	if err != nil {
		t.Fatal(err)
	}
	return m.Enabled
}

// startWithCard is a first upgrade of a bot that took card payments.
func startWithCard(t *testing.T) *rig {
	r := newRig(t, false)
	r.oldWrites(t, map[string]string{"pay.on.card": "1", payment.KeyCardNumber: testCard, payment.KeyCardHolder: "H"})
	r.takeOver(t)
	return r
}

func TestEveryCardChangeIsMirrored(t *testing.T) {
	r := startWithCard(t)
	ctx := context.Background()
	r.wantCardRows(t, "first upgrade", testCard, "1")
	first, err := r.svc.Engine().Cards(ctx)
	if err != nil || len(first) != 1 {
		t.Fatal(first, err)
	}
	second := r.panelCard(t, payments.CardInput{Number: secondCard, Enabled: true})
	r.wantCardRows(t, "second card added", testCard, "1")
	r.panelCard(t, payments.CardInput{ID: first[0].ID, Holder: "H", Enabled: false})
	r.wantCardRows(t, "first card off", secondCard, "1")
	r.panelCard(t, payments.CardInput{ID: second, Enabled: false})
	r.wantCardRows(t, "every card off", "", "0")
	r.takeOver(t)
	r.wantCardRows(t, "a restart changes nothing", "", "0")
	if got := r.enabledNumbers(t); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestAChangeMadeByAnEarlierVersionIsTakenBackOnce(t *testing.T) {
	r := startWithCard(t)
	ctx := context.Background()

	// the earlier version replaces the card and switches it off
	r.oldWrites(t, map[string]string{payment.KeyCardNumber: secondCard, "pay.on.card": "0"})
	r.takeOver(t)
	if got := r.enabledNumbers(t); len(got) != 1 || got[0] != secondCard || r.methodOn(t, payments.KindCard) {
		t.Fatal(got)
	}
	// the owner switches it on again here: the next start leaves that alone
	if err := r.svc.SaveSettings(ctx, payment.SettingsPatch{On: map[pay.Method]bool{pay.Card: true}}); err != nil {
		t.Fatal(err)
	}
	r.takeOver(t)
	r.wantCardRows(t, "after a restart", secondCard, "1")
	if !r.methodOn(t, payments.KindCard) {
		t.Fatal("an old change was applied twice")
	}

	// the earlier version removes the card
	r.oldWrites(t, map[string]string{payment.KeyCardNumber: ""})
	r.takeOver(t)
	if got := r.enabledNumbers(t); len(got) != 0 {
		t.Fatal(got)
	}
	r.wantCardRows(t, "removed", "", "0")
}

// A number only the earlier form accepts: money must not keep going to the
// card it replaced.
func TestAnUnusableCardFromAnEarlierVersionSwitchesTheCardOff(t *testing.T) {
	r := startWithCard(t)
	r.oldWrites(t, map[string]string{payment.KeyCardNumber: oddCard})
	r.takeOver(t)
	if r.methodOn(t, payments.KindCard) {
		t.Fatal("still paying to the replaced card")
	}
}

func TestACardTypedInChatIsTheFirstOne(t *testing.T) {
	r := startWithCard(t)
	r.panelCard(t, payments.CardInput{Number: secondCard, Enabled: true})
	number := thirdCard
	if err := r.svc.SaveSettings(context.Background(), payment.SettingsPatch{CardNumber: &number}); err != nil {
		t.Fatal(err)
	}
	if got := r.enabledNumbers(t); len(got) != 2 || got[0] != thirdCard {
		t.Fatal(got)
	}
	r.wantCardRows(t, "typed", thirdCard, "1")
}

// An earlier version knows nothing of the online switch: with it off, the
// gateways must read as off there.
func TestTheOnlineSwitchIsMirroredToTheGateways(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	box, _ := secretbox.New(keyHex)
	if err := r.st.PutGatewaySecret(ctx, box, "zibal", secretValue); err != nil {
		t.Fatal(err)
	}
	r.oldWrites(t, map[string]string{"pay.on.zibal": "1"})
	r.takeOver(t) // a first upgrade: the gateway and the online switch stay on
	row := func() string { return r.oldRows(t, "pay.on.zibal")[0] }
	if row() != "1" {
		t.Fatal(row())
	}
	for _, step := range []struct{ value, want string }{{"0", "0"}, {"1", "1"}} {
		r.oldWrites(t, map[string]string{"feature." + payments.FeatureOnline: step.value})
		r.svc.SwitchesChanged(ctx)
		if row() != step.want || !r.methodOn(t, "zibal") {
			t.Fatal(step, row())
		}
	}
	// switched off by the earlier version itself
	r.oldWrites(t, map[string]string{"pay.on.zibal": "0"})
	r.takeOver(t)
	if r.methodOn(t, "zibal") || row() != "0" {
		t.Fatal("on again after the upgrade", row())
	}
}
