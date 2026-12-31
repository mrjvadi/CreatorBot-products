// Package archive is the central, platform-owned music archive.
//
// In production this lives in a central service; customer bots reach
// it over NATS (svc.v1.music.*) and never touch its database. The
// interface below is that boundary: swap MockArchive for the real
// owner archive without changing the bot. No real music source is
// connected in this build; the mock holds fake metadata only.
package archive

import (
	"sort"
	"strings"
	"sync"

	"github.com/mrjvadi/products/music-bot/internal/domain"
)

// Central is the read boundary customer bots use.
type Central interface {
	Search(query string, limit int) []domain.Track
	Get(id string) (domain.Track, bool)
	Chart(limit int) []domain.Track
	RecordPlay(id string)
}

// Publishable: approved, and central tracks need complete provenance.
func Publishable(t domain.Track) bool {
	if t.Status != domain.StatusApproved {
		return false
	}
	if t.Source == domain.SourceCentral && !t.Provenance.Complete() {
		return false
	}
	return true
}

// Normalize folds Persian/Arabic variants and case so search works
// the way users type: ی/ي, ک/ك, ZWNJ, diacritics, extra spaces.
func Normalize(s string) string {
	r := strings.NewReplacer(
		"ي", "ی", "ك", "ک", "ة", "ه", "ؤ", "و", "إ", "ا", "أ", "ا",
		"‌", " ", "ـ", "",
		// Punctuation a beginner may type (e.g. "ترانه: ویژه") is a
		// word separator, never part of a searchable word.
		":", " ", "：", " ", "،", " ", "؛", " ", "؟", " ", "?", " ",
		"!", " ", "«", " ", "»", " ", "(", " ", ")", " ", "-", " ",
	)
	s = r.Replace(strings.ToLower(strings.TrimSpace(s)))
	var b strings.Builder
	for _, ch := range s {
		if ch >= 'ً' && ch <= 'ٟ' { // Arabic diacritics
			continue
		}
		b.WriteRune(ch)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Score ranks a track against a normalized query; 0 means no match.
func Score(t domain.Track, q string) int {
	if q == "" {
		return 0
	}
	title, artist, album := Normalize(t.Title), Normalize(t.Artist), Normalize(t.Album)
	switch {
	case title == q:
		return 100
	case strings.HasPrefix(title, q):
		return 80
	case strings.Contains(title, q):
		return 60
	case strings.Contains(artist, q):
		return 50
	case strings.Contains(album, q):
		return 30
	case t.Lyrics != "" && strings.Contains(Normalize(t.Lyrics), q):
		return 25 // search by a lyric fragment
	}
	// every query word somewhere in title+artist
	hay := title + " " + artist + " " + album
	for _, w := range strings.Fields(q) {
		if !strings.Contains(hay, w) {
			return 0
		}
	}
	return 20
}

func Rank(tracks []domain.Track, query string, limit int) []domain.Track {
	q := Normalize(query)
	type scored struct {
		t domain.Track
		s int
	}
	var out []scored
	for _, t := range tracks {
		if !Publishable(t) {
			continue
		}
		if s := Score(t, q); s > 0 {
			out = append(out, scored{t, s})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].s != out[j].s {
			return out[i].s > out[j].s
		}
		// Equal relevance: the customer's own private track first —
		// it is their deliberate choice.
		if out[i].t.Source != out[j].t.Source {
			return out[i].t.Source == domain.SourcePrivate
		}
		return out[i].t.Plays > out[j].t.Plays
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	res := make([]domain.Track, len(out))
	for i, o := range out {
		res[i] = o.t
	}
	return res
}

// MockArchive is the fake central archive for local runs/tests.
type MockArchive struct {
	mu     sync.Mutex
	tracks map[string]domain.Track
}

func NewMock(tracks []domain.Track) *MockArchive {
	m := &MockArchive{tracks: map[string]domain.Track{}}
	for _, t := range tracks {
		t.Source = domain.SourceCentral
		t.InstanceID = ""
		if t.Status == "" || !t.Provenance.Complete() {
			// No provenance = review queue, never published by default.
			if t.Status != domain.StatusWithdrawn {
				t.Status = domain.StatusPending
			}
		}
		m.tracks[t.ID] = t
	}
	return m
}

func (m *MockArchive) Search(query string, limit int) []domain.Track {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := make([]domain.Track, 0, len(m.tracks))
	for _, t := range m.tracks {
		all = append(all, t)
	}
	return Rank(all, query, limit)
}

func (m *MockArchive) Get(id string) (domain.Track, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tracks[id]
	if !ok || !Publishable(t) {
		return domain.Track{}, false
	}
	return t, true
}

func (m *MockArchive) Chart(limit int) []domain.Track {
	m.mu.Lock()
	defer m.mu.Unlock()
	var all []domain.Track
	for _, t := range m.tracks {
		if Publishable(t) {
			all = append(all, t)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Plays > all[j].Plays })
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all
}

func (m *MockArchive) RecordPlay(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.tracks[id]; ok {
		t.Plays++
		m.tracks[id] = t
	}
}

// IngestCentral puts a central track into the review queue (pending).
// It is invisible to search/delivery until Approve with provenance.
func (m *MockArchive) IngestCentral(t domain.Track) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t.Source = domain.SourceCentral
	t.InstanceID = ""
	t.Status = domain.StatusPending
	m.tracks[t.ID] = t
}

// Approve publishes a pending central track only with complete
// provenance and a named reviewer. Returns false otherwise.
func (m *MockArchive) Approve(id string, prov domain.Provenance) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tracks[id]
	if !ok || !prov.Complete() {
		return false
	}
	t.Provenance = prov
	t.Status = domain.StatusApproved
	m.tracks[id] = t
	return true
}

// Withdraw is the one-place takedown: the track disappears from every
// customer bot at once. Owner-side operation, not exposed to bots.
func (m *MockArchive) Withdraw(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t, ok := m.tracks[id]; ok {
		t.Status = domain.StatusWithdrawn
		m.tracks[id] = t
	}
}

// SeedFake returns fake metadata for demos/tests. No real music.
func SeedFake() []domain.Track {
	q := []domain.Quality{domain.Quality128, domain.Quality320}
	prov := domain.Provenance{Source: "sample-seed", License: "sample-only-not-for-sale", ReviewedBy: "court-sample", SampleOnly: true}
	_ = prov
	return []domain.Track{
		{ID: "c1", Title: "باران بهاری", Artist: "خواننده نمونه", Album: "آلبوم اول", Genre: "پاپ", Year: 2024, DurationSec: 214, Qualities: q, Plays: 900, Lyrics: "باران بهاری می‌بارد بر دل من", AddedAt: 200, Status: domain.StatusApproved, Provenance: prov},
		{ID: "c2", Title: "Spring Rain", Artist: "Sample Singer", Album: "First Album", Genre: "pop", Year: 2024, DurationSec: 198, Qualities: q, Plays: 700, Lyrics: "spring rain falling on my heart", AddedAt: 300, Status: domain.StatusApproved, Provenance: prov},
		{ID: "c3", Title: "شب مهتاب", Artist: "خواننده نمونه", Album: "آلبوم دوم", Genre: "سنتی", Year: 2023, DurationSec: 260, Qualities: q, Plays: 500, AddedAt: 100, Status: domain.StatusApproved, Provenance: prov},
		{ID: "c4", Title: "Midnight City", Artist: "Demo Band", Album: "Night", Genre: "rock", Year: 2022, DurationSec: 231, Qualities: q, Plays: 300, AddedAt: 400, Status: domain.StatusApproved, Provenance: prov},
	}
}

func (m *MockArchive) NewReleases(limit int) []domain.Track {
	m.mu.Lock()
	defer m.mu.Unlock()
	var all []domain.Track
	for _, t := range m.tracks {
		if Publishable(t) {
			all = append(all, t)
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].AddedAt > all[j].AddedAt })
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	return all
}
func (m *MockArchive) ByArtist(artist string) []domain.Track {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Track
	for _, t := range m.tracks {
		if Publishable(t) && Normalize(t.Artist) == Normalize(artist) {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Plays > out[j].Plays })
	return out
}
