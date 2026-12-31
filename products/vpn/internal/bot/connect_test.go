package bot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/store"
)

const (
	vlessA = "vless://id@one.example.com:443?type=tcp#a"
	vlessB = "trojan://pw@two.example.com:443#b"
	ipSub  = "http://203.0.113.9:2096/sub/"
)

// bought buys, then asks again with «اتصال و QR»; it returns what the
// customer got each time and the service.
func bought(t *testing.T, r *rig) (atBuy, atTap string, v store.Service) {
	t.Helper()
	buy(t, r)
	atBuy = all(r, cust)
	list, err := r.st.Services(context.Background(), store.ServiceFilter{User: cust, Limit: 5})
	if err != nil || len(list) != 1 {
		t.Fatal(err, list)
	}
	seen := len(r.tg.to(cust))
	r.press(cust, "m:k:"+itoa(list[0].ID))
	for _, m := range r.tg.to(cust)[seen:] {
		atTap += m.text + "\n"
	}
	return atBuy, atTap, list[0]
}

func card(r *rig, id int64) string {
	r.press(cust, "m:v:"+itoa(id))
	return r.tg.text(cust)
}

func TestWithOurOwnDomainTheCustomerGetsThePageLink(t *testing.T) {
	r := newRigPage(t, true)
	r.panels[r.pid].SubBase = ipSub
	atBuy, atTap, v := bought(t, r)
	token, err := r.st.SubToken(context.Background(), v.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := "https://shop.example.com/s/" + token
	for _, got := range []string{atBuy, atTap, card(r, v.ID)} {
		if !strings.Contains(got, want) || strings.Contains(got, "203.0.113.9") {
			t.Fatal(got)
		}
	}
}

// The panel's own domain link is never given: our list of configs is
// (LAW-BOT-VPN-10).
func TestWithThePanelsDomainTheCustomerGetsOurConfigs(t *testing.T) {
	r := newRig(t)
	r.panels[r.pid].Links = []string{vlessA}
	atBuy, atTap, v := bought(t, r)
	for _, got := range []string{atBuy, atTap, card(r, v.ID)} {
		if strings.Contains(got, v.SubURL) || strings.Contains(got, "لینک اشتراک (") {
			t.Fatal("the panel's link was given:", got)
		}
	}
	if !strings.Contains(atBuy, vlessA) {
		t.Fatal(atBuy)
	}
}

// No domain anywhere: the configs, not the address by IP — also for a link
// that was stored long ago.
func TestWithoutADomainTheCustomerGetsTheConfigs(t *testing.T) {
	r := newRig(t)
	r.panels[r.pid].SubBase = ipSub
	r.panels[r.pid].Links = []string{vlessA, vlessB}
	atBuy, atTap, v := bought(t, r)
	for _, got := range []string{atBuy, atTap} {
		if !strings.Contains(got, vlessA) || !strings.Contains(got, vlessB) || !strings.Contains(got, "کانفیگ 2") {
			t.Fatal(got)
		}
		if strings.Contains(got, "203.0.113.9") || strings.Contains(got, "لینک اشتراک (") {
			t.Fatal("the address by IP was sent:", got)
		}
	}
	if got := card(r, v.ID); strings.Contains(got, "203.0.113.9") || strings.Contains(got, "لینک اشتراک") {
		t.Fatal(got)
	}
	if !strings.HasPrefix(v.SubURL, ipSub) {
		t.Fatal("the stored link was rewritten:", v.SubURL)
	}
	if strings.Contains(all(r, owner), "تحویل بدون اطلاعات اتصال") {
		t.Fatal("alerted although configs were sent")
	}
}

// One config is named as one, the QR line goes with the QR, and the service
// card says how to see it again.
func TestASingleConfigIsSentWithItsQRAndTheCardSaysHowToGetItAgain(t *testing.T) {
	r := newRig(t)
	r.panels[r.pid].SubBase = ipSub
	r.panels[r.pid].Links = []string{vlessA}
	atBuy, atTap, v := bought(t, r)
	for _, got := range []string{atBuy, atTap} {
		if !strings.Contains(got, "کانفیگ اتصال در پیام بعدی است") || !strings.Contains(got, "QR را اسکن کنید") {
			t.Fatal(got)
		}
	}
	if got := card(r, v.ID); !strings.Contains(got, "برای دیدن کانفیگ") || !strings.Contains(got, "اتصال و QR") {
		t.Fatal(got)
	}
}
