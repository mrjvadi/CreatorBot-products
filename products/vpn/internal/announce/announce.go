// Package announce is the shop's message to many customers: the audiences, the
// preview an admin gets first, and kit/broadcast's Feed that sends it.
package announce

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/mrjvadi/products/kit/broadcast"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const (
	listLimit  = 30
	sweepEvery = 5 * time.Second
)

// ErrOff is what sending answers while the owner has broadcasts switched off.
var ErrOff = errors.New("announce: broadcasts are switched off")

// Store is what announcing needs; *store.Store implements it.
type Store interface {
	Broadcasts() *broadcast.Feed
	CountAudience(ctx context.Context, name string) (int, error)
	BroadcastBusy(ctx context.Context) (bool, error)
	MarkBotBlocked(ctx context.Context, id int64) error
}

// Options is what New needs; Store and Telegram.Client are required.
type Options struct {
	Store Store
	// Telegram is the clients a post is sent with; its Record, Limited, Sleep
	// and Log are set here.
	Telegram broadcast.Telegram
	// Delete removes a sent message; nil means nothing is deleted later.
	Delete func(ctx context.Context, chat, message int64) error
	Now    func() time.Time
	Sleep  func(context.Context, time.Duration)
	Log    *slog.Logger
	// Enabled is the owner's switch; nil means always on. Off keeps a running
	// broadcast where it is.
	Enabled func(context.Context) bool
}

// Service announces for one instance.
type Service struct {
	st     Store
	feed   *broadcast.Feed
	send   broadcast.Telegram
	runner *broadcast.Runner
	sweep  broadcast.Sweeper
	on     func(context.Context) bool
}

// New wires the feed and the sender.
func New(o Options) (*Service, error) {
	if o.Store == nil || o.Telegram.Client == nil {
		return nil, errors.New("announce: a store and a Telegram client are required")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Enabled == nil {
		o.Enabled = func(context.Context) bool { return true }
	}
	s := &Service{st: o.Store, feed: o.Store.Broadcasts(), on: o.Enabled}
	s.send = s.sender(o)
	if o.Delete != nil {
		s.sweep = broadcast.Sweeper{Store: s.feed, Delete: o.Delete, Sleep: o.Sleep, Log: o.Log}
	}
	r, err := broadcast.NewRunner(broadcast.Options{Queue: s.feed.Queue(), Open: s.open, Blocked: o.Store.MarkBotBlocked,
		Now: o.Now, Sleep: o.Sleep, Log: o.Log, Enabled: o.Enabled})
	if err != nil {
		return nil, err
	}
	s.runner = r
	return s, nil
}

func (s *Service) sender(o Options) broadcast.Telegram {
	t := o.Telegram
	t.Sleep, t.Log = o.Sleep, o.Log
	t.Record = func(ctx context.Context, p broadcast.Post, chat, message int64) {
		if err := s.feed.RecordBroadcastMessage(ctx, p.ID, chat, message, p.AutoDeleteAfter); err != nil && o.Log != nil {
			o.Log.Warn("broadcast message not recorded", "id", p.ID, "err", err)
		}
	}
	t.Limited = func(ctx context.Context, id int64, _, wait time.Duration) {
		_ = s.feed.LimitBroadcast(ctx, id, o.Now().Add(wait))
	}
	return t
}

func (s *Service) open(ctx context.Context, b broadcast.Broadcast) (broadcast.Delivery, error) {
	p, err := s.feed.Broadcast(ctx, b.ID)
	if err != nil {
		return nil, err
	}
	return s.send.Open(ctx, p)
}

// Run sends, and deletes what is due, until ctx ends; a broadcast interrupted
// by a restart goes on.
func (s *Service) Run(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		t := time.NewTicker(sweepEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				s.Sweep(ctx)
			}
		}
	}()
	s.runner.Run(ctx)
	<-done
}

// Drive sends what is running now and returns; Run does it on its own.
func (s *Service) Drive(ctx context.Context) error { return s.runner.Drive(ctx) }

// Sweep deletes the sent messages whose time has come; Run does it on its own.
func (s *Service) Sweep(ctx context.Context) {
	if s.sweep.Delete != nil {
		s.sweep.Sweep(ctx)
	}
}

// Audiences is how many people each audience holds now.
func (s *Service) Audiences(ctx context.Context) (map[string]int, error) {
	out := map[string]int{}
	for _, name := range store.Audiences() {
		n, err := s.st.CountAudience(ctx, name)
		if err != nil {
			return nil, err
		}
		out[name] = n
	}
	return out, nil
}

// List is the latest broadcasts, newest first.
func (s *Service) List(ctx context.Context) ([]broadcast.Post, error) {
	return s.feed.Broadcasts(ctx, listLimit)
}
