// Package service is the bot's brain: search across both archive
// layers, delivery with quota and file_id cache, charts, playlists,
// follows and inline search. Plan comes from botpay via PlanSource;
// unknown plan fails closed.
package service

import (
	"net/url"
	"sort"
	"strings"

	"github.com/mrjvadi/products/music-bot/internal/archive"
	"github.com/mrjvadi/products/music-bot/internal/domain"
	"github.com/mrjvadi/products/music-bot/internal/store"
)

// PlanSource is botpay/the platform registry in production (NATS).
type PlanSource interface {
	Plan(instance string) (domain.Plan, error)
}

type MockPlans map[string]domain.Plan

func (m MockPlans) Plan(instance string) (domain.Plan, error) {
	p, ok := m[instance]
	if !ok {
		return domain.Plan{}, domain.ErrPlanUnknown
	}
	return p, nil
}

type Service struct {
	Central     archive.Central
	Store       *store.Store
	Plans       PlanSource
	Voice       VoiceDeps
	BotUsername string // for share links; empty = no share link fabricated
}

func (s *Service) plan(instance string) (domain.Plan, error) {
	if s.Plans == nil || s.Central == nil || s.Store == nil {
		return domain.Plan{}, domain.ErrPlanUnknown // fail-closed wiring
	}
	return s.Plans.Plan(instance)
}

// Search merges central + this instance's private archive. Private
// wins ties and duplicates (same normalized title+artist) collapse
// to the private copy. Results carry Source for a clear label.
func (s *Service) Search(instance, query string, limit int) ([]domain.Track, error) {
	plan, err := s.plan(instance)
	if err != nil {
		return nil, err
	}
	if err := s.Store.ChargeSearch(instance, plan); err != nil {
		return nil, err
	}
	central := s.Central.Search(query, 0)
	private := archive.Rank(s.Store.PrivateTracks(instance), query, 0)
	merged := append(private, central...)
	seen := map[string]bool{}
	var dedup []domain.Track
	for _, t := range merged {
		key := archive.Normalize(t.Title) + "|" + archive.Normalize(t.Artist)
		if seen[key] {
			continue
		}
		seen[key] = true
		dedup = append(dedup, t)
	}
	// re-rank merged set so ordering is by relevance, private first on ties
	ranked := archive.Rank(dedup, query, limit)
	s.Store.LogSearch(instance, archive.Normalize(query), len(ranked))
	return ranked, nil
}

// InlineSearch is the same search for Telegram inline mode: type the
// bot name in any chat, send the track without leaving the chat.
func (s *Service) InlineSearch(instance, query string) ([]domain.Track, error) {
	return s.Search(instance, query, 10)
}

type Delivery struct {
	Track       domain.Track
	Quality     domain.Quality
	FileID      string // cached Telegram file_id for this bot, if any
	NeedsUpload bool   // first delivery by this bot: upload, then cache
	ShareLink   string
	ShowAds     bool // free plan: mandatory platform ads
}

// Deliver reserves quota and resolves the track from either layer.
// A private track is only deliverable inside its owning instance.
func (s *Service) Deliver(instance string, userID int64, trackID string, want domain.Quality) (Delivery, error) {
	plan, err := s.plan(instance)
	if err != nil {
		return Delivery{}, err
	}
	t, ok := s.Store.GetPrivate(instance, trackID)
	if !ok {
		t, ok = s.Central.Get(trackID)
		if !ok {
			return Delivery{}, domain.ErrNotFound
		}
	}
	// Highest available quality within the plan cap. Empty quality
	// list or only above-cap qualities fail closed (no panic, no
	// above-plan delivery).
	q := domain.Quality(0)
	for _, cand := range t.Qualities {
		if cand <= plan.MaxQuality && (want == 0 || cand <= want) && cand > q {
			q = cand
		}
	}
	if q == 0 {
		return Delivery{}, domain.ErrNoQuality
	}
	if err := s.Store.ChargeDelivery(instance, plan); err != nil {
		return Delivery{}, err
	}
	fid, cached := s.Store.FileID(instance, trackID, q)
	if t.Source == domain.SourceCentral {
		s.Central.RecordPlay(trackID)
	}
	s.Store.AddHistory(instance, userID, trackID)
	return Delivery{
		Track: t, Quality: q, FileID: fid, NeedsUpload: !cached,
		ShareLink: s.shareLink(trackID),
		ShowAds:   plan.MandatoryAds,
	}, nil
}

// ConfirmUpload caches the file_id Telegram returned after upload.
func (s *Service) ConfirmUpload(instance, trackID string, q domain.Quality, fileID string) {
	s.Store.PutFileID(instance, trackID, q, fileID)
}

func (s *Service) AddPrivate(instance string, t domain.Track) (domain.Track, error) {
	plan, err := s.plan(instance)
	if err != nil {
		return domain.Track{}, err
	}
	return s.Store.AddPrivate(instance, plan, t)
}

func (s *Service) Chart(instance string, limit int) []domain.Track {
	out := s.Central.Chart(limit)
	priv := s.Store.PrivateTracks(instance)
	sort.Slice(priv, func(i, j int) bool { return priv[i].Plays > priv[j].Plays })
	return append(out, priv...)
}

func (s *Service) NewReleases(limit int) []domain.Track {
	if nr, ok := s.Central.(interface{ NewReleases(int) []domain.Track }); ok {
		return nr.NewReleases(limit)
	}
	return nil
}

// Similar: same artist first, then same genre, from both layers.
func (s *Service) Similar(instance, trackID string, limit int) []domain.Track {
	base, ok := s.Store.GetPrivate(instance, trackID)
	if !ok {
		base, ok = s.Central.Get(trackID)
		if !ok {
			return nil
		}
	}
	var out []domain.Track
	pool := append(s.Central.Search(base.Artist, 0), s.Store.PrivateTracks(instance)...)
	for _, t := range pool {
		if t.ID == trackID {
			continue
		}
		if archive.Normalize(t.Artist) == archive.Normalize(base.Artist) ||
			(base.Genre != "" && strings.EqualFold(t.Genre, base.Genre)) {
			out = append(out, t)
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// AlbumTracks returns the whole album (both layers) for album delivery.
func (s *Service) AlbumTracks(instance, album string) []domain.Track {
	var out []domain.Track
	for _, t := range append(s.Central.Search(album, 0), s.Store.PrivateTracks(instance)...) {
		if archive.Normalize(t.Album) == archive.Normalize(album) {
			out = append(out, t)
		}
	}
	return out
}

func (s *Service) shareLink(trackID string) string {
	if s.BotUsername == "" {
		return ""
	}
	return "https://t.me/share/url?url=" + url.QueryEscape("https://t.me/"+s.BotUsername+"?start=track_"+trackID)
}

// Track resolves one track visible to this instance: its own private
// copy first, then the central archive. Another instance's private
// track is invisible here.
func (s *Service) Track(instance, trackID string) (domain.Track, bool) {
	if t, ok := s.Store.GetPrivate(instance, trackID); ok {
		return t, true
	}
	return s.Central.Get(trackID)
}

// ShareLink is the public share URL for a track, or "" when this bot
// has no username configured (no link is fabricated).
func (s *Service) ShareLink(trackID string) string { return s.shareLink(trackID) }
