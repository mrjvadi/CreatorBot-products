package bot

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/textkeys"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

type fakeKeys struct {
	calls  atomic.Int32
	values map[string]string
}

func (f *fakeKeys) Resolve(_ context.Context, keys []string) (textkeys.Reply, error) {
	f.calls.Add(1)
	rep := textkeys.Reply{Values: map[string]string{}}
	for _, k := range keys {
		if v, ok := f.values[k]; ok {
			rep.Values[k] = v
		} else {
			rep.Unknown = append(rep.Unknown, k)
		}
	}
	return rep, nil
}

func keysBot(vals map[string]string) (*Bot, *fakeKeys) {
	f := &fakeKeys{values: vals}
	return &Bot{keys: textkeys.New(f)}, f
}

func TestKeyedFlavoursEscapeAsTheSendNeeds(t *testing.T) {
	b, _ := keysBot(map[string]string{"currency.bitcoin": "1<2&3", "btc_usd": "9"})
	ctx := context.Background()
	if got := b.keyedMarkup(ctx, "<b>BTC</b> {{currency.bitcoin}} {{btc_usd}}"); got != "<b>BTC</b> 1&lt;2&amp;3 9" {
		t.Fatalf("markup = %q", got)
	}
	if got := b.keyedPlain(ctx, "a<b {{currency.bitcoin}}"); got != "a<b 1<2&3" {
		t.Fatalf("plain = %q", got)
	}
}

func TestNoBusLeavesTextsAlone(t *testing.T) {
	b := &Bot{}
	ctx := context.Background()
	for _, got := range []string{b.keyedPlain(ctx, "{{a.b}}"), b.keyedMarkup(ctx, "{{a.b}}")} {
		if got != "{{a.b}}" {
			t.Fatal(got)
		}
	}
}

func TestCaptionsKeepEntitiesAndLimits(t *testing.T) {
	b, _ := keysBot(map[string]string{"a.b": "V", "long.v": strings.Repeat("x", 600)})
	ctx := context.Background()
	if got := b.keyedCaption(ctx, code.Item{Caption: "p {{a.b}}"}); got != "p V" {
		t.Fatal(got)
	}
	withEnt := code.Item{Caption: "p {{a.b}}", CaptionEntities: []code.Entity{{Type: "bold", Offset: 0, Length: 1}}}
	if got := b.keyedCaption(ctx, withEnt); got != "p {{a.b}}" {
		t.Fatalf("entities must keep the caption as written: %q", got)
	}
	big := strings.Repeat("y", 500) + "{{long.v}}{{long.v}}"
	if got := b.keyedCaption(ctx, code.Item{Caption: big}); got != big {
		t.Fatal("over-long result must fall back to the original")
	}
	items := []code.Item{{Caption: "{{a.b}}"}}
	out := b.keyedItems(ctx, items)
	if out[0].Caption != "V" || items[0].Caption != "{{a.b}}" {
		t.Fatalf("keyedItems must copy: %q / %q", out[0].Caption, items[0].Caption)
	}
}

func TestKeyedRenderFillsCaptionsAndTrailer(t *testing.T) {
	b, _ := keysBot(map[string]string{"a.b": "V"})
	r := code.Rendered{Trailer: "sig {{a.b}}", Plans: []code.Plan{{Items: []code.PlanItem{
		{Caption: "one {{a.b}}"},
		{Caption: "two {{a.b}}", Entities: []code.Entity{{Type: "bold", Length: 1}}},
	}}}}
	b.keyedRender(context.Background(), &r)
	if r.Plans[0].Items[0].Caption != "one V" || r.Plans[0].Items[1].Caption != "two {{a.b}}" || r.Trailer != "sig V" {
		t.Fatalf("%+v", r)
	}
}

// A broadcast fills its keys once, however many people receive it.
func TestBroadcastResolvesOncePerMessage(t *testing.T) {
	b, f := keysBot(map[string]string{"a.b": "V"})
	sender := b.broadcastTelegram()
	client := &textRecorder{}
	sender.Client, sender.Record = client, nil
	send, err := sender.Open(context.Background(), store.Broadcast{Kind: store.KindText, Text: "hi {{a.b}}", ParseHTML: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, chat := range []int64{1, 2} {
		if err := send(context.Background(), chat); err != nil {
			t.Fatal(err)
		}
	}
	if len(client.texts) != 2 || client.texts[0] != "hi V" || client.texts[1] != "hi V" {
		t.Fatalf("%v", client.texts)
	}
	if f.calls.Load() != 1 {
		t.Fatalf("calls=%d", f.calls.Load())
	}
}

func TestSavedTextsAcceptServiceKeys(t *testing.T) {
	for _, key := range []string{texts.KeyWelcome, texts.KeyHelp, texts.KeyNotFound, texts.KeyUnderFile} {
		if _, err := texts.Validate(key, "قیمت {{currency.bitcoin}} و {{btc_usd}} و {{news.latest}}"); err != nil {
			t.Fatalf("%s: %v", key, err)
		}
	}
	// {word} checks still apply next to a service key
	if _, err := texts.Validate(texts.KeyHelp, "{{a.b}} {nope}"); err == nil {
		t.Fatal("an unknown {word} must still be refused")
	}
}

type textRecorder struct{ texts []string }

func (r *textRecorder) SendMessage(_ context.Context, _ int64, text string, _ *tg.InlineKeyboardMarkup) (tg.Message, error) {
	r.texts = append(r.texts, text)
	return tg.Message{MessageID: int64(len(r.texts))}, nil
}
