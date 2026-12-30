package bot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/vpn/internal/botcopy"
)

// labels are the button texts of a message, row by row.
func labels(kb *tg.InlineKeyboardMarkup) []string {
	var out []string
	if kb != nil {
		for _, row := range kb.InlineKeyboard {
			var one []string
			for _, b := range row {
				one = append(one, b.Text)
			}
			out = append(out, strings.Join(one, " | "))
		}
	}
	return out
}

// declared are the rows of a screen as the demo draws them, keeping only the
// buttons the real keyboard has (a screen lists every way; a customer is
// offered some).
func declared(t *testing.T, screen string, has []string) []string {
	t.Helper()
	real := map[string]bool{}
	for _, row := range has {
		for _, l := range strings.Split(row, " | ") {
			real[l] = true
		}
	}
	for _, s := range botcopy.Registry().Screens {
		if s.ID != screen {
			continue
		}
		var out []string
		for _, row := range s.Rows {
			var one []string
			for _, b := range row {
				if real[b.Default] {
					one = append(one, b.Default)
				}
			}
			if len(one) > 0 {
				out = append(out, strings.Join(one, " | "))
			}
		}
		return out
	}
	t.Fatalf("no screen %q", screen)
	return nil
}

// fixedRows drops the rows a list builds from data.
func fixedRows(rows []string, data ...string) []string {
	var out []string
	for _, row := range rows {
		skip := false
		for _, prefix := range data {
			skip = skip || strings.HasPrefix(row, prefix)
		}
		if !skip {
			out = append(out, row)
		}
	}
	return out
}

func same(t *testing.T, r *rig, screen string, data ...string) {
	t.Helper()
	got := fixedRows(labels(r.tg.last(cust).kb), data...)
	want := declared(t, screen, got)
	if len(got) == 0 || strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s: bot %q, declared %q", screen, got, want)
	}
}

func TestTheKeyboardsAreTheDeclaredOnes(t *testing.T) {
	r := newRig(t)
	r.fund(cust, 5000)
	r.say(cust, "/start")
	same(t, r, "home")
	r.press(cust, "f")
	same(t, r, "faq")
	r.press(cust, "s")
	same(t, r, "support")
	r.press(cust, "w:h")
	same(t, r, "wallet")
	r.press(cust, "w:t")
	same(t, r, "topup")
	r.press(cust, "w:l")
	same(t, r, "ledger")
	r.press(cust, "b:l")
	same(t, r, "locations", "آلمان")
	r.press(cust, find(t, r.tg.last(cust), "b:p:"))
	same(t, r, "products", "ماهانه")
	r.press(cust, find(t, r.tg.last(cust), "b:c:"))
	same(t, r, "order")
	r.press(cust, find(t, r.tg.last(cust), "y:w:"))
	same(t, r, "done")
	r.press(cust, "m:l:0")
	same(t, r, "services", "ماهانه")
	r.press(cust, find(t, r.tg.last(cust), "m:v:"))
	same(t, r, "service")
	r.press(cust, find(t, r.tg.last(cust), "m:g:"))
	same(t, r, "volume", "5 ", "10 ", "20 ", "50 ")
}

func TestARefusedOwnerTextFallsBackAndTheSaleGoesOn(t *testing.T) {
	r := newRig(t)
	if _, err := r.st.Pool().Exec(context.Background(), `insert into bot_texts (key, value) values
		('welcome', 'متن تازهٔ من'), ('done.buy', 'خریدت مبارک')`); err != nil {
		t.Fatal(err)
	}
	r.tg.refuse = func(text string) bool { return strings.Contains(text, "متن تازهٔ من") }
	r.say(cust, "/start")
	if got := r.tg.text(cust); !strings.Contains(got, "اینجا سرویس VPN") {
		t.Fatalf("not the default: %q", got)
	}
}

func TestAnOwnersLabelShowsAndTheActionStays(t *testing.T) {
	r := newRig(t)
	if _, err := r.st.Pool().Exec(context.Background(), `insert into bot_texts (key, value, hidden) values
		('menu.buy', 'بخر', false), ('menu.faq', null, true)`); err != nil {
		t.Fatal(err)
	}
	r.say(cust, "/start")
	kb := r.tg.last(cust).kb
	if first := kb.InlineKeyboard[0][0]; first.Text != "بخر" || first.CallbackData != "b:l" {
		t.Fatalf("%+v", first)
	}
	if strings.Contains(strings.Join(labels(kb), " "), "راهنما") {
		t.Fatalf("hidden button shown: %q", labels(kb))
	}
}

// The name a text greets by is the one Telegram gave, also in a notice sent
// while the customer is silent.
func TestANoticeGreetsByName(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.st.Pool().Exec(ctx, `insert into bot_texts (key, value) values ('notice.removed', 'سلام {first_name}، موجودی {balance}')`); err != nil {
		t.Fatal(err)
	}
	r.fund(cust, 5000)
	r.handle(tg.Update{Message: &tg.Message{MessageID: 1, From: &tg.User{ID: cust, FirstName: "سارا"}, Chat: tg.Chat{ID: cust, Type: "private"}, Text: "/start"}})
	r.note.Tell(ctx, cust, botcopy.Note{Key: "notice.removed"})
	if got := r.tg.text(cust); got != "سلام سارا، موجودی 5,000 تومان" {
		t.Fatalf("%q", got)
	}
}
