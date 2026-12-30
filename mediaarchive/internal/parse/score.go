package parse

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// score says how sure the parser is, 0..100.
func score(m Meta) int {
	if m.Title == "" {
		return 20
	}
	n := 35 + kindScore(m)
	if utf8.RuneCountInString(m.Title) > 120 {
		n -= 20
	}
	if m.Year > 0 {
		n += 10
	}
	if m.Quality != "" {
		n += 10
	}
	// A series whose season is unknown cannot be filed under a season.
	if m.Kind == KindSeries && m.Season == 0 && n > 55 {
		n = 55
	}
	return min(n, 100)
}

// kindScore is how much the season, episode and year say about the kind.
func kindScore(m Meta) int {
	switch {
	case m.Kind == KindSeries && m.Season > 0 && m.Episode > 0:
		return 40
	case m.Kind == KindSeries && m.Episode > 0:
		return 25
	case m.Kind == KindSeries:
		return 10
	case m.Year > 0:
		return 30
	}
	return 10
}

// Best parses every candidate (file name first, then captions) and keeps the
// most confident result, filling its gaps from the others that agree on the
// kind.
func Best(candidates ...string) Meta {
	var all []Meta
	for _, c := range candidates {
		if strings.TrimSpace(c) != "" {
			all = append(all, Parse(c))
		}
	}
	if len(all) == 0 {
		return Meta{Kind: KindFilm, Confidence: 0}
	}
	best := all[0]
	for _, m := range all[1:] {
		if m.Confidence > best.Confidence {
			best = m
		}
	}
	for _, m := range all {
		fillGaps(&best, m)
	}
	best.Confidence = score(best)
	return best
}

// fillGaps takes from another reading of the same media what the best one
// lacks. «E10.mkv» under a post that says «Dark S02»: each knows what the other
// does not.
func fillGaps(best *Meta, m Meta) {
	if best.Title == "" {
		best.Title = m.Title
	}
	if m.Kind != best.Kind {
		return
	}
	if best.Kind == KindSeries && best.Season == 0 {
		best.Season = m.Season
	}
	if best.Kind == KindSeries && best.Episode == 0 {
		best.Episode = m.Episode
	}
	if best.Quality == "" {
		best.Quality = m.Quality
	}
	if best.Year == 0 {
		best.Year = m.Year
	}
	best.Dubbed = best.Dubbed || m.Dubbed
	best.Subbed = best.Subbed || m.Subbed
}

// QualityRank orders qualities, best highest.
func QualityRank(q string) int {
	switch q {
	case "2160":
		return 5
	case "1080":
		return 4
	case "720":
		return 3
	case "480":
		return 2
	case "360":
		return 1
	}
	return 0
}

// Key identifies one file of one title: the same film or episode in the same
// quality has the same key whatever the spelling, and another quality or
// another episode does not. It is empty when the title is, and for a series
// file that names neither season nor episode: nothing then says two such files
// are the same.
func Key(m Meta) string {
	g := GroupKey(m.Kind, m.Title, m.Year)
	if g == "" || (m.Kind == KindSeries && m.Season == 0 && m.Episode == 0) {
		return ""
	}
	key := g + "|" + m.Quality
	if m.Kind == KindSeries {
		key = g + "|" + itoa(m.Season) + "|" + itoa(m.Episode) + "|" + m.Quality
	}
	if m.Variant != "" {
		key += "|" + m.Variant
	}
	return key
}

func itoa(n int) string { return strconv.Itoa(n) }

// CleanCaption turns a source caption into one safe to show to users: no
// links, no mentions, one blank line at most, at most max runes.
func CleanCaption(s string, max int) string {
	s = reURL.ReplaceAllString(reMention.ReplaceAllString(s, ""), "")
	var out []string
	blank := false
	for _, ln := range strings.Split(s, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			if !blank && len(out) > 0 {
				out = append(out, "")
			}
			blank = true
			continue
		}
		blank = false
		out = append(out, ln)
	}
	r := []rune(strings.TrimSpace(strings.Join(out, "\n")))
	if len(r) > max {
		r = r[:max]
	}
	return strings.TrimSpace(string(r))
}
