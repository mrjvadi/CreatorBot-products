// Package parse reads what a source post or a file name says about the media:
// title, film or series, season, episode, year and quality, in Persian and
// English. It is pure: text in, a result and a confidence score out. A low
// score is a decision to ask a person, not a guess to publish.
package parse

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// MinConfidence is the score from which a result is published without a
// person looking at it.
const MinConfidence = 65

// Kinds, the same strings as the archive contract.
const (
	KindFilm   = "film"
	KindSeries = "series"
)

// Meta is what was found. Season, Episode and Year are 0 when unknown.
type Meta struct {
	Kind    string
	Title   string
	Year    int
	Season  int
	Episode int
	Quality string // "480", "720", "1080", "2160"
	// Variant is VariantSub, VariantDub or "". The parser never sets it from a
	// file name: only a post that says which link is which does.
	Variant string
	Dubbed  bool // «دوبله فارسی»
	Subbed  bool // «زیرنویس»
	// SeriesHint is set when the text says «سریال» or "series" without giving
	// an episode.
	SeriesHint bool
	Confidence int
}

var (
	reSE      = regexp.MustCompile(`(?i)\bs(\d{1,2})[\s._-]*e(\d{1,3})\b`)
	reNxN     = regexp.MustCompile(`(?i)\b(\d{1,2})x(\d{2,3})\b`)
	reSeasonF = regexp.MustCompile(`فصل\s*[:\-]?\s*(\d{1,2})`)
	reSeasonS = regexp.MustCompile(`(?i)\bs(\d{1,2})\b`)
	reEpF     = regexp.MustCompile(`قسمت\s*[:\-]?\s*(\d{1,3})`)
	reSeasonE = regexp.MustCompile(`(?i)\bseason[\s._-]*(\d{1,2})\b`)
	reEpE     = regexp.MustCompile(`(?i)\b(?:episode|ep)[\s._-]*(\d{1,3})\b`)
	reEpBare  = regexp.MustCompile(`(?i)\be(\d{2,3})\b`)
	reQuality = regexp.MustCompile(`(?i)(?:^|[^0-9])(2160|1080|720|480|360)\s*p?(?:[^0-9]|$)|\b4k\b`)
	reYear    = regexp.MustCompile(`(?:^|[^0-9])((?:19[3-9]\d)|(?:20[0-3]\d))(?:[^0-9]|$)`)
	reExt     = regexp.MustCompile(`(?i)\.(mkv|mp4|avi|mov|webm|m4v|ts)$`)
	reHash    = regexp.MustCompile(`#\S+`)
	reURL     = regexp.MustCompile(`(?i)(?:https?://|t\.me/|www\.)\S+`)
	reMention = regexp.MustCompile(`@[A-Za-z0-9_]{3,}`)
	reRelease = regexp.MustCompile(`(?i)\b(web[\s.-]?dl|web[\s.-]?rip|blu[\s.-]?ray|bluray|brrip|bdrip|hdrip|hdtv|dvdrip|x264|x265|h264|h265|hevc|10bit|aac|dts|ac3|hardsub|softsub|dual[\s.-]?audio|proper|remux|hq)\b`)
	reDub     = regexp.MustCompile(`دوبله(?:\s*(?:ی)?\s*فارسی)?|(?i:\bdubbed\b)`)
	reSub     = regexp.MustCompile(`(?:زیر\s*نویس|زیرنویس)(?:\s*(?:ی)?\s*(?:فارسی|چسبیده|انگلیسی))?|(?i:\bsubbed\b|\bsubtitle[sd]?\b)`)
	reLead    = regexp.MustCompile(`(?i)^(?:(?:دانلود|فیلم|سریال|انیمیشن|مستند|download|movie|series|film)\s+)+`)
)

// normalize makes Persian and English text comparable: ASCII digits, Persian
// letters, no zero-width joiners or decoration.
func normalize(s string) string {
	return strings.Map(fold, s)
}

// fold maps one rune to its comparable form.
func fold(r rune) rune {
	switch {
	case r >= '۰' && r <= '۹':
		return '0' + (r - '۰')
	case r >= '٠' && r <= '٩':
		return '0' + (r - '٠')
	case r == 'ي':
		return 'ی'
	case r == 'ك':
		return 'ک'
	case isDecoration(r):
		return ' '
	}
	return r
}

func isDecoration(r rune) bool {
	switch r {
	case '\u200c', '\u200f', '\u200e', '_', '\ufe0f':
		return true
	}
	return unicode.Is(unicode.So, r) || unicode.Is(unicode.Sk, r)
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// Parse reads one piece of text (a file name, a caption or a post).
func Parse(text string) Meta {
	text = reHash.ReplaceAllString(reURL.ReplaceAllString(reMention.ReplaceAllString(normalize(text), " "), " "), " ")
	var m Meta
	lines := splitLines(text)
	whole := strings.Join(lines, "\n")
	readMarkers(&m, whole)
	for _, ln := range lines {
		if t := titleOf(ln); t != "" {
			m.Title = t
			break
		}
	}
	if m.Season > 0 || m.Episode > 0 || m.SeriesHint {
		m.Kind = KindSeries
	} else {
		m.Kind = KindFilm
	}
	m.Confidence = score(m)
	return m
}

func splitLines(s string) []string {
	var out []string
	for _, ln := range strings.Split(s, "\n") {
		if ln = strings.TrimSpace(ln); ln != "" {
			out = append(out, ln)
		}
	}
	return out
}

// readMarkers fills everything that is not the title.
func readMarkers(m *Meta, s string) {
	switch {
	case reSE.MatchString(s):
		g := reSE.FindStringSubmatch(s)
		m.Season, m.Episode = atoi(g[1]), atoi(g[2])
	case reNxN.MatchString(s):
		g := reNxN.FindStringSubmatch(s)
		m.Season, m.Episode = atoi(g[1]), atoi(g[2])
	default:
		readWordMarkers(m, s)
	}
	if g := reQuality.FindStringSubmatch(s); g != nil {
		m.Quality = g[1]
		if m.Quality == "" {
			m.Quality = "2160" // "4k"
		}
	}
	m.Year = yearOf(s)
	m.Dubbed = reDub.MatchString(s)
	m.Subbed = reSub.MatchString(s)
	low := strings.ToLower(s)
	m.SeriesHint = strings.Contains(s, "سریال") || strings.Contains(low, "series")
}

func readWordMarkers(m *Meta, s string) {
	if g := reSeasonF.FindStringSubmatch(s); g != nil {
		m.Season = atoi(g[1])
	} else if g := reSeasonE.FindStringSubmatch(s); g != nil {
		m.Season = atoi(g[1])
	} else if g := reSeasonS.FindStringSubmatch(s); g != nil {
		m.Season = atoi(g[1])
	}
	switch {
	case reEpF.MatchString(s):
		m.Episode = atoi(reEpF.FindStringSubmatch(s)[1])
	case reEpE.MatchString(s):
		m.Episode = atoi(reEpE.FindStringSubmatch(s)[1])
	case reEpBare.MatchString(s):
		m.Episode = atoi(reEpBare.FindStringSubmatch(s)[1])
	}
}

// yearOf picks the last plausible year. A lone year at the very start of the
// text with nothing after it is a title («2012»), not a year.
func yearOf(s string) int {
	all := reYear.FindAllStringSubmatch(s, -1)
	if len(all) == 0 {
		return 0
	}
	y := atoi(all[len(all)-1][1])
	if len(all) == 1 && strings.HasPrefix(strings.TrimLeft(s, "([ "), strconv.Itoa(y)) {
		rest := strings.TrimSpace(s[strings.Index(s, strconv.Itoa(y))+4:])
		if rest == "" || strings.HasPrefix(rest, ")") {
			return 0
		}
	}
	return y
}

// firstMarker is where a line's title ends: the earliest marker in it.
func firstMarker(line string) int {
	cut := len(line)
	for _, re := range []*regexp.Regexp{reSE, reNxN, reSeasonF, reEpF, reSeasonE, reSeasonS, reEpE, reEpBare, reQuality, reDub, reSub, reRelease} {
		if loc := re.FindStringIndex(line); loc != nil && loc[0] < cut {
			cut = loc[0]
		}
	}
	if i := strings.Index(line, "|"); i > 0 && i < cut {
		cut = i
	}
	if loc := reYear.FindStringSubmatchIndex(line); loc != nil && loc[2] > 0 && loc[2] < cut {
		cut = loc[2]
	}
	return cut
}

// titleOf cuts a line at its first marker and cleans what is left.
func titleOf(line string) string {
	line = reExt.ReplaceAllString(line, "")
	t := strings.Map(func(r rune) rune {
		if strings.ContainsRune(".|•–—[]()", r) {
			return ' '
		}
		return r
	}, line[:firstMarker(line)])
	t = strings.TrimSpace(strings.Join(strings.Fields(t), " "))
	t = strings.Trim(reLead.ReplaceAllString(t, ""), " -:،,")
	if letters(t) < 2 {
		return ""
	}
	return t
}

func letters(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			n++
		}
	}
	return n
}
