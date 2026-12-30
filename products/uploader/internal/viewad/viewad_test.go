package viewad

import (
	"strings"
	"testing"
	"time"
)

func TestAnAdWithNothingToShowIsNotShowable(t *testing.T) {
	cases := map[string]Ad{
		"no campaign":       {Text: "hi"},
		"nothing in it":     {CampaignID: 1},
		"photo over http":   {CampaignID: 1, PhotoURL: "http://x/a.jpg"},
		"caption too long":  {CampaignID: 1, PhotoURL: "https://x/a.jpg", Text: strings.Repeat("x", MaxCaption+1)},
		"button to a nasty": {CampaignID: 1, Text: "hi", Buttons: [][]Button{{{Text: "go", URL: "javascript:alert(1)"}}}},
		"button no label":   {CampaignID: 1, Text: "hi", Buttons: [][]Button{{{URL: "https://t.me/x"}}}},
		"four buttons": {CampaignID: 1, Text: "hi", Buttons: [][]Button{{
			{Text: "a", URL: "https://a"}, {Text: "b", URL: "https://b"}}, {{Text: "c", URL: "https://c"}, {Text: "d", URL: "https://d"}}}},
	}
	for name, ad := range cases {
		if ad.Showable() {
			t.Errorf("%s: showable", name)
		}
	}
}

func TestAWellFormedAdIsShowable(t *testing.T) {
	ad := Ad{CampaignID: 1, Text: "hi", PhotoURL: "https://x/a.jpg",
		Buttons: [][]Button{{{Text: "go", URL: "https://t.me/x"}}}}
	if !ad.Showable() {
		t.Fatal("not showable")
	}
}

func TestCooldownDefaultsAndRejectsNonsense(t *testing.T) {
	cases := map[string]time.Duration{
		"": DefaultCooldown, "x": DefaultCooldown, "-1": DefaultCooldown, "99999": DefaultCooldown,
		"0": 0, "5": 5 * time.Minute, " 30 ": 30 * time.Minute,
	}
	for raw, want := range cases {
		if got := ParseCooldown(raw); got != want {
			t.Errorf("%q: got %v want %v", raw, got, want)
		}
	}
}
