package grouping

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/uploader/internal/medianame"
)

func file(id int64, album, name string) File {
	return File{ID: id, Album: album, Info: medianame.Parse(name, "")}
}

func shape(groups []Group) string {
	var out []string
	for _, g := range groups {
		var ids []string
		for _, f := range g.Files {
			ids = append(ids, fmt.Sprint(f.ID))
		}
		out = append(out, strings.Join(ids, ","))
	}
	return strings.Join(out, " | ")
}

func TestOneEpisodeInSeveralQualitiesIsOneCodeOrderedByQuality(t *testing.T) {
	got := Propose([]File{
		file(1, "", "Dark.S01E01.1080p.mkv"), file(2, "", "Dark.S01E02.720p.mkv"),
		file(3, "", "Dark.S01E01.480p.mkv"), file(4, "", "Dark.S01E01.1080p.x265.mkv"),
		file(5, "", "Dark.S02E01.720p.mkv"), file(6, "", "IMG_1.jpg"), file(7, "", "IMG_2.jpg"),
	})
	if s := shape(got); s != "3,1,4 | 2 | 5 | 6 | 7" {
		t.Fatalf("groups: %s", s)
	}
	if q := got[0].Qualities(); len(q) != 2 || q[0] != 480 || got[0].Episode != 1 {
		t.Fatalf("group: %+v qualities %v", got[0], q)
	}
}

func TestNothingUnknownOrRepeatedIsMerged(t *testing.T) {
	for name, files := range map[string][]File{
		"the same quality twice": {file(1, "", "Dark.S01E01.720p.mkv"), file(2, "", "Dark.S01E01.720p.mkv")},
		"a quality is unknown":   {file(1, "", "Dark.S01E01.mkv"), file(2, "", "Dark.S01E01.720p.mkv")},
		"no title":               {file(1, "", "720p.mkv"), file(2, "", "1080p.mkv")},
		"another episode":        {file(1, "", "Dark.S01E01.720p.mkv"), file(2, "", "Dark.S01E02.1080p.mkv")},
	} {
		if s := shape(Propose(files)); s != "1 | 2" {
			t.Errorf("%s: %s", name, s)
		}
	}
}

func TestAnAlbumIsNeverSplit(t *testing.T) {
	files := []File{
		file(3, "a", "Show.S01E03.720p.mkv"), file(1, "a", "Show.S01E01.720p.mkv"), file(2, "a", "Show.S01E02.720p.mkv"),
		file(4, "", "Show.S01E01.1080p.mkv"),
	}
	for name, got := range map[string][]Group{"proposed": Propose(files), "units": Units(files)} {
		if s := shape(got); s != "1,2,3 | 4" {
			t.Errorf("%s: %s", name, s)
		}
	}
	if s := shape(All(files)); s != "1,2,3,4" {
		t.Errorf("all: %s", s)
	}
	// An album that is itself one episode joins the other quality, whole.
	whole := []File{file(1, "b", "Show.S01E01.1080p.mkv"), file(2, "b", "Show.S01E01.720p.mkv"), file(3, "", "Show.S01E01.480p.mkv")}
	if s := shape(Propose(whole)); s != "3,1,2" {
		t.Errorf("an album of one episode: %s", s)
	}
}

func TestTheWindowStaysInItsRange(t *testing.T) {
	for in, want := range map[string]time.Duration{"": 10, "5": 5, "60": 60, "4": 10, "61": 10, "x": 10, "30": 30} {
		if got := Window(in); got != want*time.Second {
			t.Errorf("Window(%q) = %v", in, got)
		}
	}
	if All(nil) != nil {
		t.Error("no files, no group")
	}
}
