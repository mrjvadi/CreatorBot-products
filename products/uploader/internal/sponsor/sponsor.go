// Package sponsor keeps the instance's sponsored slots current.
//
// It asks the ads service on a timer, verifies each answer against the
// platform's key, and hands the gate the chats to require. Between answers it
// serves the last good one; past that answer's expiry with nothing new, it
// serves none.
//
// # Fail open, but say so
//
// When the ads service is unreachable, this package could refuse every
// delivery (fail closed) or show no sponsored chats (fail open). Closed means
// an ads outage takes every free bot on the platform down with it — an outage
// cascade that turns one service's problem into every renter's. Open means the
// platform quietly earns nothing while nobody notices. Neither is acceptable
// on its own, so: open, and Health reports it, so that "nobody notices" is not
// how it goes.
package sponsor

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	sponsorv1 "github.com/mrjvadi/platform-contracts/sponsor/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"

	"github.com/mrjvadi/products/uploader/internal/viewad"
)

// Slot is one chat to require, with what the button needs.
type Slot = sponsorv1.Slot

// Source is where answers come from. It is an interface so the client can be
// tested against a fake that signs with a test key.
type Source interface {
	Slots(ctx context.Context, req sponsorv1.SlotsRequest) (sponsorv1.SlotsReply, error)
}

// NATSSource asks over the bus.
type NATSSource struct{ Conn *natsx.Conn }

// Slots sends the request.
func (n NATSSource) Slots(ctx context.Context, req sponsorv1.SlotsRequest) (sponsorv1.SlotsReply, error) {
	return natsx.Request[sponsorv1.SlotsRequest, sponsorv1.SlotsReply](ctx, n.Conn, sponsorv1.SubjSlots, req)
}

// Client holds the current answer.
type Client struct {
	source   Source
	key      ed25519.PublicKey
	instance string
	product  string
	now      func() time.Time
	log      *slog.Logger

	mu      sync.RWMutex
	current sponsorv1.Slots // zero when nothing valid is held
	lastErr error
	lastOK  time.Time
	offered int

	// The platform's seats on this instance (SetPlatform).
	platform int
	free     bool

	// retryBase is the first wait after a failed refresh (see Run).
	retryBase time.Duration
}

// SettingOffered is the settings key the renter's choice is stored under.
const SettingOffered = "ads.offered_slots"

// New builds a client. A nil key is allowed and means every answer will be
// refused — the product then shows no sponsored chats and its health says the
// key is missing. That is deliberate: a product that was not given the key
// must not fall back to trusting unsigned answers.
func New(source Source, key ed25519.PublicKey, instance, product string, now func() time.Time, log *slog.Logger) (*Client, error) {
	if source == nil {
		return nil, fmt.Errorf("sponsor: a source is required")
	}
	if instance == "" || product == "" {
		return nil, fmt.Errorf("sponsor: instance and product are required")
	}
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	return &Client{source: source, key: key, instance: instance, product: product, now: now, log: log}, nil
}

// SetOffered records how many of the renter's slots are for sale. It takes
// effect on the next refresh: the number travels with every request, so the
// ads service always has the current figure and keeps no state about it.
//
// The renter sets this from their admin panel. What they earn from it, and
// which campaign fills it, is between the ads service and the renter's wallet
// — this bot only says "I have room for N" (UP-01).
func (c *Client) SetOffered(n int) error {
	if n < 0 || n > sponsorv1.MaxOfferedSlots {
		return fmt.Errorf("sponsor: offered slots must be between 0 and %d", sponsorv1.MaxOfferedSlots)
	}
	c.mu.Lock()
	c.offered = n
	c.mu.Unlock()
	return nil
}

// Offered reports the current figure.
func (c *Client) Offered() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.offered
}

// Refresh asks once and replaces the held answer if the new one verifies.
//
// A bad answer — unsigned, forged, for another instance, expired — leaves the
// current one in place. An attacker who can put messages on the bus can
// therefore not even *clear* the slots by sending garbage; the worst they can
// do is nothing.
func (c *Client) Refresh(ctx context.Context) error {
	reply, err := c.source.Slots(ctx, sponsorv1.SlotsRequest{
		Instance: c.instance, Product: c.product, OfferedSlots: c.Offered(),
	})
	if err == nil {
		_, err = sponsorv1.Verify(c.key, reply, c.instance, c.now())
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.lastErr = err
		return fmt.Errorf("sponsor: refresh: %w", err)
	}
	c.current = reply.Slots
	c.lastErr = nil
	c.lastOK = c.now()
	return nil
}

// Run refreshes on an interval until ctx ends. Failures are logged and the
// loop continues; a single failed refresh is not a reason to stop trying.
//
// A refresh that fails is retried soon (5s, doubling, never later than the
// regular interval) instead of waiting out a whole interval: a rented bot
// starts a few seconds before creator has its instance on record, so the very
// first answer is "creator does not know this bot" and, without the quick
// retry, the bot would run without its sponsor seats for five minutes.
func (c *Client) Run(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = 5 * time.Minute
	}
	base := c.retryBase
	if base <= 0 {
		base = 5 * time.Second
	}
	if base > every {
		base = every
	}
	wait := every
	for {
		if err := c.Refresh(ctx); err != nil {
			c.log.Warn("sponsored slots not refreshed", "err", err)
			if wait >= every || wait == 0 {
				wait = base
			} else if wait *= 2; wait > every {
				wait = every
			}
		} else {
			wait = every
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// Current returns the slots to show right now: the last verified answer, if
// it has not expired, else none.
func (c *Client) Current() []Slot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.current.Instance == "" || !c.now().Before(c.current.ExpiresAt) {
		return nil
	}
	var out []Slot
	for _, s := range c.current.Slots {
		if s.Kind != sponsorv1.KindView {
			out = append(out, s)
		}
	}
	return out
}

// Views are the banner ads to show before a delivery. A view slot is not a
// chat to join, so it never appears in Current, ChatIDs or Platform.
func (c *Client) Views() []viewad.Ad {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.current.Instance == "" || !c.now().Before(c.current.ExpiresAt) {
		return nil
	}
	var out []viewad.Ad
	for _, s := range c.current.Slots {
		if s.Kind == sponsorv1.KindView {
			out = append(out, toViewAd(s))
		}
	}
	return out
}

func toViewAd(s Slot) viewad.Ad {
	ad := viewad.Ad{CampaignID: s.CampaignID, Text: s.Text, PhotoURL: s.PhotoURL}
	for _, e := range s.Entities {
		ad.Entities = append(ad.Entities, viewad.Entity{Type: e.Type, Offset: e.Offset, Length: e.Length, URL: e.URL})
	}
	for _, row := range s.Buttons {
		var r []viewad.Button
		for _, b := range row {
			r = append(r, viewad.Button{Text: b.Text, URL: b.URL})
		}
		ad.Buttons = append(ad.Buttons, r)
	}
	return ad
}

// ChatIDs is Current as the gate wants it.
func (c *Client) ChatIDs() []int64 {
	slots := c.Current()
	out := make([]int64, 0, len(slots))
	for _, s := range slots {
		out = append(out, s.ChatID)
	}
	return out
}

// Sold lists the renter's slots that are currently filled and earning, for
// the admin panel. Users never see this distinction.
func (c *Client) Sold() []Slot {
	var out []Slot
	for _, s := range c.Current() {
		if s.Sold {
			out = append(out, s)
		}
	}
	return out
}

// Lookup finds the slot for a chat, so the bot can build its button.
func (c *Client) Lookup(chatID int64) (Slot, bool) {
	for _, s := range c.Current() {
		if s.ChatID == chatID {
			return s, true
		}
	}
	return Slot{}, false
}

// Health reports whether the sponsored slots are being kept current.
//
// Degraded, not down: the bot serves users either way. But an operator reading
// the health endpoint sees at once that the platform is not earning from this
// instance, and why.
type Health struct {
	OK      bool
	Message string
	LastOK  time.Time
}

// Health is for the health endpoint.
func (c *Client) Health() Health {
	c.mu.RLock()
	defer c.mu.RUnlock()
	switch {
	case len(c.key) == 0:
		return Health{Message: "no platform key: sponsored answers cannot be verified and are not shown"}
	case c.lastErr != nil && c.lastOK.IsZero():
		return Health{Message: "no sponsored answer has ever verified: " + c.lastErr.Error()}
	case c.lastErr != nil:
		return Health{Message: "serving the last good answer; refresh failing: " + c.lastErr.Error(), LastOK: c.lastOK}
	case c.current.Instance != "" && !c.now().Before(c.current.ExpiresAt):
		return Health{Message: "last answer expired and none has replaced it; showing no sponsored chats", LastOK: c.lastOK}
	default:
		return Health{OK: true, LastOK: c.lastOK}
	}
}

// ErrNoKey is what a refresh reports when there is nothing to verify with.
var ErrNoKey = errors.New("sponsor: no platform key")

// ── the platform's seats ───────────────────────────────────────────────────

// PlatformSlot is one membership button the platform may use on this bot.
//
// Two kinds, one list. The platform owns some seats (the first being the main
// sponsor), which the renter cannot touch: how many is the platform's signed
// answer, and until there is one a free bot keeps at least one. On any bot
// the renter may additionally grant seats of their own (Offered): the renter
// decides how many in the bot's settings, the platform fills them, and the
// income is the renter's.
//
// A seat the platform has not placed a sponsor in yet is still a seat
// (Reserved): the row stays, so the code editor shows what is committed,
// not what happens to be filled today.
type PlatformSlot struct {
	Slot
	Main     bool
	Reserved bool
	Offered  bool
}

// SetPlatform records what the instance was started with: how many seats
// creator owns and whether the plan is free. It is only the starting value,
// used while no signed answer is held.
func (c *Client) SetPlatform(slots int, free bool) {
	switch {
	case !free:
		slots = 0
	case slots < 1:
		slots = 1
	}
	c.mu.Lock()
	c.platform, c.free = slots, free
	c.mu.Unlock()
}

// Platform lists the seats: the platform's own first, then the renter's
// granted ones. Placed sponsors fill them in order — the main
// sponsor first, then the platform's placements, then the renter's sold
// slots — and the rest are reserved.
//
// The platform's count is the ads service's last answer while it is valid,
// zero included and on a paid bot too (an operator may change it at any
// time), and the starting value otherwise.
func (c *Client) Platform() []PlatformSlot {
	c.mu.RLock()
	owned, offered := c.platform, c.offered
	if c.current.Instance != "" && c.now().Before(c.current.ExpiresAt) {
		owned = c.current.PlatformSlots
	}
	c.mu.RUnlock()
	if owned+offered == 0 {
		return nil
	}
	current := c.Current()
	var main, placed, sold []Slot
	for _, s := range current {
		switch {
		case s.Main:
			main = append(main, s)
		case s.Sold:
			sold = append(sold, s)
		default:
			placed = append(placed, s)
		}
	}
	out := make([]PlatformSlot, 0, owned+offered)
	fill := func(n int, offeredSeat bool, from *[]Slot) {
		for i := 0; i < n; i++ {
			ps := PlatformSlot{Offered: offeredSeat, Main: !offeredSeat && i == 0}
			if len(*from) > 0 {
				ps.Slot = (*from)[0]
				ps.Main = ps.Main || ps.Slot.Main
				*from = (*from)[1:]
			} else {
				ps.Reserved = true
			}
			out = append(out, ps)
		}
	}
	ownedPool := append(main, placed...)
	fill(owned, false, &ownedPool)
	// The renter's seats take the renter's sold slots; anything the platform
	// placed beyond its own seats is a placement on a granted seat too.
	offeredPool := append(sold, ownedPool...)
	fill(offered, true, &offeredPool)
	return out
}

// PlatformCount is how many seats there are, for a heading.
func (c *Client) PlatformCount() int { return len(c.Platform()) }

// Free reports whether the plan is free.
func (c *Client) Free() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.free
}
