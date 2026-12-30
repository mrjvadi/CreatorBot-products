package service

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"

	"github.com/mrjvadi/products/kit/botbuttons"
)

func declaration() []byte {
	set := botbuttons.Set{Screens: []botbuttons.Screen{botbuttons.S("menu", "Menu", "w:menu",
		botbuttons.Row(botbuttons.B("menu.history", "History", "w:hist"), botbuttons.B("menu.pay", "Pay", "w:pay").Locked(botbuttons.Pay)),
	)}}
	return set.Marshal()
}

func TestABotsButtonsAreArrangedByAnOperator(t *testing.T) {
	r := setup(t)
	const path = "/b/wallet/api/texts"
	if code, out := r.call(t, owner, "platform-wallet", "GET", path, ""); code != http.StatusServiceUnavailable || out["error"] != "not_declared" {
		t.Fatal("before the bot declared", code, out)
	}
	ask := func() pbotv1.ConfigReply {
		ctx := context.Background()
		got, ok := r.s.config(ctx, pbotv1.Wallet, caller(pbotv1.Wallet))
		if !ok {
			t.Fatal("refused")
		}
		r.s.declare(ctx, pbotv1.Wallet, r.s.tenants[pbotv1.Wallet], declaration())
		return got
	}
	if got := ask(); got.Buttons != nil {
		t.Fatalf("nothing was arranged: %v", got.Buttons)
	}
	code, view := r.call(t, owner, "platform-wallet", "GET", path, "")
	if code != http.StatusOK {
		t.Fatal(code, view)
	}
	if code, _ := r.call(t, 222, "platform-wallet", "GET", path, ""); code != http.StatusForbidden {
		t.Fatal("not an admin", code)
	}
	if code, out := r.call(t, owner, "platform-wallet", "PUT", path, `{"version":0,"changes":[{"key":"menu.history","value":"My history"}]}`); code != http.StatusOK {
		t.Fatal(code, out)
	}
	got := ask()
	if got.Buttons == nil || got.Buttons.Version == 0 || got.Buttons.Overrides["menu.history"].Value == nil ||
		*got.Buttons.Overrides["menu.history"].Value != "My history" {
		t.Fatalf("%+v", got.Buttons)
	}
	_, hist := r.call(t, owner, "platform-wallet", "GET", path+"/menu.history/history", "")
	if items, _ := hist["items"].([]any); len(items) != 1 || !strings.Contains(fmt.Sprint(items[0]), "111") && !strings.Contains(fmt.Sprint(items[0]), fmt.Sprint(float64(owner))) {
		t.Fatal("who changed it", hist)
	}
	// a locked button cannot be removed
	if code, _ := r.call(t, owner, "platform-wallet", "PUT", path, `{"version":1,"changes":[{"key":"menu.pay","hidden":true}]}`); code == http.StatusOK {
		t.Fatal("pay was removed")
	}
	// the other bot has none of it
	other, ok := r.s.config(context.Background(), pbotv1.Ads, caller(pbotv1.Ads))
	if !ok || other.Buttons != nil {
		t.Fatal(ok, other.Buttons)
	}
}
