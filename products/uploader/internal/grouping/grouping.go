// Package grouping proposes which files that arrived together belong in one
// code. It is pure: it sees only what is known about each file.
package grouping

import (
	"slices"
	"strconv"
	"time"

	"github.com/mrjvadi/products/uploader/internal/medianame"
)

// File is one file an admin sent.
type File struct {
	ID    int64  // the message id; files are ordered by it
	Album string // media_group_id, "" for a single message
	Info  medianame.Info
}

// Group is the files proposed for one code, in the order they go in it.
type Group struct {
	// Title, Season and Episode are what every file of the group agrees on.
	Title           string
	Season, Episode int
	Files           []File
}

// The setting that switches grouping on, and how long to wait after the last
// file.
const (
	SettingOn     = "intake.group_on"
	SettingWindow = "intake.group_window"

	MinWindow     = 5
	DefaultWindow = 10
	MaxWindow     = 60
)

// Window reads the stored window; anything outside the range is the default.
func Window(stored string) time.Duration {
	n, err := strconv.Atoi(stored)
	if err != nil || n < MinWindow || n > MaxWindow {
		n = DefaultWindow
	}
	return time.Duration(n) * time.Second
}

// Units splits files into posts: an album is one unit, every other file its
// own. Units are ordered by their first message.
func Units(files []File) []Group {
	sorted := slices.Clone(files)
	slices.SortStableFunc(sorted, func(a, b File) int { return int(min(max(a.ID-b.ID, -1), 1)) })
	var out []Group
	byAlbum := map[string]int{}
	for _, f := range sorted {
		if i, ok := byAlbum[f.Album]; ok && f.Album != "" {
			out[i].Files = append(out[i].Files, f)
			continue
		}
		byAlbum[f.Album] = len(out)
		out = append(out, Group{Files: []File{f}})
	}
	for i := range out {
		out[i].Title, out[i].Season, out[i].Episode, _ = common(out[i].Files)
	}
	return out
}

type episodeKey struct {
	title           string
	season, episode int
}

// Propose puts the units that are the same title and episode in different
// qualities into one group, ordered by quality. A unit whose title or quality
// is unknown, and two units of the same variant, stay apart.
func Propose(files []File) []Group {
	units := Units(files)
	buckets := map[episodeKey][]int{}
	for i, u := range units {
		title, season, episode, same := common(u.Files)
		if same && title != "" && allKnowQuality(u.Files) {
			k := episodeKey{title, season, episode}
			buckets[k] = append(buckets[k], i)
		}
	}
	merged := map[int]bool{}
	out := make([]Group, 0, len(units))
	for i, u := range units {
		if merged[i] {
			continue
		}
		members := buckets[episodeKey{u.Title, u.Season, u.Episode}]
		if len(members) < 2 || members[0] != i || !distinctVariants(units, members) {
			out = append(out, u)
			continue
		}
		ordered := slices.Clone(members)
		slices.SortStableFunc(ordered, func(a, b int) int { return rank(units[a]) - rank(units[b]) })
		g := Group{Title: u.Title, Season: u.Season, Episode: u.Episode}
		for _, m := range ordered {
			merged[m] = true
			g.Files = append(g.Files, units[m].Files...)
		}
		out = append(out, g)
	}
	return out
}

// All puts every file in one group, in the order they were sent.
func All(files []File) []Group {
	units := Units(files)
	var g Group
	for _, u := range units {
		g.Files = append(g.Files, u.Files...)
	}
	if len(g.Files) == 0 {
		return nil
	}
	g.Title, g.Season, g.Episode, _ = common(g.Files)
	return []Group{g}
}

// Qualities lists the known qualities of a group, lowest first.
func (g Group) Qualities() []int {
	var out []int
	for _, f := range g.Files {
		if q := f.Info.Quality; q != 0 && !slices.Contains(out, q) {
			out = append(out, q)
		}
	}
	slices.Sort(out)
	return out
}

func common(files []File) (title string, season, episode int, same bool) {
	first := files[0].Info
	for _, f := range files[1:] {
		if f.Info.Title != first.Title || f.Info.Season != first.Season || f.Info.Episode != first.Episode {
			return "", 0, 0, false
		}
	}
	return first.Title, first.Season, first.Episode, true
}

func allKnowQuality(files []File) bool {
	return !slices.ContainsFunc(files, func(f File) bool { return f.Info.Quality == 0 })
}

// variant orders by quality, then plain before x265.
func variant(i medianame.Info) int {
	v := i.Quality * 2
	if i.HEVC {
		v++
	}
	return v
}

func rank(u Group) int {
	low := variant(u.Files[0].Info)
	for _, f := range u.Files[1:] {
		low = min(low, variant(f.Info))
	}
	return low
}

// distinctVariants reports that no two units offer the same variant.
func distinctVariants(units []Group, members []int) bool {
	seen := map[int]int{}
	for _, m := range members {
		for _, f := range units[m].Files {
			v := variant(f.Info)
			if owner, ok := seen[v]; ok && owner != m {
				return false
			}
			seen[v] = m
		}
	}
	return true
}
