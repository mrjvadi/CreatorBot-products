// Package worldtest builds, for tests, a small customer account on a real
// nats-server and a real Postgres: the promo bot, a fake ممبر that it is
// paired with, and fake bots that pull plans from it.
package worldtest

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/nats-io/nats.go"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/memberlink/memberlinktest"
	"github.com/mrjvadi/products/kit/promoplan"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/promo/internal/fleet"
	"github.com/mrjvadi/products/promo/internal/linkapi"
	"github.com/mrjvadi/products/promo/internal/members"
	"github.com/mrjvadi/products/promo/internal/reports"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/testdb"
	"github.com/mrjvadi/products/promo/internal/texts"
)

const hexKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

// Quiet is a logger that says nothing.
func Quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// World is one account.
type World struct {
	T      *testing.T
	DB     testdb.DB
	URL    string
	Box    *secretbox.Box
	Store  *store.Store
	Links  *link.PGStore
	Self   link.Self
	Fleet  *fleet.Fleet
	Peers  *members.Members
	Member *FakeMember
	Now    func() time.Time
	// Switches is the owner's switches, as the plan reads them.
	Switches *features.Service
	Reports  *reports.Reports
}

// New starts the account: promo is serving promo.plan, and a fake ممبر is
// paired (promo is its consumer).
func New(t *testing.T) *World {
	t.Helper()
	db := testdb.New(t)
	box, err := secretbox.New(hexKey)
	if err != nil {
		t.Fatal(err)
	}
	w := &World{T: t, DB: db, URL: memberlinktest.NATS(t), Box: box, Now: time.Now}
	w.Store = openStore(t, db, "promo")
	w.Links = link.NewPGStore(w.Store.Pool(), box)
	w.Self = link.Self{Address: link.AddressOf("promo"), Product: "promo", Username: func() string { return "promo_bot" }}
	w.Fleet = fleet.New(w.Links, w.Store)
	w.Peers = members.New(link.NewClient(w.conn(), w.Self, w.Links, Quiet()), w.Links, func() time.Time { return w.Now() }, Quiet())

	srv := link.NewServer(w.conn(), w.Self, w.Links, Quiet())
	if w.Switches, err = features.New(texts.Features(), w.Store, Quiet()); err != nil {
		t.Fatal(err)
	}
	linkapi.Register(srv, w.Store, w.Switches, func() time.Time { return w.Now() })
	w.Reports = reports.New(w.Store.Pool(), func(context.Context) (map[string]string, error) { return nil, nil },
		func() time.Time { return w.Now() }, Quiet())
	linkapi.RegisterSeen(srv, w.Store, w.Reports, w.Switches, func() time.Time { return w.Now() })
	w.serve(srv)
	w.Member = w.pairMember()
	return w
}

func openStore(t *testing.T, db testdb.DB, inst string) *store.Store {
	t.Helper()
	s, err := store.Open(context.Background(), db.AppDSN, inst)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func (w *World) conn() *nats.Conn {
	w.T.Helper()
	c, err := nats.Connect(w.URL)
	if err != nil {
		w.T.Fatal(err)
	}
	w.T.Cleanup(c.Close)
	return c
}

// serve runs the server until the test ends and waits for it to be listening.
func (w *World) serve(srv *link.Server) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); _ = srv.Start(ctx) }()
	w.T.Cleanup(func() { cancel(); wg.Wait() })
	time.Sleep(200 * time.Millisecond) // the subscription is made inside Start
}

// Consumer is a fake bot that pulls plans.
type Consumer struct {
	Self   link.Self
	client *link.Client
}

// Plan asks promo.plan holding rev.
func (c *Consumer) Plan(ctx context.Context, p link.Self, rev int64) (linkv1.Plan, error) {
	var out linkv1.Plan
	err := c.client.Call(ctx, p.Address, linkv1.OpPromoPlan, linkv1.PlanRequest{Rev: rev}, &out)
	return out, err
}

// Saw tells promo, as this bot, who was shown which button.
func (c *Consumer) Saw(ctx context.Context, p link.Self, items ...promoplan.Seen) error {
	return c.client.Call(ctx, p.Address, promoplan.OpSeen, promoplan.SeenBody{Items: items}, nil)
}

// AddBot pairs a new fake bot with promo (promo is the provider).
func (w *World) AddBot(inst, product string) *Consumer {
	w.T.Helper()
	other := openStore(w.T, w.DB, inst)
	links := link.NewPGStore(other.Pool(), w.Box)
	self := link.Self{Address: link.AddressOf(inst), Product: product, Username: func() string { return inst + "_bot" }}
	ctx := context.Background()
	_, in, err := w.Links.Create(ctx, link.NewPair{Address: self.Address, Product: product, Username: self.Username()})
	if err != nil {
		w.T.Fatal(err)
	}
	if _, err := links.Put(ctx, link.NewPair{Address: w.Self.Address, Product: "promo", Username: "promo_bot"}, in); err != nil {
		w.T.Fatal(err)
	}
	if _, err := w.Links.Confirm(ctx, self.Address); err != nil {
		w.T.Fatal(err)
	}
	return &Consumer{Self: self, client: link.NewClient(w.conn(), self, links, Quiet(), link.WithCallTimeout(2*time.Second))}
}

// Stranger is a bot that was never paired, with a key of its own making.
func (w *World) Stranger() *Consumer {
	w.T.Helper()
	other := openStore(w.T, w.DB, "stranger")
	links := link.NewPGStore(other.Pool(), w.Box)
	self := link.Self{Address: link.AddressOf("stranger"), Product: "uploader", Username: func() string { return "evil_bot" }}
	_, in, err := w.Links.Create(context.Background(), link.NewPair{Address: link.AddressOf("someone_else"), Product: "x"})
	if err != nil {
		w.T.Fatal(err)
	}
	if _, err := links.Put(context.Background(), link.NewPair{Address: w.Self.Address, Product: "promo"}, in); err != nil {
		w.T.Fatal(err)
	}
	return &Consumer{Self: self, client: link.NewClient(w.conn(), self, links, Quiet(), link.WithCallTimeout(300*time.Millisecond))}
}

// FakeMember answers member.channels, member.invite and member.stats.
type FakeMember struct {
	Self link.Self

	mu       sync.Mutex
	channels []linkv1.Channel
	joins    map[string]int // link name -> joined today
	invites  map[string]int // link name -> times asked
	Down     bool           // stops answering stats and invites
	// stays is what member.stays answers; nil: an older ممبر without the op.
	stays []memberlink.Stay
}

// KeepStays makes the fake a ممبر that keeps who came and left.
func (m *FakeMember) KeepStays(rows ...memberlink.Stay) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stays = append([]memberlink.Stay{}, rows...)
}

func (m *FakeMember) feed(_ context.Context, _ link.Pair, body []byte) (any, error) {
	var b memberlink.StaysBody
	if err := linkv1.DecodeBody(body, &b); err != nil {
		return nil, link.Errorf("bad_request", "stays body")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stays == nil {
		return nil, link.Errorf("unknown_op", "no such op")
	}
	return memberlink.StaysResult{Rows: m.stays, Next: b.After}, nil
}

// SetChannels sets what the fake administers.
func (m *FakeMember) SetChannels(cs ...linkv1.Channel) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.channels = cs
}

// SetJoins sets how many joined through a link today.
func (m *FakeMember) SetJoins(name string, n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.joins[name] = n
}

// Asked is how many times the link name was requested.
func (m *FakeMember) Asked(name string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.invites[name]
}

// InviteCalls is how many invite requests came in, in all.
func (m *FakeMember) InviteCalls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, c := range m.invites {
		n += c
	}
	return n
}

func (w *World) pairMember() *FakeMember {
	t := w.T
	other := openStore(t, w.DB, "member")
	links := link.NewPGStore(other.Pool(), w.Box)
	m := &FakeMember{joins: map[string]int{}, invites: map[string]int{},
		Self: link.Self{Address: link.AddressOf("member"), Product: "member", Username: func() string { return "member_bot" }}}
	ctx := context.Background()
	_, in, err := links.Create(ctx, link.NewPair{Address: w.Self.Address, Product: "promo", Username: "promo_bot"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Links.Put(ctx, link.NewPair{Address: m.Self.Address, Product: "member", Username: "member_bot"}, in); err != nil {
		t.Fatal(err)
	}
	if _, err := links.Confirm(ctx, w.Self.Address); err != nil {
		t.Fatal(err)
	}
	srv := link.NewServer(w.conn(), m.Self, links, Quiet())
	srv.Handle(linkv1.OpMemberChannels, func(context.Context, link.Pair, []byte) (any, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		return linkv1.ChannelsResult{Channels: m.channels}, nil
	})
	srv.Handle(linkv1.OpMemberInvite, m.invite)
	srv.Handle(linkv1.OpMemberStats, m.stats)
	srv.Handle(memberlink.OpStays, m.feed)
	w.serve(srv)
	return m
}

func (m *FakeMember) invite(_ context.Context, _ link.Pair, body []byte) (any, error) {
	var b linkv1.InviteBody
	if err := linkv1.DecodeBody(body, &b); err != nil || b.Validate() != nil {
		return nil, link.Errorf("bad_request", "invite body")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Down {
		return nil, errors.New("down")
	}
	m.invites[b.Name]++
	return linkv1.InviteResult{URL: "https://t.me/+" + b.Name}, nil
}

func (m *FakeMember) stats(_ context.Context, _ link.Pair, body []byte) (any, error) {
	var b linkv1.StatsBody
	if err := linkv1.DecodeBody(body, &b); err != nil || b.Validate() != nil {
		return nil, link.Errorf("bad_request", "stats body")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Down {
		return nil, errors.New("down")
	}
	today := time.Now().UTC().Format(linkv1.DayFormat)
	var out linkv1.StatsResult
	for _, n := range b.Names {
		if j, ok := m.joins[n]; ok {
			out.Rows = append(out.Rows, linkv1.StatRow{Name: n, Day: today, Joined: j})
		}
	}
	return out, nil
}
