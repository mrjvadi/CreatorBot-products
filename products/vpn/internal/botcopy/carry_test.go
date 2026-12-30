package botcopy_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

func open(t *testing.T) *store.Store {
	t.Helper()
	box, _ := secretbox.New(strings.Repeat("aa", 32))
	st, err := store.Open(context.Background(), testdb.New(t).AppDSN, "inst_A", box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st
}

func shown(t *testing.T, st *store.Store, key string) string {
	t.Helper()
	words, err := botcopy.New(st, botcopy.Options{BotName: "فروشگاه"})
	if err != nil {
		t.Fatal(err)
	}
	return words.HTML(context.Background(), 7, key, nil)
}

func TestTheSchemaMatchesTheKit(t *testing.T) {
	bottext.AssertSchema(t, open(t).Pool())
}

// What the owner typed in the older settings page was shown as typed; it still is.
func TestOldSettingsKeepTheirMeaning(t *testing.T) {
	ctx := context.Background()
	st := open(t)
	old := map[string]string{
		"welcome_text": "سلام {balance} {{currency.btc}} <b>x</b> & «y»",
		"support_text": "پشتیبان: @shop_support\nساعت 9 تا 18",
		"faq_text":     "{{btc_usd}} {link}",
	}
	if err := st.SetSettings(ctx, old); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"welcome": "سلام {balance} {{currency.btc}} &lt;b&gt;x&lt;/b&gt; &amp; «y»",
		"support": "پشتیبان: @shop_support\nساعت 9 تا 18",
		"faq":     "{{btc_usd}} {link}",
	} {
		if got := shown(t, st, key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

// Saving on the page wins, and a reset goes back to the default, not to the
// old setting; the old row stays for an older release.
func TestThePageWinsOverTheOldSetting(t *testing.T) {
	ctx := context.Background()
	st := open(t)
	if err := st.SetSetting(ctx, "welcome_text", "قدیمی"); err != nil {
		t.Fatal(err)
	}
	over := botcopy.Overlay(st)
	snap, err := over.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	fresh := "تازه"
	if snap, err = over.Save(ctx, 1, snap.Version, map[string]bottext.Override{"welcome": {Value: &fresh}}); err != nil {
		t.Fatal(err)
	}
	if got := shown(t, st, "welcome"); got != "تازه" {
		t.Fatalf("saved = %q", got)
	}
	if _, err = over.Save(ctx, 1, snap.Version, map[string]bottext.Override{"welcome": {}}); err != nil {
		t.Fatal(err)
	}
	if got := shown(t, st, "welcome"); !strings.Contains(got, "👋 فروشگاه") {
		t.Fatalf("reset = %q", got)
	}
	all, err := st.Settings(ctx)
	if err != nil || all["welcome_text"] != "قدیمی" {
		t.Fatalf("the old setting must stay: %q %v", all["welcome_text"], err)
	}
}

// A stored text the parser refuses is kept, the default is sent and the panel
// is told.
func TestARefusedStoredTextNeverSilencesTheBot(t *testing.T) {
	ctx := context.Background()
	st := open(t)
	bad := "سلام {nothing_like_this}"
	if _, err := st.Pool().Exec(ctx, `insert into bot_texts (key, value) values ('support', $1)`, bad); err != nil {
		t.Fatal(err)
	}
	if got := shown(t, st, "support"); !strings.Contains(got, "پشتیبانی") {
		t.Fatalf("sent %q", got)
	}
	snap, err := botcopy.Overlay(st).Load(ctx)
	if err != nil || snap.Overrides["support"].Value == nil || *snap.Overrides["support"].Value != bad {
		t.Fatalf("the owner's words were lost: %v", err)
	}
	failed, err := botcopy.Overlay(st).Failures(ctx)
	if err != nil || failed["support"].Reason != bottext.ReasonInvalid {
		t.Fatalf("not flagged: %v %v", failed, err)
	}
}
