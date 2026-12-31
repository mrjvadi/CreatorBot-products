// Package resolver defines the link-resolver interface.
//
// The real resolver (account/proxy pool + adapter chain) is a central
// platform service reached over NATS subject "dl.resolve"; it never runs
// inside a customer bot container and never sees customer credentials.
// This v1 ships ONLY the interface and a deterministic mock: no real
// download, no scraping, no bypassing any platform limit happens here.
// Wiring a real resolver is a separate, explicitly approved step and must
// respect the legal limits documented in the README.
package resolver

import (
	"context"
	"errors"
	"fmt"

	"github.com/mrjvadi/products/downloader/internal/domain"
)

// Error kinds the UI maps to clear messages. Only ErrTransient is retried.
var (
	ErrPrivate     = errors.New("private content")
	ErrNotFound    = errors.New("not found")
	ErrRateLimited = errors.New("resolver rate limited")
	ErrTransient   = errors.New("transient resolver error")
)

// Request is one resolve ask. InstanceID is mandatory: the central service
// enforces the per-instance daily cap itself, not the customer bot.
type Request struct {
	InstanceID     string
	Source         string
	Shortcode      string
	Tier           domain.Tier
	IdempotencyKey string
}

// Resolver resolves a shortcode to media metadata + a CDN URL.
// Implementations must honour ctx cancellation and must not fetch
// user-supplied URLs.
type Resolver interface {
	Resolve(ctx context.Context, req Request) (domain.Media, error)
}

// Mock is a deterministic fake resolver for local runs and tests. It does
// no network I/O. Shortcodes with special prefixes simulate failures:
// "PRIVATE…" → ErrPrivate, "GONE…" → ErrNotFound, "FLAKY…" → transient
// once per shortcode, then success.
type Mock struct {
	// Failures, when set, overrides behaviour per shortcode.
	Failures map[string]error
	seen     map[string]int
}

// NewMock returns a ready mock.
func NewMock() *Mock { return &Mock{seen: map[string]int{}} }

// Resolve implements Resolver without any network access.
func (m *Mock) Resolve(_ context.Context, req Request) (domain.Media, error) {
	if req.InstanceID == "" || req.Shortcode == "" {
		return domain.Media{}, fmt.Errorf("%w: missing instance/shortcode", ErrTransient)
	}
	if err, ok := m.Failures[req.Shortcode]; ok {
		return domain.Media{}, err
	}
	switch {
	case hasPrefix(req.Shortcode, "PRIVATE"):
		return domain.Media{}, ErrPrivate
	case hasPrefix(req.Shortcode, "GONE"):
		return domain.Media{}, ErrNotFound
	case hasPrefix(req.Shortcode, "FLAKY"):
		m.seen[req.Shortcode]++
		if m.seen[req.Shortcode] == 1 {
			return domain.Media{}, ErrTransient
		}
	}
	kind := domain.MediaVideo
	if hasPrefix(req.Shortcode, "PHOTO") {
		kind = domain.MediaPhoto
	}
	return domain.Media{
		Source:    req.Source,
		Shortcode: req.Shortcode,
		Kind:      kind,
		// Reserved example domain: proves no real CDN is contacted.
		CDNURL:    "https://cdn.example.invalid/" + req.Shortcode + ".mp4",
		Owner:     "demo.owner",
		Caption:   "Demo media (mock resolver, no real download)",
		SizeBytes: 8 << 20,
		Width:     720, Height: 1280, DurationS: 30,
	}, nil
}

func hasPrefix(s, p string) bool { return len(s) >= len(p) && s[:len(p)] == p }
