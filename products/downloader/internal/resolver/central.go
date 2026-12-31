package resolver

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/mrjvadi/products/downloader/internal/bus"
	"github.com/mrjvadi/products/downloader/internal/domain"
	"github.com/mrjvadi/products/downloader/internal/wiring"
)

// ErrLegalNotApproved: no real resolver may be connected until the
// owner explicitly accepts the Instagram/copyright legal risk.
var ErrLegalNotApproved = errors.New("resolver: legal risk not approved by owner (fail-closed)")
var ErrNotConnected = errors.New("resolver: central resolver not connected (fail-closed)")

// Disabled is the default production resolver until legal approval +
// a real central resolver exist. It never fabricates media.
type Disabled struct{}

func (Disabled) Resolve(_ context.Context, _ Request) (domain.Media, error) {
	return domain.Media{}, ErrNotConnected
}

// Central is the NATS contract to the central resolver service.
// Identity is the per-instance credential; the request instance must
// match it. No user URL is fetched here, only source+shortcode.
type Central struct {
	Bus           bus.Bus
	Credential    wiring.Credential
	Key           []byte // per-instance key, never a shared global secret
	LegalApproved bool   // owner decision; false = fail-closed
	Now           func() time.Time
}

func (c Central) Resolve(ctx context.Context, req Request) (domain.Media, error) {
	if !c.LegalApproved {
		return domain.Media{}, ErrLegalNotApproved
	}
	if c.Bus == nil || req.InstanceID != c.Credential.InstanceID || req.Shortcode == "" {
		return domain.Media{}, ErrNotConnected
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	env, err := wiring.NewEnvelope(c.Credential, c.Key, "resolve.request",
		"resolve:"+req.IdempotencyKey, req, now())
	if err != nil {
		return domain.Media{}, ErrNotConnected
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return domain.Media{}, err
	}
	resp, err := c.Bus.Request(ctx, env.Subject, raw)
	if err != nil {
		return domain.Media{}, ErrTransient
	}
	var media domain.Media
	if err := json.Unmarshal(resp, &media); err != nil || media.Shortcode != req.Shortcode {
		return domain.Media{}, ErrTransient
	}
	return media, nil
}
