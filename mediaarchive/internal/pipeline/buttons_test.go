package pipeline

import (
	"testing"

	"github.com/mrjvadi/mediaarchive/internal/tg"
)

func TestButtonLabelsAreReadAsEpisodesSeasonsQualitiesAndPages(t *testing.T) {
	cases := []struct {
		label   string
		kind    NavKind
		season  int
		episode int
		quality string
	}{
		{"قسمت 9", NavEpisode, 0, 9, ""},
		{"E09 720p", NavEpisode, 0, 9, "720"},
		{"S02E04", NavEpisode, 2, 4, ""},
		{"🎬 قسمت 10 - 1080p", NavEpisode, 0, 10, "1080"},
		{"فصل 2", NavSeason, 2, 0, ""},
		{"Season 3", NavSeason, 3, 0, ""},
		{"1080p", NavQuality, 0, 0, "1080"},
		{"کیفیت 720", NavQuality, 0, 0, "720"},
		{"بعدی ▶", NavPage, 0, 0, ""},
		{"Next »", NavPage, 0, 0, ""},
		{"صفحه 2", NavPage, 0, 0, ""},
		{"✅ عضو شدم", NavNone, 0, 0, ""},
		{"کانال ما", NavNone, 0, 0, ""},
		{"◀ قبلی", NavNone, 0, 0, ""},
	}
	for _, c := range cases {
		got := ClassifyButton(tg.Button{Text: c.label, Kind: "callback"})
		if got.Kind != c.kind || got.Season != c.season || got.Episode != c.episode || got.Quality != c.quality {
			t.Errorf("%q -> %+v", c.label, got)
		}
	}
}

func TestALinkButtonIsNeverAWayToMoreFiles(t *testing.T) {
	if got := ClassifyButton(tg.Button{Text: "قسمت 9", Kind: "url", URL: "https://t.me/x"}); got.Kind != NavNone {
		t.Fatalf("%+v", got)
	}
}

func TestTheSameLabelOnAnotherScreenIsAnotherButton(t *testing.T) {
	page := func(labels ...string) tg.Message {
		m := tg.Message{ID: 5, Markup: &tg.Markup{Kind: "inline"}}
		for _, l := range labels {
			m.Markup.Rows = append(m.Markup.Rows, []tg.Button{{Text: l, Kind: "callback"}})
		}
		return m
	}
	a, b := page("قسمت 9", "بعدی ▶"), page("قسمت 7", "بعدی ▶")
	next := NavButton{Button: tg.Button{Text: "بعدی ▶"}}
	if ClickKey(a, next) == ClickKey(b, next) || ClickKey(a, next) != ClickKey(page("قسمت 9", "بعدی ▶"), next) {
		t.Fatal("a screen is not told apart from the next page, or a key is not stable")
	}
}
