package sponsor

import (
	"context"
	"crypto/ed25519"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	sponsorv1 "github.com/mrjvadi/platform-contracts/sponsor/v1"
)

var now = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// fakeAds is the other end: it answers with whatever it is told to, signed
// with whatever key it is given.
type fakeAds struct {
	mu       sync.Mutex
	key      ed25519.PrivateKey
	slots    sponsorv1.Slots
	err      error
	unsigned bool
	calls    int
	lastReq  sponsorv1.SlotsRequest
}

func (f *fakeAds) Slots(_ context.Context, req sponsorv1.SlotsRequest) (sponsorv1.SlotsReply, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.lastReq = req
	if f.err != nil {
		return sponsorv1.SlotsReply{}, f.err
	}
	if f.unsigned {
		return sponsorv1.SlotsReply{Slots: f.slots}, nil
	}
	return sponsorv1.Sign(f.key, f.slots)
}

func rig(t *testing.T) (*Client, *fakeAds, *time.Time) {
	t.Helper()
	pub, priv, _ := ed25519.GenerateKey(nil)
	clock := now
	ads := &fakeAds{key: priv, slots: sponsorv1.Slots{
		Instance:  "inst_1",
		ExpiresAt: now.Add(10 * time.Minute),
		Slots:     []sponsorv1.Slot{{ChatID: -9, JoinURL: "https://t.me/+x", Title: "Sponsor"}},
	}}
	c, err := New(ads, pub, "inst_1", "uploader", func() time.Time { return clock },
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return c, ads, &clock
}

func TestAVerifiedAnswerIsServed(t *testing.T) {
	c, _, _ := rig(t)
	if got := c.ChatIDs(); len(got) != 0 {
		t.Fatal("nothing before the first refresh")
	}
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := c.ChatIDs(); len(got) != 1 || got[0] != -9 {
		t.Fatalf("chat ids = %v", got)
	}
	if s, ok := c.Lookup(-9); !ok || s.Title != "Sponsor" {
		t.Fatalf("lookup = %+v %v", s, ok)
	}
	if h := c.Health(); !h.OK {
		t.Fatalf("health = %+v", h)
	}
}

func TestAForgedAnswerCannotEvenClearTheSlots(t *testing.T) {
	// An attacker on the bus who cannot forge the signature must also not be
	// able to blank the slots by sending garbage.
	c, ads, _ := rig(t)
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}

	_, attacker, _ := ed25519.GenerateKey(nil)
	ads.key = attacker
	ads.slots.Slots = nil // "no sponsored chats", says the attacker
	if err := c.Refresh(context.Background()); err == nil {
		t.Fatal("a forged answer must be refused")
	}
	if got := c.ChatIDs(); len(got) != 1 {
		t.Fatalf("the forged answer changed what is served: %v", got)
	}
	if h := c.Health(); h.OK {
		t.Fatal("health must say the refresh is failing")
	}
}

func TestAnUnsignedAnswerIsRefused(t *testing.T) {
	c, ads, _ := rig(t)
	ads.unsigned = true
	if err := c.Refresh(context.Background()); err == nil {
		t.Fatal("unsigned must be refused")
	}
	if len(c.ChatIDs()) != 0 {
		t.Fatal("nothing served")
	}
}

func TestTheLastGoodAnswerOutlivesAnOutageUntilItExpires(t *testing.T) {
	// Open, not closed: an ads outage must not take every free bot down. But
	// not forever — past the answer's own expiry, nothing is shown.
	c, ads, clock := rig(t)
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	ads.err = errors.New("nobody is serving svc.v1.sponsor.slots")

	*clock = now.Add(5 * time.Minute)
	_ = c.Refresh(context.Background())
	if len(c.ChatIDs()) != 1 {
		t.Fatal("during an outage the last good answer is served")
	}
	if h := c.Health(); h.OK || h.LastOK.IsZero() {
		t.Fatalf("health must report the outage and when it last worked: %+v", h)
	}

	*clock = now.Add(11 * time.Minute)
	if len(c.ChatIDs()) != 0 {
		t.Fatal("past expiry, nothing is shown rather than something stale")
	}
	if h := c.Health(); h.OK {
		t.Fatal("health must say the answer expired")
	}
}

func TestNoKeyMeansNoTrustAndSaysSo(t *testing.T) {
	// A product not given the platform key must not fall back to trusting
	// unsigned answers. It shows nothing, and its health says why.
	_, priv, _ := ed25519.GenerateKey(nil)
	ads := &fakeAds{key: priv, slots: sponsorv1.Slots{
		Instance: "inst_1", ExpiresAt: now.Add(time.Hour),
		Slots: []sponsorv1.Slot{{ChatID: -9, JoinURL: "https://t.me/x", Title: "x"}},
	}}
	c, err := New(ads, nil, "inst_1", "uploader", func() time.Time { return now }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Refresh(context.Background()); err == nil {
		t.Fatal("must be refused")
	}
	if len(c.ChatIDs()) != 0 {
		t.Fatal("nothing served")
	}
	if h := c.Health(); h.OK || h.Message == "" {
		t.Fatalf("health must say the key is missing: %+v", h)
	}
}

func TestAPaidPlanLooksLikeNoSlotsAndIsHealthy(t *testing.T) {
	c, ads, _ := rig(t)
	ads.slots.Slots = nil
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(c.ChatIDs()) != 0 {
		t.Fatal("no slots")
	}
	if h := c.Health(); !h.OK {
		t.Fatalf("no slots is a healthy answer, not a fault: %+v", h)
	}
}

func TestRunKeepsGoingPastFailures(t *testing.T) {
	c, ads, _ := rig(t)
	ads.err = errors.New("down")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	c.Run(ctx, 30*time.Millisecond)
	if ads.calls < 3 {
		t.Fatalf("the loop stopped after failures: %d calls", ads.calls)
	}
}

func TestTheRentersOfferTravelsWithEveryRequest(t *testing.T) {
	// The ads service keeps no state about what each instance offers; the
	// figure is repeated every time, so a change takes effect on the next
	// refresh and a restart loses nothing.
	c, ads, _ := rig(t)
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ads.lastReq.OfferedSlots != 0 {
		t.Fatalf("by default nothing is for sale, got %d", ads.lastReq.OfferedSlots)
	}
	if err := c.SetOffered(3); err != nil {
		t.Fatal(err)
	}
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ads.lastReq.OfferedSlots != 3 {
		t.Fatalf("the request carried %d", ads.lastReq.OfferedSlots)
	}
	if err := c.SetOffered(99); err == nil {
		t.Fatal("more than a keyboard can carry must be refused")
	}
}

func TestSoldSlotsAreListedForTheAdminPanelOnly(t *testing.T) {
	c, ads, _ := rig(t)
	ads.slots.Slots = append(ads.slots.Slots,
		sponsorv1.Slot{ChatID: -2, JoinURL: "https://t.me/+r", Title: "Renter's", Sold: true})
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	// The gate gets both, undifferentiated.
	if got := c.ChatIDs(); len(got) != 2 {
		t.Fatalf("chat ids = %v", got)
	}
	// The admin panel gets the earning ones.
	if sold := c.Sold(); len(sold) != 1 || sold[0].ChatID != -2 {
		t.Fatalf("sold = %+v", sold)
	}
}

func TestThePlatformsSeatsAreAlwaysThereAndAFreeBotKeepsTheMainSponsor(t *testing.T) {
	c, ads, clock := rig(t)

	// A paid bot with nothing granted and no signed answer yet: the platform
	// has no seat, whatever the environment says.
	c.SetPlatform(2, false)
	if seats := c.Platform(); len(seats) != 0 {
		t.Fatalf("paid, nothing granted: %+v", seats)
	}

	// Before anything is placed, a free bot with one seat shows a reserved
	// main-sponsor seat: the row exists for the renter to see and not remove.
	c.SetPlatform(0, true)
	seats := c.Platform()
	if len(seats) != 1 || !seats[0].Main || !seats[0].Reserved || seats[0].Offered {
		t.Fatalf("free, nothing placed: %+v", seats)
	}

	// Two owned seats on a free bot: the ads service has placed one sponsor.
	c.SetPlatform(2, true)
	ads.slots.PlatformSlots = 2
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	seats = c.Platform()
	if len(seats) != 2 || seats[0].ChatID != -9 || seats[0].Reserved || !seats[0].Main || !seats[1].Reserved {
		t.Fatalf("free, one placed: %+v", seats)
	}

	// The ads service says the operator raised it to three and marks the
	// main sponsor; the renter granted one seat of their own, which is
	// sold: that slot lands on the renter's seat, not on the platform's.
	ads.slots.PlatformSlots = 3
	ads.slots.Slots = []sponsorv1.Slot{
		{ChatID: -2, JoinURL: "https://t.me/+r", Title: "Renter's", Sold: true},
		{ChatID: -8, JoinURL: "https://t.me/+p", Title: "Placement"},
		{ChatID: -9, JoinURL: "https://t.me/+m", Title: "Main", Main: true},
	}
	if err := c.SetOffered(1); err != nil {
		t.Fatal(err)
	}
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	seats = c.Platform()
	if len(seats) != 4 || seats[0].ChatID != -9 || !seats[0].Main || seats[1].ChatID != -8 || !seats[2].Reserved || seats[2].Offered ||
		!seats[3].Offered || seats[3].ChatID != -2 {
		t.Fatalf("operator raised to three + one granted: %+v", seats)
	}

	// When the answer expires the owned count falls back to the environment's
	// and the seats are reserved again rather than gone.
	*clock = now.Add(time.Hour)
	seats = c.Platform()
	if len(seats) != 3 || !seats[0].Reserved || !seats[1].Reserved || !seats[2].Offered || !seats[2].Reserved {
		t.Fatalf("after expiry: %+v", seats)
	}
}

func TestOnAPaidBotTheRenterGrantsTheSeats(t *testing.T) {
	c, ads, _ := rig(t)
	c.SetPlatform(0, false)
	if err := c.SetOffered(2); err != nil {
		t.Fatal(err)
	}
	ads.slots.Slots = []sponsorv1.Slot{{ChatID: -2, JoinURL: "https://t.me/+r", Title: "Renter's", Sold: true}}
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	seats := c.Platform()
	if len(seats) != 2 || !seats[0].Offered || seats[0].ChatID != -2 || seats[0].Main || !seats[1].Offered || !seats[1].Reserved {
		t.Fatalf("granted seats: %+v", seats)
	}
	// Taking the grant away takes the seats away; the renter decides.
	if err := c.SetOffered(0); err != nil {
		t.Fatal(err)
	}
	if seats := c.Platform(); len(seats) != 0 {
		t.Fatalf("after revoking: %+v", seats)
	}
}

// A bot rented a moment ago starts before creator has it on record: the first
// refresh fails. It must try again in seconds, not after a full interval.
func TestAFailedFirstRefreshIsRetriedLongBeforeTheNextInterval(t *testing.T) {
	c, ads, _ := rig(t)
	c.retryBase = 10 * time.Millisecond
	ads.err = errors.New("creator does not know this bot")
	go func() {
		time.Sleep(60 * time.Millisecond)
		ads.mu.Lock()
		ads.err = nil
		ads.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	c.Run(ctx, time.Hour) // the regular interval would never come in this test
	if c.Health().LastOK.IsZero() {
		t.Fatalf("still no answer after the retries: %+v", c.Health())
	}
}

func TestAForgedAnswerCannotSetThePassFlag(t *testing.T) {
	// The flag waives a lock; a forger must not be able to grant it.
	c, ads, _ := rig(t)
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, attacker, _ := ed25519.GenerateKey(nil)
	ads.key = attacker
	forged := append([]sponsorv1.Slot(nil), ads.slots.Slots...) // a copy: the client holds the original's backing array
	forged[0].PassIfUnverifiable = true
	ads.slots.Slots = forged
	if err := c.Refresh(context.Background()); err == nil {
		t.Fatal("a forged answer must be refused")
	}
	if s, ok := c.Lookup(forged[0].ChatID); !ok || s.PassIfUnverifiable {
		t.Fatalf("the forged flag took effect: %+v", s)
	}
}

func TestAViewSlotIsABannerNeverAChatToJoin(t *testing.T) {
	c, ads, _ := rig(t)
	ads.slots.Slots = append(ads.slots.Slots, sponsorv1.Slot{Kind: sponsorv1.KindView, CampaignID: 7, Text: "hi",
		Entities: []sponsorv1.MessageEntity{{Type: "bold", Offset: 0, Length: 2}},
		Buttons:  [][]sponsorv1.Button{{{Text: "go", URL: "https://t.me/x"}}}})
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := c.ChatIDs(); len(got) != 1 || got[0] != -9 {
		t.Fatalf("a banner must not be required as a chat: %v", got)
	}
	views := c.Views()
	if len(views) != 1 || views[0].CampaignID != 7 || views[0].Buttons[0][0].URL != "https://t.me/x" || views[0].Entities[0].Type != "bold" {
		t.Fatalf("views = %+v", views)
	}
}

func TestASignedZeroTakesAFreeBotsSeatsAway(t *testing.T) {
	c, ads, clock := rig(t)
	c.SetPlatform(1, true)
	ads.slots.PlatformSlots, ads.slots.Slots = 0, []sponsorv1.Slot{}
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	if seats := c.Platform(); len(seats) != 0 {
		t.Fatalf("signed zero: %+v", seats)
	}
	// With no valid answer the starting value is back.
	*clock = now.Add(time.Hour)
	if seats := c.Platform(); len(seats) != 1 || !seats[0].Reserved {
		t.Fatalf("after expiry: %+v", seats)
	}
}

func TestASignedSeatOnAPaidBotIsShown(t *testing.T) {
	c, ads, clock := rig(t)
	c.SetPlatform(0, false)
	ads.slots.PlatformSlots = 1
	ads.slots.Slots = []sponsorv1.Slot{{ChatID: -9, JoinURL: "https://t.me/+m", Title: "Main", Main: true}}
	if err := c.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	seats := c.Platform()
	if len(seats) != 1 || seats[0].ChatID != -9 || seats[0].Offered || !seats[0].Main {
		t.Fatalf("signed one: %+v", seats)
	}
	*clock = now.Add(time.Hour)
	if seats := c.Platform(); len(seats) != 0 {
		t.Fatalf("after expiry a paid bot has none: %+v", seats)
	}
}
