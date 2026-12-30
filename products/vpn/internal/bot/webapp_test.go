package bot_test

import (
	"context"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/vpn/internal/bot"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// menuTG records the chat menu button.
type menuTG struct {
	now  tg.MenuButton
	sets int
}

func (m *menuTG) SetChatMenuButton(_ context.Context, b tg.MenuButton) error {
	m.now = b
	m.sets++
	return nil
}

func (m *menuTG) GetChatMenuButton(context.Context) (tg.MenuButton, error) { return m.now, nil }

const appAddress = "https://shop.example.com/app/"

func appRig(t *testing.T, url *string, menu *menuTG) *rig {
	t.Helper()
	return newRigWith(t, false, func(c *bot.Config, _ *store.Store) {
		c.WebApp = func(context.Context) string { return *url }
		c.Menu = menu
	})
}

func webAppButtons(m *shown) (urls []string) {
	if m.kb == nil {
		return nil
	}
	for _, row := range m.kb.InlineKeyboard {
		for _, b := range row {
			if b.WebApp != nil {
				urls = append(urls, b.WebApp.URL)
			}
		}
	}
	return urls
}

func TestTheStartMenuOpensTheWebAppWhileItIsOffered(t *testing.T) {
	url := appAddress
	r := appRig(t, &url, &menuTG{})
	r.say(cust, "/start")
	if got := webAppButtons(r.tg.last(cust)); len(got) != 1 || got[0] != appAddress {
		t.Fatalf("web app buttons: %v", got)
	}
	url = ""
	r.say(cust, "/start")
	if got := webAppButtons(r.tg.last(cust)); got != nil {
		t.Fatalf("offered while off: %v", got)
	}
}

func TestTheMenuButtonFollowsTheSwitch(t *testing.T) {
	url := appAddress
	menu := &menuTG{now: tg.MenuButton{Type: tg.MenuDefault}}
	r := appRig(t, &url, menu)
	watch := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		r.b.WatchMenuButton(ctx)
	}
	watch()
	if menu.now.Type != tg.MenuWebApp || menu.now.WebApp.URL != appAddress || menu.now.Text == "" {
		t.Fatalf("not set: %+v", menu.now)
	}
	url = ""
	watch()
	if menu.now.Type != tg.MenuDefault {
		t.Fatalf("not reset: %+v", menu.now)
	}
	// a button the owner chose elsewhere is left alone
	theirs := tg.MenuButton{Type: tg.MenuWebApp, Text: "x", WebApp: &tg.WebAppInfo{URL: "https://other.example.com/"}}
	menu.now, menu.sets = theirs, 0
	watch()
	if menu.sets != 0 {
		t.Fatalf("overwritten: %+v", menu.now)
	}
}

func TestTheWebAppIsWalledLikeTheChat(t *testing.T) {
	for name, whole := range map[string]bool{"buying": false, "whole bot": true} {
		r, ch := wallRig(t, whole)
		joins, locked, err := r.b.Locked(context.Background(), cust, true)
		if err != nil || !locked || len(joins) != 1 || joins[0].URL != "https://t.me/news" {
			t.Fatalf("%s: a purchase passed: %v %v %v", name, joins, locked, err)
		}
		if _, locked, _ = r.b.Locked(context.Background(), cust, false); locked != whole {
			t.Fatalf("%s: looking locked=%v", name, locked)
		}
		ch.in[cust] = true
		r.now = r.now.Add(time.Hour)
		if _, locked, _ = r.b.Locked(context.Background(), cust, true); locked {
			t.Fatalf("%s: a member is locked", name)
		}
	}
}
