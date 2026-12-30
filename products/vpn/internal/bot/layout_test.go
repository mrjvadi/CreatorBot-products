package bot_test

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// store puts keyboard rows the way the panel saves them.
func keep(t *testing.T, r *rig, rows map[string]string) {
	t.Helper()
	for key, value := range rows {
		if _, err := r.st.Pool().Exec(context.Background(), `insert into bot_texts (key, value) values ($1, $2)`, key, value); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAnOwnersKeyboardReachesTelegram(t *testing.T) {
	r := newRig(t)
	keep(t, r, map[string]string{
		"~layout.home": `{"rows":[["menu.wallet","menu.buy"],["~goto1","~link1","~news1"],["menu.services"]],` +
			`"off":["menu.trial","menu.referral","menu.support","menu.faq"]}`,
		"~own.goto1": `{"kind":"screen","screen":"wallet"}`, "~label.goto1": "شارژ",
		"~own.link1": `{"kind":"link","url":"https://t.me/iranvpn_news"}`, "~label.link1": "کانال ما",
		"~own.news1": `{"kind":"text"}`, "~label.news1": "خبر", "~text.news1": "سرور تازه اضافه شد",
	})
	r.say(cust, "/start")
	kb := r.tg.last(cust).kb
	want := []string{"💰 کیف پول | 🛍 خرید سرویس", "شارژ | کانال ما | خبر", "📦 سرویس‌های من"}
	if got := labels(kb); !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	if first := kb.InlineKeyboard[0][0]; first.CallbackData != "w:h" {
		t.Fatalf("a moved button lost its action: %+v", first)
	}
	if link := kb.InlineKeyboard[1][1]; link.URL != "https://t.me/iranvpn_news" || link.CallbackData != "" {
		t.Fatalf("%+v", link)
	}
	home := r.tg.last(cust).id
	r.press(cust, "cb:goto1")
	if got := buttons(r.tg.last(cust)); !slices.Contains(got, "w:t") {
		t.Fatalf("the screen button did not open the wallet: %v", got)
	}
	r.pressOn(cust, home, "cb:news1")
	if got := r.tg.text(cust); !strings.Contains(got, "سرور تازه اضافه شد") {
		t.Fatalf("own message: %q", got)
	}
	// An old message still has the button the owner took off.
	r.press(cust, "f")
	if got := buttons(r.tg.last(cust)); !slices.Contains(got, "h") {
		t.Fatalf("a removed button stopped working: %v", got)
	}
}

func TestAHandBuiltKeyboardFollowsTheLayout(t *testing.T) {
	r := newRig(t)
	keep(t, r, map[string]string{"~layout.order": `{"rows":[["pay.cancel"],["pay.code"],["pay.confirm","pay.wallet"],["pay.by_card"],["pay.stars"]],"off":[]}`})
	r.fund(cust, 5000)
	r.say(cust, "/start")
	r.press(cust, "b:l")
	r.press(cust, find(t, r.tg.last(cust), "b:p:"))
	r.press(cust, find(t, r.tg.last(cust), "b:c:"))
	got := labels(r.tg.last(cust).kb)
	// Cancel is last in the declared order; the owner put it first.
	if len(got) < 2 || !strings.Contains(got[0], "انصراف") || !strings.Contains(got[1], "کیف پول") {
		t.Fatalf("%q", got)
	}
}
