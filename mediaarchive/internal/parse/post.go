package parse

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"
)

// Variants of one episode or film: the same file with Persian subtitles or
// dubbed into Persian. They are the archive contract's strings.
const (
	VariantSub = "sub"
	VariantDub = "dub"
)

// LinkMeta is what a post says about one of its links: the title, season,
// episode, quality and variant the person who wrote the post attached to it.
// It beats what the file's name says. Zero fields say nothing.
type LinkMeta struct {
	Kind string `json:"kind,omitempty"`
	// Title is both names the post gives; KeyTitle is the one the title group
	// is keyed by (the English name when there is one).
	Title    string `json:"title,omitempty"`
	KeyTitle string `json:"key_title,omitempty"`
	Year     int    `json:"year,omitempty"`
	Season   int    `json:"season,omitempty"`
	Episode  int    `json:"episode,omitempty"`
	Quality  string `json:"quality,omitempty"`
	Variant  string `json:"variant,omitempty"`
}

// Header is what the top of a post says about every link in it.
type Header struct {
	Kind, Title, KeyTitle string
	Year, Season          int
}

// PostLink is a link of a post and the words it hangs on. Offset is where the
// words start in the post's text, in UTF-16 code units as Telegram counts
// them, or -1 when the link is not in the text (a button).
type PostLink struct {
	Text   string
	Offset int
}

var (
	reTitleLine = regexp.MustCompile(`^[^\p{L}\p{N}]*(سریال|فیلم|انیمیشن|مستند)\s*[:：\-]\s*(.+)$`)
	reHourglass = regexp.MustCompile(`[⏳⌛]`)
	reTailYear  = regexp.MustCompile(`[\s(\[]*\b((?:19[3-9]\d)|(?:20[0-3]\d))\b[\s)\]]*$`)
	reSeasonNum = regexp.MustCompile(`\d{1,2}`)
	reSeasonOrd = regexp.MustCompile(`فصل\s*[:\-]?\s*([^\s/،,0-9]+)`)
	reSeasonS05 = regexp.MustCompile(`(?i)(?:^|[\s(\[])s(\d{1,2})(?:[\s)\]]|$)`)
	reEpisodeAt = regexp.MustCompile(`(?i)(?:قسمت|\bepisode|\bep|\be)\s*[:.\-]?\s*(\d{1,3})`)
	reVariantEn = regexp.MustCompile(`(?i)\b(dub(?:bed)?|sub(?:s|bed|titles?)?)\b`)
)

// ordinalSeason reads a Persian ordinal («پنجم», «بیستمین») as a number, 0 when
// the word is none.
func ordinalSeason(word string) int {
	word = strings.TrimSuffix(word, "ین")
	for i, w := range [...]string{"اول", "دوم", "سوم", "چهارم", "پنجم", "ششم", "هفتم", "هشتم", "نهم", "دهم",
		"یازدهم", "دوازدهم", "سیزدهم", "چهاردهم", "پانزدهم", "شانزدهم", "هفدهم", "هجدهم", "نوزدهم", "بیستم"} {
		if w == word {
			return i + 1
		}
	}
	return 0
}

// ReadHeader reads the title line («سریال : اصیل ها ⏳ Originals 2018») and the
// season line («فصل پنجم / 5», «فصل 5», «S05») of a post. Anything it does not
// find stays empty.
func ReadHeader(text string) Header {
	var h Header
	for _, ln := range strings.Split(text, "\n") {
		ln = strings.TrimSpace(ln)
		if h.Kind == "" {
			readTitleLine(&h, ln)
		}
		if h.Season == 0 {
			h.Season = seasonOf(Normalize(ln))
		}
	}
	if h.Kind == "انیمیشن" || h.Kind == "مستند" {
		h.Kind = KindFilm
		if h.Season > 0 {
			h.Kind = KindSeries
		}
	}
	if h.Season > 0 && h.Kind == KindFilm {
		h.Kind = KindSeries
	}
	return h
}

func readTitleLine(h *Header, ln string) {
	g := reTitleLine.FindStringSubmatch(ln)
	if g == nil {
		return
	}
	h.Kind = KindFilm
	if g[1] == "سریال" {
		h.Kind = KindSeries
	} else if g[1] != "فیلم" {
		h.Kind = g[1]
	}
	persian, english := splitNames(g[2])
	english = Normalize(english)
	if loc := reTailYear.FindStringSubmatchIndex(english); loc != nil {
		h.Year = atoi(english[loc[2]:loc[3]])
		english = english[:loc[0]]
	}
	persian, english = cleanName(persian), cleanName(english)
	switch {
	case persian != "" && english != "":
		h.Title, h.KeyTitle = persian+" · "+english, english
	case english != "":
		h.Title, h.KeyTitle = english, english
	default:
		h.Title, h.KeyTitle = persian, persian
	}
}

// splitNames cuts «اصیل ها ⏳ Originals 2018» into the Persian and the English
// name. Without the hourglass the whole is one name, Persian when it has
// Persian letters.
func splitNames(s string) (persian, english string) {
	if parts := reHourglass.Split(s, 2); len(parts) == 2 {
		return parts[0], parts[1]
	}
	for _, r := range s {
		if unicode.Is(unicode.Arabic, r) {
			return s, ""
		}
	}
	return "", s
}

func cleanName(s string) string {
	s = strings.Trim(strings.Join(strings.Fields(Normalize(s)), " "), " -:،,.|")
	if letters(s) < 2 {
		return ""
	}
	return s
}

// seasonOf reads a season from a line that names one.
func seasonOf(ln string) int {
	if i := strings.Index(ln, "فصل"); i >= 0 {
		rest := ln[i:]
		if n := reSeasonNum.FindString(rest); n != "" {
			return atoi(n)
		}
		if g := reSeasonOrd.FindStringSubmatch(rest); g != nil {
			return ordinalSeason(g[1])
		}
		return 0
	}
	if g := reSeasonS05.FindStringSubmatch(ln); g != nil {
		return atoi(g[1])
	}
	return 0
}

// EpisodeBefore is the episode a link belongs to: the nearest «قسمت NN», «E NN»
// or «Ep NN» that comes before it on the same line. 0 when there is none, or
// the link is not in the text.
func EpisodeBefore(text string, l PostLink) int {
	if l.Offset < 0 {
		return 0
	}
	units := utf16.Encode([]rune(text))
	if l.Offset > len(units) {
		return 0
	}
	start := l.Offset
	for start > 0 && units[start-1] != '\n' {
		start--
	}
	prefix := Normalize(string(utf16.Decode(units[start:l.Offset])))
	all := reEpisodeAt.FindAllStringSubmatch(prefix, -1)
	if len(all) == 0 {
		return 0
	}
	return atoi(all[len(all)-1][1])
}

// VariantOf reads the words of a link: «زیرنویس» is sub, «دوبله» or «دوبله
// فارسی» is dub. Words that say both, or neither, give "".
func VariantOf(words string) string {
	words = Normalize(words)
	dub, sub := reDub.MatchString(words), reSub.MatchString(words)
	for _, g := range reVariantEn.FindAllString(words, -1) {
		if strings.HasPrefix(strings.ToLower(g), "dub") {
			dub = true
		} else {
			sub = true
		}
	}
	switch {
	case dub && !sub:
		return VariantDub
	case sub && !dub:
		return VariantSub
	}
	return ""
}

// ForLink is what the post says about one link.
func (h Header) ForLink(text string, l PostLink) LinkMeta {
	m := LinkMeta{Kind: h.Kind, Title: h.Title, KeyTitle: h.KeyTitle, Year: h.Year, Season: h.Season,
		Quality: NormalizeQuality(l.Text), Variant: VariantOf(l.Text)}
	if h.Kind != KindFilm {
		m.Episode = EpisodeBefore(text, l)
	}
	return m
}
