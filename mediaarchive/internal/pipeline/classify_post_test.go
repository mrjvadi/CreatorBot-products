package pipeline

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf16"

	"github.com/mrjvadi/mediaarchive/internal/parse"
	"github.com/mrjvadi/mediaarchive/internal/tg"
)

// seasonPost builds a post the way the source channel writes one and tgagent
// reports it: one line per episode, the words «زیرنویس» and «دوبله فارسی» are
// text links to the bot.
func seasonPost(episodes int) tg.Message {
	text := "⚪️سریال : اصیل ها ⏳ Originals 2018\n⚪️ فصل پنجم / 5\n"
	var links []tg.Link
	for ep := 1; ep <= episodes; ep++ {
		line := fmt.Sprintf("⚪️قسمت%02d◀️", ep)
		for i, word := range []string{"زیرنویس", "دوبله فارسی"} {
			if i == 1 {
				line += "✔️"
			}
			off := len(utf16.Encode([]rune(text + line)))
			links = append(links, tg.Link{Text: word, URL: fmt.Sprintf("https://t.me/MovieBot?start=e%02d%s", ep, []string{"s", "d"}[i]),
				Offset: off, Length: len(utf16.Encode([]rune(word)))})
			line += word
		}
		text += line + "\n"
	}
	return tg.Message{ID: 900, Text: text, Links: links}
}

func TestASeasonPostMapsEveryLinkToItsEpisodeVariantSeasonAndTitle(t *testing.T) {
	links := BotLinks(seasonPost(10))
	if len(links) != 20 {
		t.Fatalf("%d links, want 20", len(links))
	}
	for i, l := range links {
		ep, variant := i/2+1, []string{parse.VariantSub, parse.VariantDub}[i%2]
		m := l.Meta
		if m.Episode != ep || m.Variant != variant || m.Season != 5 || m.Kind != parse.KindSeries ||
			m.Title != "اصیل ها · Originals" || m.KeyTitle != "Originals" || m.Year != 2018 {
			t.Errorf("link %d (%s): %+v, want episode %d %s", i, l.Start, m, ep, variant)
		}
		if want := fmt.Sprintf("e%02d%s", ep, map[string]string{"sub": "s", "dub": "d"}[variant]); l.Start != want {
			t.Errorf("link %d starts %q, want %q", i, l.Start, want)
		}
	}
}

func TestAFilmPostMapsEachLinkToItsQualityAndVariant(t *testing.T) {
	text := "🎬فیلم : مرد عنکبوتی ⏳ Spider Man 2002\n1080 دوبله فارسی\n720 زیرنویس\n"
	words := []string{"دوبله فارسی", "زیرنویس"}
	var links []tg.Link
	for i, q := range []string{"1080", "720"} {
		at := strings.Index(text, q)
		if at < 0 {
			t.Fatalf("no %s in the post", q)
		}
		off := len(utf16.Encode([]rune(text[:at])))
		links = append(links, tg.Link{Text: q + " " + words[i], URL: "https://t.me/FilmBot?start=f" + q, Offset: off, Length: 4})
	}
	got := BotLinks(tg.Message{ID: 1, Text: text, Links: links})
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	if m := got[0].Meta; m.Kind != parse.KindFilm || m.Year != 2002 || m.Quality != "1080" || m.Variant != parse.VariantDub || m.Episode != 0 {
		t.Errorf("%+v", m)
	}
	if m := got[1].Meta; m.Quality != "720" || m.Variant != parse.VariantSub {
		t.Errorf("%+v", m)
	}
}

func TestLinksThatAreButtonsAreFollowedWithTheirLabelsAsWords(t *testing.T) {
	m := tg.Message{ID: 2, Text: "سریال : دارک ⏳ Dark\nفصل 2", Markup: &tg.Markup{Kind: "inline", Rows: [][]tg.Button{
		{{Kind: "url", Text: "زیرنویس", URL: "https://t.me/DarkBot?start=a"}, {Kind: "url", Text: "دوبله", URL: "https://t.me/DarkBot?start=b"}},
	}}}
	got := BotLinks(m)
	if len(got) != 2 || got[0].Meta.Variant != parse.VariantSub || got[1].Meta.Variant != parse.VariantDub ||
		got[0].Meta.Season != 2 || got[0].Meta.Episode != 0 {
		t.Fatalf("%+v", got)
	}
	if p := Classify("@src", m); p.Step != "fetch.start" || len(p.Links) != 2 {
		t.Fatalf("%+v", p)
	}
}

func TestAPostGivesAtMostEightyLinksAndRepeatsAreFollowedOnce(t *testing.T) {
	post := seasonPost(60) // 120 links
	if got := BotLinks(post); len(got) != 80 {
		t.Fatalf("%d links, the bound is 80", len(got))
	}
	dup := tg.Message{ID: 3, Text: "x", Links: []tg.Link{
		{Text: "a", URL: "https://t.me/AaaBot?start=1", Offset: 0, Length: 1},
		{Text: "b", URL: "https://t.me/AaaBot?start=1", Offset: 0, Length: 1},
	}}
	if got := BotLinks(dup); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestAnOlderTgagentWithoutLinksStillFindsUrlsInTheText(t *testing.T) {
	got := BotLinks(tg.Message{ID: 4, Text: "قسمت 3 https://t.me/OldBot?start=zz"})
	if len(got) != 1 || got[0].Start != "zz" || got[0].Meta.Episode != 3 {
		t.Fatalf("%+v", got)
	}
}
