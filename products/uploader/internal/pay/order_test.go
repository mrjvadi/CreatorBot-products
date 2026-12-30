package pay_test

import (
	"testing"

	"github.com/mrjvadi/products/uploader/internal/pay"
)

func TestAnOrderReferenceReadsBack(t *testing.T) {
	for _, o := range []pay.Order{
		{Subject: pay.Subject{Kind: pay.KindPlan, PlanID: 3}, ForCode: "film-1"},
		{Subject: pay.Subject{Kind: pay.KindSeries, SeriesID: 4, DiscountID: 9}},
		{Subject: pay.Subject{Kind: pay.KindEpisode, SeriesID: 4, CodeID: "ep2"}, ForCode: "ep2"},
		{Subject: pay.Subject{Kind: pay.KindTopup, Currency: pay.IRT, Amount: 50000}},
	} {
		got, err := pay.ParseOrder(o.Ref())
		if err != nil || got != o {
			t.Errorf("%q: got %+v, %v", o.Ref(), got, err)
		}
	}
	for _, bad := range []string{"", "plan", "plan|x|0|", "topup|EUR|1", "topup|IRT|0", "episode|1||0|", "other|1|0|"} {
		if _, err := pay.ParseOrder(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
