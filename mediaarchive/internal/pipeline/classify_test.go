package pipeline

import (
	"strings"
	"testing"

	"github.com/mrjvadi/mediaarchive/internal/tg"
)

func TestClassifyTellsFilesBotLinksAndNoise(t *testing.T) {
	file := Classify("@src", tg.Message{ID: 1, Media: &tg.Media{Type: "video", Filename: "a.mkv", Size: 5}})
	if file.Step != "metadata" || file.File == nil || file.File.Chat != "@src" {
		t.Fatalf("%+v", file)
	}
	bot := Classify("@src", tg.Message{ID: 2, Text: "get it: https://t.me/MovieBot?start=x9_Z"})
	if bot.Step != "fetch.start" || len(bot.Links) != 1 || bot.Links[0].Bot != "MovieBot" || bot.Links[0].Start != "x9_Z" {
		t.Fatalf("%+v", bot)
	}
	btn := Classify("@src", tg.Message{ID: 3, Markup: &tg.Markup{Kind: "inline", Rows: [][]tg.Button{{{Kind: "url", URL: "https://t.me/OtherBot?start=q"}}}}})
	if len(btn.Links) != 1 || btn.Links[0].Bot != "OtherBot" {
		t.Fatalf("%+v", btn)
	}
	for _, text := range []string{"t.me/channel/55", "https://t.me/+secretinvite", "hello", "https://t.me/notabotname?start=1"} {
		if p := Classify("@src", tg.Message{ID: 4, Text: text}); p.State != "skipped" {
			t.Errorf("%q was not skipped: %+v", text, p)
		}
	}
	if p := Classify("@src", tg.Message{ID: 5, Text: "x https://t.me/+AbCdEf12 y"}); strings.Contains(p.Text, "AbCdEf12") {
		t.Errorf("invite stored: %q", p.Text)
	}
}

func TestGateTargetsListPublicAndPrivateChatsButNeverBots(t *testing.T) {
	m := tg.Message{Text: "join https://t.me/+PrivHash123 and t.me/PublicOne/55 and https://t.me/SomeBot and https://t.me/PublicOne",
		Markup: &tg.Markup{Kind: "inline", Rows: [][]tg.Button{{{Kind: "url", URL: "https://t.me/joinchat/OldStyle99"}}}}}
	got := GateTargets(m, 5)
	want := []string{"https://t.me/+PrivHash123", "@PublicOne", "https://t.me/joinchat/OldStyle99"}
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i, w := range want {
		if got[i].Join != w {
			t.Errorf("target %d = %q want %q", i, got[i].Join, w)
		}
	}
	if len(GateTargets(m, 2)) != 2 {
		t.Error("the limit is not applied")
	}
}

func TestCheckButtonPrefersTheVerifyCallbackOverLinks(t *testing.T) {
	m := tg.Message{Markup: &tg.Markup{Kind: "inline", Rows: [][]tg.Button{
		{{Text: "کانال ما", Kind: "url"}}, {{Text: "✅ عضو شدم", Kind: "callback"}}}}}
	if b, ok := CheckButton(m); !ok || b.Text != "✅ عضو شدم" {
		t.Fatalf("%+v %v", b, ok)
	}
	if _, ok := CheckButton(tg.Message{Markup: &tg.Markup{Kind: "inline", Rows: [][]tg.Button{{{Text: "x", Kind: "url"}}}}}); ok {
		t.Error("a link counts as the check button")
	}
}
