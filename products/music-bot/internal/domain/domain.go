// Package domain holds the music bot's core types.
//
// Two archive layers exist by the owner's decision (2026-12-30):
//   - the central archive, owned by the platform, shared by every
//     customer bot so no customer has to build a full archive;
//   - a private archive per customer instance, where the bot owner
//     adds their own tracks, especially ones the central archive lacks.
//
// Private tracks are isolated by instance_id and never leak into the
// central archive or another customer's bot.
package domain

import "errors"

type Source string

const (
	SourceCentral Source = "central"
	SourcePrivate Source = "private"
)

type Status string

const (
	StatusPending   Status = "pending_review" // central: not published yet
	StatusApproved  Status = "approved"
	StatusWithdrawn Status = "withdrawn" // takedown: hidden everywhere at once
)

// Provenance is the central-archive source/license record. A central
// track without complete provenance must never be published.
type Provenance struct {
	Source     string // where the track came from
	License    string // license/permission basis
	ReviewedBy string // who reviewed before publication
	SampleOnly bool   // fake seed data, not for real sale
}

func (p Provenance) Complete() bool {
	return p.Source != "" && p.License != "" && p.ReviewedBy != ""
}

type Quality int

const (
	Quality128 Quality = 128
	Quality320 Quality = 320
)

// Track is one song. Central tracks have empty InstanceID; private
// tracks carry the owning instance.
type Track struct {
	ID          string
	Title       string
	Artist      string
	Album       string
	Genre       string
	Year        int
	DurationSec int
	Source      Source
	InstanceID  string // private only
	Status      Status
	Qualities   []Quality
	Plays       int64
	Lyrics      string
	AddedAt     int64      // unix seconds, for "new releases"
	Provenance  Provenance // central tracks only
}

func (t Track) HasQuality(q Quality) bool {
	for _, x := range t.Qualities {
		if x == q {
			return true
		}
	}
	return false
}

// Plan is read from botpay/the platform registry, never trusted from
// the customer bot itself. Revenue is monthly subscription only, plus
// the free plan with mandatory platform ads. No escrow/commission.
type Plan struct {
	Name            string
	SearchPerDay    int
	DeliverPerDay   int
	MaxQuality      Quality
	PrivateTrackCap int
	MandatoryAds    bool
	PriceTONMonth   float64
}

var (
	PlanFree = Plan{Name: "free", SearchPerDay: 200, DeliverPerDay: 100,
		MaxQuality: Quality128, PrivateTrackCap: 50, MandatoryAds: true, PriceTONMonth: 0}
	PlanPro = Plan{Name: "pro", SearchPerDay: 5000, DeliverPerDay: 3000,
		MaxQuality: Quality320, PrivateTrackCap: 1000, PriceTONMonth: 1}
	PlanBusiness = Plan{Name: "business", SearchPerDay: 25000, DeliverPerDay: 15000,
		MaxQuality: Quality320, PrivateTrackCap: 10000, PriceTONMonth: 3}
)

var (
	ErrNotFound       = errors.New("track not found")
	ErrQuotaExceeded  = errors.New("daily quota exceeded")
	ErrPlanUnknown    = errors.New("plan unknown") // fail-closed
	ErrPrivateCapFull = errors.New("private archive cap reached")
	ErrForbidden      = errors.New("forbidden")
	ErrNoQuality      = errors.New("no quality within plan")
)
