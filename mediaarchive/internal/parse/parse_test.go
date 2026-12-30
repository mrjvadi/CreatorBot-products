package parse

import "testing"

func TestParseRealLookingTitles(t *testing.T) {
	cases := []struct {
		name, in string
		kind     string
		title    string
		year     int
		season   int
		episode  int
		quality  string
		review   bool
	}{
		{"english series SxxExx", "Breaking.Bad.S02E04.1080p.WEB-DL.x265.mkv", KindSeries, "Breaking Bad", 0, 2, 4, "1080", false},
		{"lowercase se", "the last of us s1e9 720p", KindSeries, "the last of us", 0, 1, 9, "720", false},
		{"persian season and episode", "سریال پوست شیر فصل ۲ قسمت ۴ دوبله فارسی 720p", KindSeries, "پوست شیر", 0, 2, 4, "720", false},
		{"persian digits in caption", "🎬 سریال شاهگوش\nفصل ۱ قسمت ۱۲\nکیفیت 1080", KindSeries, "شاهگوش", 0, 1, 12, "1080", false},
		{"episode only needs a person", "سریال گاندو قسمت 4 دوبله فارسی", KindSeries, "گاندو", 0, 0, 4, "", true},
		{"nxn style", "Friends 3x07 480p", KindSeries, "Friends", 0, 3, 7, "480", false},
		{"film with year and quality", "Inception.2010.1080p.BluRay.x264.mkv", KindFilm, "Inception", 2010, 0, 0, "1080", false},
		{"film with parenthesised year", "The Godfather (1972) 720p", KindFilm, "The Godfather", 1972, 0, 0, "720", false},
		{"persian film", "دانلود فیلم جدایی نادر از سیمین 2011 دوبله فارسی 1080p", KindFilm, "جدایی نادر از سیمین", 2011, 0, 0, "1080", false},
		{"persian film with persian year", "فیلم قیصر ۱۳۴۸", KindFilm, "قیصر 1348", 0, 0, 0, "", true},
		{"film without year is uncertain", "Some Movie 720p", KindFilm, "Some Movie", 0, 0, 0, "720", true},
		{"year as the whole title", "2012", KindFilm, "2012", 0, 0, 0, "", true},
		{"movie titled with a year then real year", "1917 (2019) 1080p", KindFilm, "1917", 2019, 0, 0, "1080", false},
		{"4k", "Dune 2021 4K HDR", KindFilm, "Dune", 2021, 0, 0, "2160", false},
		{"subtitle tag", "Parasite 2019 زیرنویس فارسی 1080p", KindFilm, "Parasite", 2019, 0, 0, "1080", false},
		{"hashtags and links are noise", "#فیلم #اکشن\nJohn Wick 2014 1080p\nt.me/somechannel @promo", KindFilm, "John Wick", 2014, 0, 0, "1080", false},
		{"english words season episode", "Dark Season 2 Episode 5 720p", KindSeries, "Dark", 0, 2, 5, "720", false},
		{"underscores", "Game_of_Thrones_S08E06_1080p.mp4", KindSeries, "Game of Thrones", 0, 8, 6, "1080", false},
		{"arabic digits", "سریال بازی تاج فصل ٣ قسمت ٠٥ 480p", KindSeries, "بازی تاج", 0, 3, 5, "480", false},
		{"arabic yeh and kaf", "سريال كيميا فصل 1 قسمت 2 720p", KindSeries, "کیمیا", 0, 1, 2, "720", false},
		{"nothing useful", "👍🔥", KindFilm, "", 0, 0, 0, "", true},
		{"download prefix", "Download Movie Avatar 2009 1080p", KindFilm, "Avatar", 2009, 0, 0, "1080", false},
		{"episode marker word", "Chernobyl Ep 3 2019 1080p", KindSeries, "Chernobyl", 2019, 0, 3, "1080", true},
		{"S and E with dot", "Lost.S03.E11.720p.HDTV", KindSeries, "Lost", 0, 3, 11, "720", false},
		{"resolution is not a nxn", "Matrix 1999 1920x1080 1080p", KindFilm, "Matrix", 1999, 0, 0, "1080", false},
		{"series word without episode", "سریال ریک و مورتی", KindSeries, "ریک و مورتی", 0, 0, 0, "", true},
		{"mixed persian english", "Money Heist | سریال خانه کاغذی S05E10 1080p", KindSeries, "Money Heist", 0, 5, 10, "1080", false},
		{"zwnj in title", "فیلم می‌خواهم زنده بمانم 2021 720p", KindFilm, "می خواهم زنده بمانم", 2021, 0, 0, "720", false},
		{"2160p", "Oppenheimer.2023.2160p.UHD.BluRay", KindFilm, "Oppenheimer", 2023, 0, 0, "2160", false},
		{"360p", "Old Movie 1975 360p", KindFilm, "Old Movie", 1975, 0, 0, "360", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := Parse(c.in)
			if m.Kind != c.kind || m.Title != c.title || m.Year != c.year || m.Season != c.season || m.Episode != c.episode || m.Quality != c.quality {
				t.Fatalf("Parse(%q) = %+v\nwant kind=%s title=%q year=%d s=%d e=%d q=%q", c.in, m, c.kind, c.title, c.year, c.season, c.episode, c.quality)
			}
			if got := m.Confidence < MinConfidence; got != c.review {
				t.Errorf("review=%v want %v (confidence %d)", got, c.review, m.Confidence)
			}
		})
	}
}

func TestDubAndSubTagsAreRecognisedButNotKeptInTheTitle(t *testing.T) {
	m := Parse("فیلم اینترستلار 2014 دوبله فارسی زیرنویس چسبیده 1080p")
	if !m.Dubbed || !m.Subbed || m.Title != "اینترستلار" {
		t.Fatalf("%+v", m)
	}
}

func TestBestTakesTheMostConfidentSourceAndFillsGapsFromTheOthers(t *testing.T) {
	m := Best("video_0231.mp4", "سریال سقوط فصل 2 قسمت 3", "کیفیت 1080 🔥")
	if m.Title != "سقوط" || m.Season != 2 || m.Episode != 3 {
		t.Fatalf("%+v", m)
	}
	m = Best("Dune.2021.mkv", "Dune 1080p")
	if m.Quality != "1080" || m.Year != 2021 || m.Confidence < MinConfidence {
		t.Fatalf("gap not filled: %+v", m)
	}
	if m := Best("", "  "); m.Confidence != 0 {
		t.Fatalf("empty input is confident: %+v", m)
	}
}

func TestTheSameEpisodeInTheSameQualityHasOneKeyWhateverTheSpelling(t *testing.T) {
	a := Key(Parse("Breaking Bad S02E04 720p"))
	b := Key(Parse("breaking.bad.S2E4.720p"))
	if a == "" || a != b {
		t.Fatalf("%q != %q", a, b)
	}
	for name, other := range map[string]string{"episode": "Breaking Bad S02E05 720p", "quality": "Breaking Bad S02E04 1080p", "film year": "Dune 1984"} {
		if Key(Parse(other)) == a {
			t.Fatalf("%s shares a key", name)
		}
	}
	if Key(Parse("Dune 1984")) == Key(Parse("Dune 2021")) {
		t.Fatal("two films share a key")
	}
}

func TestEveryEpisodeAndQualityOfASeriesIsOneGroup(t *testing.T) {
	want := GroupKey(KindSeries, "Dark", 0)
	for _, text := range []string{"Dark S01E01 720p", "dark.S02E10.1080p", "The Dark S03E02", "سریال Dark فصل 2 قسمت 4 دوبله"} {
		if got := Parse(text); GroupKey(got.Kind, got.Title, got.Year) != want {
			t.Errorf("%q -> %q (title %q)", text, GroupKey(got.Kind, got.Title, got.Year), got.Title)
		}
	}
	if GroupKey(KindFilm, "Dune", 1984) == GroupKey(KindFilm, "Dune", 2021) || GroupKey(KindFilm, "Dune", 2021) == GroupKey(KindSeries, "Dune", 0) {
		t.Fatal("films of two years, or a film and a series, share a group")
	}
}

func TestPersianSpellingVariantsShareAGroupAndAnEmptyTitleHasNone(t *testing.T) {
	if GroupKey(KindSeries, "سقوط", 0) != GroupKey(KindSeries, "  سُقوط\u200c ", 0) || GroupKey(KindSeries, "كتاب", 0) != GroupKey(KindSeries, "کتاب", 0) {
		t.Fatal("variants of one title got two groups")
	}
	if GroupKey(KindSeries, " 720p ", 0) != "" || GroupKey(KindFilm, "", 2000) != "" {
		t.Fatal("a title that says nothing has a group")
	}
}

func TestQualityRankOrders(t *testing.T) {
	if !(QualityRank("2160") > QualityRank("1080") && QualityRank("1080") > QualityRank("720") && QualityRank("720") > QualityRank("480") && QualityRank("") == 0) {
		t.Fatal("rank order")
	}
}

func TestCleanCaptionDropsLinksMentionsAndCapsLength(t *testing.T) {
	got := CleanCaption("Hello @chan\n\n\n\nsee https://t.me/+AbCdEf and t.me/x\nline", 1024)
	if got != "Hello\n\nsee  and\nline" && got != "Hello\n\nsee and\nline" {
		t.Fatalf("%q", got)
	}
	long := make([]rune, 2000)
	for i := range long {
		long[i] = 'ب'
	}
	if n := len([]rune(CleanCaption(string(long), 1024))); n != 1024 {
		t.Fatalf("len %d", n)
	}
}

func TestAFileNameThatOnlyHasAnEpisodeTakesTheTitleAndSeasonFromThePost(t *testing.T) {
	m := Best("E10.720p.mkv", "Dark S02 دوبله")
	if m.Title != "Dark" || m.Season != 2 || m.Episode != 10 || m.Quality != "720" {
		t.Fatalf("%+v", m)
	}
}

func TestSeriesFilesThatNameNoEpisodeAreNeverTheSameFile(t *testing.T) {
	if k := Key(Meta{Kind: KindSeries, Title: "Dark"}); k != "" {
		t.Fatalf("%q", k)
	}
}

func TestAQualityTypedByAPersonHasTheParsersSpelling(t *testing.T) {
	for in, want := range map[string]string{"720p": "720", "1080P": "1080", "4K": "2160", "۴۸۰": "480", "": "", "hd": ""} {
		if got := NormalizeQuality(in); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}
