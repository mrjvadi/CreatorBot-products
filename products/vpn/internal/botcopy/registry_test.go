package botcopy_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/lang"
)

func TestTheDeclarationIsSound(t *testing.T) {
	// CheckLanguages fills the button names in before it checks, in every language.
	if err := bottext.CheckLanguages(botcopy.Registry(), lang.Own.Bundle()); err != nil {
		t.Fatal(err)
	}
}

// Every default renders with nothing but the values its sender passes, and no
// brace is left over.
func TestEveryDefaultRendersWithItsSamples(t *testing.T) {
	ctx := context.Background()
	reg := botcopy.Registry()
	for _, text := range reg.Texts {
		values := bottext.Values{}
		for _, v := range append(append([]bottext.Var(nil), text.Vars...), reg.Globals...) {
			values[v.Name] = v.Sample
		}
		got := botcopy.Default().HTML(ctx, 7, text.Key, values)
		if got == "" || strings.Contains(got, "{") {
			t.Errorf("%s: %q", text.Key, got)
		}
	}
}

// A value is never read again, whatever a customer or a panel puts in it.
func TestValuesAreNeverExpanded(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"{balance}", "{{currency.btc}}", "<b>x", "{link}"} {
		got := botcopy.Default().HTML(ctx, 7, "service.card", bottext.Values{"service": name, "account": name, "balance": "999"})
		if strings.Contains(got, "999") || strings.Contains(got, "<b>x") {
			t.Errorf("%q: %q", name, got)
		}
	}
}

// A subscription link is never cut by the cap of an ordinary value.
func TestALongLinkIsKeptWhole(t *testing.T) {
	link := "https://sub.example.com/s/" + strings.Repeat("a", 900) + "?x=1&y=2"
	got := botcopy.Default().HTML(context.Background(), 7, "connect.link", bottext.Values{"link": link})
	want := strings.ReplaceAll(link, "&", "&amp;")
	if !strings.Contains(got, want) {
		t.Fatalf("link changed: %q", got)
	}
}
