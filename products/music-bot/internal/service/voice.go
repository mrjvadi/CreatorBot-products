package service

import (
	"github.com/mrjvadi/products/music-bot/internal/domain"
	"github.com/mrjvadi/products/music-bot/internal/voice"
)

// Voice wiring: set at deployment. Transcriber = central TinyASR fa service over NATS (svc.v1.stt.transcribe); never in the customer container (GPL-3.0 binding). Not connected until baseprog auth/quota P0s close.
// Recognizer stays DisabledRecognizer until the owner picks a
// fingerprint provider/budget (AudD, ACRCloud, or own-archive).
type VoiceDeps struct {
	Transcriber voice.Transcriber
	Recognizer  voice.Recognizer
}

type VoiceResult struct {
	Heard   string // transcript shown to the user so they can correct it
	Lang    string
	Results []domain.Track
}

// SearchBySpokenVoice: voice -> speech-to-text -> normal text search
// across central + private archive (title/artist/lyrics).
func (s *Service) SearchBySpokenVoice(instance string, clip voice.Clip) (VoiceResult, error) {
	if s.Voice.Transcriber == nil {
		return VoiceResult{}, voice.ErrNotUnderstood
	}
	text, lang, err := s.Voice.Transcriber.Transcribe(clip)
	if err != nil {
		return VoiceResult{}, err
	}
	results, err := s.Search(instance, text, 10)
	if err != nil {
		return VoiceResult{}, err
	}
	return VoiceResult{Heard: text, Lang: lang, Results: results}, nil
}

// SearchByAudio: fingerprint recognition of the song/humming, then
// map candidates back into our catalogs. Off until owner decision.
func (s *Service) SearchByAudio(instance string, clip voice.Clip) (VoiceResult, error) {
	rec := s.Voice.Recognizer
	if rec == nil {
		rec = voice.DisabledRecognizer{}
	}
	matches, err := rec.Recognize(clip)
	if err != nil {
		return VoiceResult{}, err
	}
	var out []domain.Track
	seen := map[string]bool{}
	for _, m := range matches {
		found, err := s.Search(instance, m.Title+" "+m.Artist, 3)
		if err != nil {
			return VoiceResult{}, err
		}
		for _, t := range found {
			if !seen[t.ID] {
				seen[t.ID] = true
				out = append(out, t)
			}
		}
	}
	return VoiceResult{Results: out}, nil
}
