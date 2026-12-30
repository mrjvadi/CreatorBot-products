package bot_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/textkeys"

	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

func keysRig(t *testing.T, vals map[string]string) *rig {
	t.Helper()
	r := setup(t)
	req := textkeys.RequesterFunc(func(_ context.Context, keys []string) (textkeys.Reply, error) {
		rep := textkeys.Reply{Values: map[string]string{}}
		for _, k := range keys {
			if v, ok := vals[k]; ok {
				rep.Values[k] = v
			} else {
				rep.Unknown = append(rep.Unknown, k)
			}
		}
		return rep, nil
	})
	b, err := bot.New(r.tg, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot", TextKeys: textkeys.New(req)},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	return r
}

func TestWelcomeHelpAndTextsFillServiceKeys(t *testing.T) {
	r := keysRig(t, map[string]string{"currency.bitcoin": "120 <م>", "btc_usd": "99"})
	r.set(t, map[string]string{
		"welcome":     "قیمت <b>{{currency.bitcoin}}</b> / {{btc_usd}} / {{no.such}}",
		texts.KeyHelp: "راهنما {{currency.bitcoin}} <i>",
	})
	r.say(user, "/start")
	if got := r.tg.last().text; got != "قیمت <b>120 &lt;م&gt;</b> / 99 / {{no.such}}" {
		t.Fatalf("welcome = %q", got)
	}
	r.press(user, "u:h")
	if got := r.tg.last().text; got != "راهنما 120 &lt;م&gt; &lt;i&gt;" {
		t.Fatalf("help = %q", got)
	}
}

func TestNoBusWelcomeIsAsWritten(t *testing.T) {
	r := setup(t)
	r.set(t, map[string]string{"welcome": "x {{currency.bitcoin}}"})
	r.say(user, "/start")
	if got := r.tg.last().text; !strings.Contains(got, "{{currency.bitcoin}}") {
		t.Fatalf("welcome = %q", got)
	}
}
