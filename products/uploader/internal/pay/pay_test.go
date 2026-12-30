package pay

import (
	"testing"
	"time"
)

func TestPrice(t *testing.T) {
	cases := []struct {
		in  string
		c   Currency
		out int64
		ok  bool
	}{
		{"50000", IRT, 50000, true}, {"50,000", IRT, 50000, true}, {"1.5", IRT, 0, false},
		{"1.5", TON, 1500000000, true}, {"0.000000001", TON, 1, true}, {"0.0000000001", TON, 0, false},
		{"2.25", TRON, 2250000, true}, {"abc", IRT, 0, false}, {"", IRT, 0, false}, {"-5", IRT, 0, false}, {"100", XTR, 100, true},
	}
	for _, c := range cases {
		got, err := ParsePrice(c.in, c.c)
		if (err == nil) != c.ok || (c.ok && got != c.out) {
			t.Errorf("ParsePrice(%q,%s) = %d, %v", c.in, c.c, got, err)
		}
	}
	if FormatPrice(1500000000, TON) != "1.5" || FormatPrice(2, TON) != "0.000000002" || FormatPrice(7, IRT) != "7" {
		t.Fatal("FormatPrice")
	}
}

func TestStateMachine(t *testing.T) {
	if !CanMove(Pending, Confirmed) || !CanMove(Confirmed, Refunded) {
		t.Fatal("legal moves refused")
	}
	for _, m := range [][2]Status{{Confirmed, Pending}, {Rejected, Confirmed}, {Refunded, Confirmed}, {Failed, Confirmed}, {Pending, Refunded}} {
		if CanMove(m[0], m[1]) {
			t.Errorf("%s -> %s allowed", m[0], m[1])
		}
	}
}

func TestEntitlement(t *testing.T) {
	if _, ok, _ := ParseEntitlement(""); ok {
		t.Fatal("free parsed as required")
	}
	e, ok, err := ParseEntitlement("plan:12")
	if err != nil || !ok || e.PlanID != 12 || e.String() != "plan:12" {
		t.Fatal(e, ok, err)
	}
	if e, _, _ := ParseEntitlement("any"); !e.Any {
		t.Fatal("any")
	}
	for _, bad := range []string{"plan:", "plan:x", "gold", "plan:0"} {
		if _, _, err := ParseEntitlement(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestPlanValidate(t *testing.T) {
	ok := Plan{Title: "m", PriceMinor: 1, Currency: IRT, DurationDays: 30}
	if ok.Validate() != nil {
		t.Fatal("valid plan refused")
	}
	for _, p := range []Plan{{Title: "", PriceMinor: 1, Currency: IRT, DurationDays: 1}, {Title: "a", PriceMinor: 0, Currency: IRT, DurationDays: 1}, {Title: "a", PriceMinor: 1, Currency: "USD", DurationDays: 1}, {Title: "a", PriceMinor: 1, Currency: IRT, DurationDays: -1}, {Title: "a", PriceMinor: 1, Currency: IRT, DurationDays: 3651}} {
		if p.Validate() == nil {
			t.Errorf("%+v accepted", p)
		}
	}
}

func TestLifetimePlan(t *testing.T) {
	p := Plan{Title: "forever", PriceMinor: 1, Currency: IRT, DurationDays: 0}
	if err := p.Validate(); err != nil {
		t.Fatalf("a lifetime plan (0 days) was refused: %v", err)
	}
	if !p.Lifetime() || (Plan{DurationDays: 30}).Lifetime() {
		t.Fatal("Lifetime() must be true only for 0 days")
	}
	if !IsForever(Forever) || IsForever(Forever.AddDate(-1, 0, 0)) || IsForever(time.Now().AddDate(50, 0, 0)) {
		t.Fatal("IsForever is wrong")
	}
}
