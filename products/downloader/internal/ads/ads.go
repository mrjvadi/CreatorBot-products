// Package ads is the call-site interface to the platform ads /
// force-join network. The free bot carries mandatory platform ads (the
// owner cannot disable them and free users are never shown a "mandatory
// ads" label); paid bots approve ads themselves in Telegram and earn from
// them. Counting, escrow-delay and anti-fraud live in the ads service —
// this product only asks "may this free user proceed?" and fails closed
// when the answer is unknown.
package ads

import (
	"context"
	"errors"
)

// Gate decides whether a free-tier user may proceed (force-join satisfied).
type Gate interface {
	// Check returns allowed=false plus join targets when membership is
	// missing. An error means "unknown" and must block (fail-closed).
	Check(ctx context.Context, instanceID string, userID int64) (allowed bool, joinURLs []string, err error)
}

// ErrUnavailable marks an ads-service outage.
var ErrUnavailable = errors.New("ads gate unavailable")

// Mock is a configurable fake for tests/local runs.
type Mock struct {
	Allowed  bool
	JoinURLs []string
	Err      error
}

// Check implements Gate.
func (m *Mock) Check(_ context.Context, _ string, _ int64) (bool, []string, error) {
	return m.Allowed, m.JoinURLs, m.Err
}
