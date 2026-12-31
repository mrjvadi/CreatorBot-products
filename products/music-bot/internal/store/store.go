// Package store holds per-instance state: the customer's private
// archive, favorites, history, daily quota counters and the Telegram
// file_id cache. Every record is keyed by instance_id; in production
// this is Postgres with forced RLS, here an in-memory stand-in with
// the same isolation contract (tested).
package store

import (
	"fmt"
	"sync"
	"time"

	"github.com/mrjvadi/products/music-bot/internal/domain"
)

type Store struct {
	mu        sync.Mutex
	private   map[string]map[string]domain.Track // instance -> trackID -> track
	favorites map[string]map[int64]map[string]bool
	history   map[string]map[int64][]string
	usage     map[string]map[string]*usage // instance -> day -> counters
	fileIDs   map[string]string            // instance|track|quality -> file_id
	seq       int
	playlists map[string]map[int64][]*Playlist
	follows   map[string]map[int64]map[string]bool
	searchLog map[string][]SearchEntry
	settings  map[string]Settings
	Now       func() time.Time
}

type usage struct{ searches, deliveries int }

func New() *Store {
	return &Store{
		private:   map[string]map[string]domain.Track{},
		favorites: map[string]map[int64]map[string]bool{},
		history:   map[string]map[int64][]string{},
		usage:     map[string]map[string]*usage{},
		fileIDs:   map[string]string{},
		Now:       time.Now,
	}
}

// AddPrivate adds a track to the customer's own archive. Available on
// every plan (owner decision); only the cap differs by plan.
func (s *Store) AddPrivate(instance string, plan domain.Plan, t domain.Track) (domain.Track, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.private[instance]
	if m == nil {
		m = map[string]domain.Track{}
		s.private[instance] = m
	}
	if len(m) >= plan.PrivateTrackCap {
		return domain.Track{}, domain.ErrPrivateCapFull
	}
	s.seq++
	t.ID = fmt.Sprintf("p-%s-%d", instance, s.seq)
	t.Source = domain.SourcePrivate
	t.InstanceID = instance
	t.Status = domain.StatusApproved
	if len(t.Qualities) == 0 {
		t.Qualities = []domain.Quality{domain.Quality128}
	}
	m[t.ID] = t
	return t, nil
}

func (s *Store) PrivateTracks(instance string) []domain.Track {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.Track, 0, len(s.private[instance]))
	for _, t := range s.private[instance] {
		out = append(out, t)
	}
	return out
}

// GetPrivate only ever returns the track to its owning instance.
func (s *Store) GetPrivate(instance, id string) (domain.Track, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.private[instance][id]
	return t, ok
}

func (s *Store) RemovePrivate(instance, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.private[instance][id]; !ok {
		return domain.ErrNotFound
	}
	delete(s.private[instance], id)
	return nil
}

func (s *Store) day() string { return s.Now().UTC().Format("2006-01-02") }

func (s *Store) counters(instance string) *usage {
	d := s.usage[instance]
	if d == nil {
		d = map[string]*usage{}
		s.usage[instance] = d
	}
	u := d[s.day()]
	if u == nil {
		u = &usage{}
		d[s.day()] = u
	}
	return u
}

// ChargeSearch / ChargeDelivery enforce the plan quota atomically.
func (s *Store) ChargeSearch(instance string, plan domain.Plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.counters(instance)
	if u.searches >= plan.SearchPerDay {
		return domain.ErrQuotaExceeded
	}
	u.searches++
	return nil
}

func (s *Store) ChargeDelivery(instance string, plan domain.Plan) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.counters(instance)
	if u.deliveries >= plan.DeliverPerDay {
		return domain.ErrQuotaExceeded
	}
	u.deliveries++
	return nil
}

func (s *Store) Usage(instance string) (searches, deliveries int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.counters(instance)
	return u.searches, u.deliveries
}

// file_id cache is per instance: a file_id uploaded by one bot cannot
// be sent by another, so each bot caches its own after first upload.
func fileKey(instance, trackID string, q domain.Quality) string {
	return fmt.Sprintf("%s|%s|%d", instance, trackID, q)
}

func (s *Store) FileID(instance, trackID string, q domain.Quality) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.fileIDs[fileKey(instance, trackID, q)]
	return id, ok
}

func (s *Store) PutFileID(instance, trackID string, q domain.Quality, fileID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fileIDs[fileKey(instance, trackID, q)] = fileID
}

func (s *Store) ToggleFavorite(instance string, userID int64, trackID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.favorites[instance]
	if m == nil {
		m = map[int64]map[string]bool{}
		s.favorites[instance] = m
	}
	if m[userID] == nil {
		m[userID] = map[string]bool{}
	}
	if m[userID][trackID] {
		delete(m[userID], trackID)
		return false
	}
	m[userID][trackID] = true
	return true
}

func (s *Store) Favorites(instance string, userID int64) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []string{}
	for id := range s.favorites[instance][userID] {
		out = append(out, id)
	}
	return out
}

func (s *Store) AddHistory(instance string, userID int64, trackID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.history[instance]
	if m == nil {
		m = map[int64][]string{}
		s.history[instance] = m
	}
	m[userID] = append([]string{trackID}, m[userID]...)
	if len(m[userID]) > 50 {
		m[userID] = m[userID][:50]
	}
}

func (s *Store) History(instance string, userID int64) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string{}, s.history[instance][userID]...)
}
