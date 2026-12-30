package parse

import (
	"strings"
	"testing"
	"unicode/utf16"
)

func TestTheHeaderOfASeasonPostGivesBothNamesTheYearAndTheSeason(t *testing.T) {
	cases := []struct {
		name, text string
		want       Header
	}{
		{"persian ordinal and digit", "⚪️سریال : اصیل ها ⏳ Originals 2018\n⚪️ فصل پنجم / 5\n",
			Header{Kind: KindSeries, Title: "اصیل ها · Originals", KeyTitle: "Originals", Year: 2018, Season: 5}},
		{"ordinal only", "سریال: دارک ⏳ Dark\nفصل دوم", Header{Kind: KindSeries, Title: "دارک · Dark", KeyTitle: "Dark", Season: 2}},
		{"digits only", "سریال : Dark\nفصل 3", Header{Kind: KindSeries, Title: "Dark", KeyTitle: "Dark", Season: 3}},
		{"persian digits", "سریال : دارک ⏳ Dark 2017\nفصل ۱۰", Header{Kind: KindSeries, Title: "دارک · Dark", KeyTitle: "Dark", Year: 2017, Season: 10}},
		{"S05", "سریال : Dark\nS05", Header{Kind: KindSeries, Title: "Dark", KeyTitle: "Dark", Season: 5}},
		{"film", "🎬فیلم : مرد عنکبوتی ⏳ Spider Man 2002\nلینک ها", Header{Kind: KindFilm, Title: "مرد عنکبوتی · Spider Man", KeyTitle: "Spider Man", Year: 2002}},
		{"twentieth", "سریال : الف ⏳ Alef\nفصل بیستم", Header{Kind: KindSeries, Title: "الف · Alef", KeyTitle: "Alef", Season: 20}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := ReadHeader(c.text); got != c.want {
				t.Fatalf("got %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestAPostWithoutAHeaderSaysNothingAboutTheTitle(t *testing.T) {
	if got := ReadHeader("just a post with a link"); got != (Header{}) {
		t.Fatalf("%+v", got)
	}
}

// at is the UTF-16 offset of the n-th occurrence of sub in text, as Telegram
// counts it (an emoji is two units).
func at(t *testing.T, text, sub string, n int) int {
	t.Helper()
	units := utf16.Encode([]rune(text))
	s := utf16.Encode([]rune(sub))
	seen := 0
	for i := 0; i+len(s) <= len(units); i++ {
		if string(utf16.Decode(units[i:i+len(s)])) == sub {
			if seen++; seen == n {
				return i
			}
		}
	}
	t.Fatalf("%q occurs fewer than %d times", sub, n)
	return -1
}

func TestAnEpisodeIsTheNearestMarkerBeforeTheLinkOnItsOwnLine(t *testing.T) {
	text := "⚪️قسمت01◀️زیرنویس✔️دوبله فارسی\n⚪️قسمت02◀️زیرنویس✔️دوبله فارسی\nEp 7 ◀ sub\n☀ E 12 | dub"
	cases := []struct {
		word string
		nth  int
		want int
	}{
		{"زیرنویس", 1, 1}, {"دوبله فارسی", 1, 1}, {"زیرنویس", 2, 2}, {"دوبله فارسی", 2, 2},
		{"sub", 1, 7}, {"dub", 1, 12},
	}
	for _, c := range cases {
		if got := EpisodeBefore(text, PostLink{Text: c.word, Offset: at(t, text, c.word, c.nth)}); got != c.want {
			t.Errorf("%s #%d: episode %d, want %d", c.word, c.nth, got, c.want)
		}
	}
	if got := EpisodeBefore(text, PostLink{Text: "x", Offset: -1}); got != 0 {
		t.Errorf("a button has no place in the text: %d", got)
	}
}

func TestTheVariantComesFromTheWordsOfTheLink(t *testing.T) {
	cases := map[string]string{
		"زیرنویس": VariantSub, "زیر نویس": VariantSub, "دوبله": VariantDub, "دوبله فارسی": VariantDub,
		"Dubbed": VariantDub, "SUB": VariantSub, "1080 دوبله": VariantDub,
		"دانلود": "", "": "", "زیرنویس و دوبله": "",
	}
	for words, want := range cases {
		if got := VariantOf(words); got != want {
			t.Errorf("%q: %q, want %q", words, got, want)
		}
	}
}

func TestAFilmLinkTakesItsQualityAndVariantFromItsWords(t *testing.T) {
	text := "فیلم : مرد ⏳ Man 2020\n1080 دوبله فارسی\n720 زیرنویس"
	h := ReadHeader(text)
	m := h.ForLink(text, PostLink{Text: "1080 دوبله فارسی", Offset: at(t, text, "1080", 1)})
	if m.Kind != KindFilm || m.Quality != "1080" || m.Variant != VariantDub || m.Episode != 0 || m.Year != 2020 {
		t.Fatalf("%+v", m)
	}
	if m := h.ForLink(text, PostLink{Text: "720 زیرنویس", Offset: at(t, text, "720", 1)}); m.Quality != "720" || m.Variant != VariantSub {
		t.Fatalf("%+v", m)
	}
}

func TestTheVariantIsPartOfAFileIdentityOnlyWhenThereIsOne(t *testing.T) {
	base := Meta{Kind: KindSeries, Title: "Dark", Season: 1, Episode: 2, Quality: "720"}
	plain := Key(base)
	if strings.HasSuffix(plain, "|") || strings.Count(plain, "|") != 4 {
		t.Fatalf("an empty variant must not change the key: %q", plain)
	}
	sub, dub := base, base
	sub.Variant, dub.Variant = VariantSub, VariantDub
	if Key(sub) == plain || Key(sub) == Key(dub) {
		t.Fatalf("sub, dub and plain must differ: %q %q %q", plain, Key(sub), Key(dub))
	}
}
