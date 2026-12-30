package postlink

import "testing"

func TestOnlyALinkToOneChannelPostIsRead(t *testing.T) {
	for _, tc := range []struct {
		in   string
		chat string
		id   int64
	}{
		{"https://t.me/filmkhane/12", "@filmkhane", 12},
		{"t.me/filmkhane/12", "@filmkhane", 12},
		{"http://telegram.me/filmkhane/12?single", "@filmkhane", 12},
		{"https://t.me/c/1234567890/77", "-1001234567890", 77},
		{" https://t.me/c/1234567890/77 ", "-1001234567890", 77},
		{"https://t.me/+AbCdEf", "", 0},
		{"https://t.me/filmkhane", "", 0},
		{"https://t.me/filmkhane/0", "", 0},
		{"https://t.me/filmkhane/-3", "", 0},
		{"https://t.me/filmkhane/12?comment=4", "", 0},
		{"https://t.me/c/1234567890/5/77", "", 0},
		{"https://example.com/filmkhane/12", "", 0},
		{"https://t.me.evil.example/filmkhane/12", "", 0},
		{"https://user@t.me/filmkhane/12", "", 0},
		{"ftp://t.me/filmkhane/12", "", 0},
		{"۱۲", "", 0},
	} {
		got, ok := Parse(tc.in)
		if ok != (tc.id != 0) || got.Chat != tc.chat || got.ID != tc.id {
			t.Errorf("Parse(%q) = %+v %v", tc.in, got, ok)
		}
	}
}

func TestBothLinksOfOneMessageAreFound(t *testing.T) {
	got := Find("از https://t.me/filmkhane/10 تا\nhttps://t.me/filmkhane/20")
	if len(got) != 2 || got[0].ID != 10 || got[1].ID != 20 || !SameChat(got[0].Chat, "@FilmKhane") {
		t.Fatalf("%+v", got)
	}
}
