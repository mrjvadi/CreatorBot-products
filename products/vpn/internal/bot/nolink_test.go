package bot_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/store"
)

func buy(t *testing.T, r *rig) {
	t.Helper()
	r.fund(cust, 1000)
	r.say(cust, "/start")
	r.press(cust, "b:l")
	r.press(cust, find(t, r.tg.last(cust), "b:p:"))
	r.press(cust, find(t, r.tg.last(cust), "b:c:"))
	r.press(cust, find(t, r.tg.last(cust), "y:w:"))
}

func all(r *rig, user int64) string {
	s := ""
	for _, m := range r.tg.to(user) {
		s += m.text + "\n"
	}
	return s
}

// A delivery with no link at all is never silent.
func TestADeliveryWithoutAnyLinkSaysSoAndTellsThePanelAdmins(t *testing.T) {
	r := newRig(t)
	r.panels[r.pid].NoSub = true
	buy(t, r)
	if got := all(r, cust); !strings.Contains(got, "اطلاعات اتصال هنوز نرسیده") {
		t.Fatal("the customer:", got)
	}
	alerts := strings.Count(all(r, owner), "تحویل بدون اطلاعات اتصال")
	if alerts != 1 || !strings.Contains(all(r, owner), "«de»") || !strings.Contains(all(r, owner), "آدرس اشتراک") {
		t.Fatal("the admin:", all(r, owner))
	}
	// asking again repeats the answer, not the alarm
	list, err := r.st.Services(context.Background(), store.ServiceFilter{User: cust, Limit: 5})
	if err != nil || len(list) != 1 {
		t.Fatal(err, list)
	}
	r.press(cust, "m:k:"+itoa(list[0].ID))
	if strings.Count(all(r, owner), "تحویل بدون اطلاعات اتصال") != 1 {
		t.Fatal("alerted by a customer's tap")
	}
}

func TestTheServiceViewShowsTheStoredLink(t *testing.T) {
	r := newRig(t)
	buy(t, r)
	list, _ := r.st.Services(context.Background(), store.ServiceFilter{User: cust, Limit: 5})
	r.press(cust, "m:v:"+itoa(list[0].ID))
	if got := r.tg.text(cust); !strings.Contains(got, list[0].SubURL) || list[0].SubURL == "" {
		t.Fatal(got)
	}
	if strings.Contains(all(r, owner), "تحویل بدون اطلاعات اتصال") {
		t.Fatal("alerted for a delivery with a link")
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
