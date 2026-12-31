package store

import "sort"

// Playlists, artist follows, search log and bot settings — all
// per-instance, same isolation contract as the rest of the store.

type Playlist struct {
	ID     string
	Name   string
	Tracks []string
}

type Settings struct {
	WelcomeFA      string
	WelcomeEN      string
	DefaultLang    string // fa|en
	DefaultQuality int    // 128|320, capped by plan at delivery
	AdsApproved    bool   // paid plans only; free plan ads are mandatory
}

func (s *Store) ensureExtra() {
	if s.playlists == nil {
		s.playlists = map[string]map[int64][]*Playlist{}
		s.follows = map[string]map[int64]map[string]bool{}
		s.searchLog = map[string][]SearchEntry{}
		s.settings = map[string]Settings{}
	}
}

type SearchEntry struct {
	Query   string
	Results int
	At      int64
}

func (s *Store) LogSearch(instance, query string, results int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureExtra()
	s.searchLog[instance] = append(s.searchLog[instance],
		SearchEntry{Query: query, Results: results, At: s.Now().Unix()})
	if len(s.searchLog[instance]) > 1000 {
		s.searchLog[instance] = s.searchLog[instance][len(s.searchLog[instance])-1000:]
	}
}

// TopQueries and MissedQueries power the owner panel: what users ask
// for, and what the archive lacks (so the owner adds it privately).
func (s *Store) TopQueries(instance string, limit int, missedOnly bool) []SearchEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureExtra()
	counts := map[string]*SearchEntry{}
	for _, e := range s.searchLog[instance] {
		if missedOnly && e.Results > 0 {
			continue
		}
		c := counts[e.Query]
		if c == nil {
			c = &SearchEntry{Query: e.Query, Results: e.Results}
			counts[e.Query] = c
		}
		c.At++ // reuse At as count in the aggregate
	}
	out := make([]SearchEntry, 0, len(counts))
	for _, c := range counts {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At > out[j].At })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func (s *Store) CreatePlaylist(instance string, userID int64, name string) Playlist {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureExtra()
	s.seq++
	p := &Playlist{ID: "pl" + itoa(s.seq), Name: name}
	if s.playlists[instance] == nil {
		s.playlists[instance] = map[int64][]*Playlist{}
	}
	s.playlists[instance][userID] = append(s.playlists[instance][userID], p)
	return *p
}

func (s *Store) Playlists(instance string, userID int64) []Playlist {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureExtra()
	out := []Playlist{}
	for _, p := range s.playlists[instance][userID] {
		out = append(out, *p)
	}
	return out
}

func (s *Store) AddToPlaylist(instance string, userID int64, playlistID, trackID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureExtra()
	for _, p := range s.playlists[instance][userID] {
		if p.ID == playlistID {
			for _, t := range p.Tracks {
				if t == trackID {
					return true
				}
			}
			p.Tracks = append(p.Tracks, trackID)
			return true
		}
	}
	return false
}

func (s *Store) ToggleFollow(instance string, userID int64, artist string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureExtra()
	if s.follows[instance] == nil {
		s.follows[instance] = map[int64]map[string]bool{}
	}
	if s.follows[instance][userID] == nil {
		s.follows[instance][userID] = map[string]bool{}
	}
	if s.follows[instance][userID][artist] {
		delete(s.follows[instance][userID], artist)
		return false
	}
	s.follows[instance][userID][artist] = true
	return true
}

func (s *Store) Follows(instance string, userID int64) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureExtra()
	out := []string{}
	for a := range s.follows[instance][userID] {
		out = append(out, a)
	}
	sort.Strings(out)
	return out
}

func (s *Store) GetSettings(instance string) Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureExtra()
	st, ok := s.settings[instance]
	if !ok {
		return Settings{DefaultLang: "fa", DefaultQuality: 128}
	}
	return st
}

func (s *Store) PutSettings(instance string, st Settings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureExtra()
	s.settings[instance] = st
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	d := ""
	for n > 0 {
		d = string(rune('0'+n%10)) + d
		n /= 10
	}
	return d
}
