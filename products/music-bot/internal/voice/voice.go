// Package voice handles search-by-voice, two separate paths:
//
//  1. Spoken voice (song name / singing the lyrics): speech-to-text
//     (central TinyASR fa, over NATS) then the normal text search.
//     Implemented here behind the Transcriber interface with a mock.
//  2. The song itself / humming: audio fingerprinting. Humming is
//     the hardest case and accuracy is lower — classic fingerprinting
//     matches a specific recording, not a hummed melody. This path
//     is a ready-to-connect Recognizer interface, off by default
//     (fail-closed) until the owner picks AudD / ACRCloud / an
//     open-source fingerprinter over our own central archive.
//
// Voice audio is processed for the search only and not stored.
package voice

import "errors"

var (
	ErrTooLong       = errors.New("voice too long")
	ErrNotUnderstood = errors.New("could not understand voice")
	ErrRecognizerOff = errors.New("audio recognition not enabled")
)

const MaxVoiceSeconds = 30

type Clip struct {
	Bytes       []byte // fake in tests; OGG/Opus from Telegram in prod
	DurationSec int
	LangHint    string // fa|en|""
}

// Transcriber is the central TinyASR fa service in production, reached
// over NATS with per-instance identity/quota; the model never runs in
// the customer bot container. Until baseprog auth/quota P0s close this
// stays unconnected for sale (mock only locally).
type Transcriber interface {
	Transcribe(clip Clip) (text string, lang string, err error)
}

// MockTranscriber returns a canned transcript for local runs/tests.
type MockTranscriber struct{ Text, Lang string }

func (m MockTranscriber) Transcribe(clip Clip) (string, string, error) {
	if clip.DurationSec > MaxVoiceSeconds {
		return "", "", ErrTooLong
	}
	if m.Text == "" {
		return "", "", ErrNotUnderstood
	}
	lang := m.Lang
	if lang == "" {
		lang = "fa"
	}
	return m.Text, lang, nil
}

// Match is one fingerprint recognition candidate.
type Match struct {
	Title      string
	Artist     string
	Confidence float64 // 0..1; humming matches are inherently lower
}

// Recognizer is AudD / ACRCloud / own-archive fingerprinting.
type Recognizer interface {
	Recognize(clip Clip) ([]Match, error)
}

// DisabledRecognizer is the default until the owner decides the
// provider and budget. Fail-closed with a clear user message.
type DisabledRecognizer struct{}

func (DisabledRecognizer) Recognize(Clip) ([]Match, error) {
	return nil, ErrRecognizerOff
}

// MockRecognizer is for tests of the wiring only.
type MockRecognizer struct{ Matches []Match }

func (m MockRecognizer) Recognize(clip Clip) ([]Match, error) {
	if clip.DurationSec > MaxVoiceSeconds {
		return nil, ErrTooLong
	}
	return m.Matches, nil
}
