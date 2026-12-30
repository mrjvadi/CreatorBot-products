package parse

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	// reNoise is what a title may still carry after a person typed it or a
	// parser cut it: quality, release and language tags and season or episode
	// words. None of it says which title this is.
	reNoise = regexp.MustCompile(`(?i)\b(?:2160|1080|720|480|360)\s*p?\b|\b4k\b|\b(?:season|episode|ep|complete|dubbed|subbed|subtitles?)\b|` +
		`(?:فصل|قسمت|دوبله|زیرنویس|فارسی|کیفیت|کامل)|` + reRelease.String())
	reArticle = regexp.MustCompile(`^(?:the|a|an)\s+`)
)

// foldLetters maps the variants of one Persian or Arabic letter to one rune
// and drops marks that carry no meaning in a title.
func foldLetters(r rune) rune {
	switch {
	case r == 'ة':
		return 'ه'
	case r == 'أ' || r == 'إ' || r == 'آ':
		return 'ا'
	case r == 'ؤ':
		return 'و'
	case r == 'ئ' || r == 'ى':
		return 'ی'
	case r == 'ـ' || (r >= 'ً' && r <= 'ٟ') || r == 'ٰ':
		return -1
	}
	return r
}

// titleWords reduces a title to the letters and digits that identify it.
func titleWords(title string) string {
	t := strings.ToLower(normalize(title))
	t = reNoise.ReplaceAllString(t, " ")
	t = reArticle.ReplaceAllString(strings.TrimSpace(t), "")
	var b strings.Builder
	for _, r := range strings.Map(foldLetters, t) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// GroupKey names the title group a file belongs to: a series is one group
// whatever its season, episode, quality or spelling («Dark», «the.dark»,
// «Dark 720p»); a film is one group per year. It is empty when the title says
// nothing, and the caller then needs another way to group the file.
func GroupKey(kind, title string, year int) string {
	words := titleWords(title)
	switch {
	case words == "":
		return ""
	case kind == KindSeries:
		return "s|" + words
	case year > 0:
		return "f|" + words + "|" + itoa(year)
	}
	return "f|" + words
}

// Normalize makes Persian and English text comparable: ASCII digits, Persian
// letters, no zero-width joiners or decoration.
func Normalize(s string) string { return normalize(s) }

// NormalizeQuality maps what a person types («720p», «1080P», «4K») to the
// form the parser gives («720», «1080», «2160»), so one quality has one
// spelling in the catalog. Text that is no quality gives "".
func NormalizeQuality(q string) string {
	g := reQuality.FindStringSubmatch(normalize(q))
	switch {
	case g == nil:
		return ""
	case g[1] == "":
		return "2160"
	}
	return g[1]
}
