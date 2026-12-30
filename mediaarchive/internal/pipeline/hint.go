package pipeline

import (
	"github.com/mrjvadi/mediaarchive/internal/parse"
	"github.com/mrjvadi/mediaarchive/internal/store"
)

// confidentHint is the confidence of a file whose post named its title and,
// for a series, its season and episode: a person wrote that down, so it is
// published without review.
const confidentHint = 90

// applyHint lets what the post said about the link win over what the file's
// name says; whatever the post did not say stays as the file name gave it. The
// title group is keyed by the post's key title (the English name), so the
// episodes of one series land in one group however their files are named.
func applyHint(it *store.Item) {
	h := it.Hint
	if h == (parse.LinkMeta{}) {
		return
	}
	if h.Kind != "" {
		it.Kind = h.Kind
	}
	if h.Season > 0 {
		it.Season = h.Season
	}
	if h.Episode > 0 {
		it.Episode = h.Episode
	}
	if h.Quality != "" {
		it.Quality = h.Quality
	}
	it.Variant = h.Variant
	if h.Title == "" {
		return
	}
	it.Title = h.Title
	if h.Year > 0 {
		it.Year = h.Year
	}
	if key := parse.GroupKey(it.Kind, h.KeyTitle, it.Year); key != "" {
		it.GroupKey = key
		if it.Kind == parse.KindFilm || (it.Season > 0 && it.Episode > 0) {
			it.Confidence = max(it.Confidence, confidentHint)
		}
	}
}

// dedupeKey is the identity of an item's file in the catalog: title group,
// season, episode, quality and variant. A title the post gave in two names
// is keyed by the key title, as its group is.
func dedupeKey(it store.Item) string {
	title := it.Title
	if it.Hint.KeyTitle != "" && title == it.Hint.Title {
		title = it.Hint.KeyTitle
	}
	return parse.Key(parse.Meta{Kind: it.Kind, Title: title, Year: it.Year, Season: it.Season, Episode: it.Episode,
		Quality: it.Quality, Variant: it.Variant})
}
