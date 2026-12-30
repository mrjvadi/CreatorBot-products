package announce

import (
	"context"
	"errors"
	"unicode/utf8"

	"github.com/mrjvadi/products/kit/broadcast"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Starting a broadcast and moving one.

// check refuses a text or a button a customer could not get. A copy or a
// forward has no text of its own.
func check(p broadcast.Post) error {
	m := broadcast.Message{Text: p.Text, ButtonTitle: p.ButtonTitle, ButtonURL: p.ButtonURL}
	if p.Kind == broadcast.KindCopy || p.Kind == broadcast.KindForward {
		m.Text = "-"
	}
	if utf8.RuneCountInString(p.ButtonTitle) > broadcast.MaxButton {
		return broadcast.ErrInvalid
	}
	return m.Check()
}

// Preview sends a text message to one chat, the asking admin's.
func (s *Service) Preview(ctx context.Context, chat int64, p broadcast.Post) error {
	if !s.on(ctx) {
		return ErrOff
	}
	p.Kind, p.Pin, p.ID = broadcast.KindText, false, 0
	if err := check(p); err != nil {
		return err
	}
	t := s.send
	t.Record, t.Limited = nil, nil
	deliver, err := t.Open(ctx, p)
	if err != nil {
		return err
	}
	return deliver(ctx, chat)
}

// ready refuses a send that cannot happen now.
func (s *Service) ready(ctx context.Context, audience string) (int, error) {
	busy, err := s.st.BroadcastBusy(ctx)
	if err != nil {
		return 0, err
	}
	if busy {
		return 0, broadcast.ErrBusy
	}
	n, err := s.st.CountAudience(ctx, audience)
	if err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, broadcast.ErrNobody
	}
	return n, nil
}

// Start begins sending a text to an audience. created is false when the same
// key had already started it.
func (s *Service) Start(ctx context.Context, p broadcast.Post) (broadcast.Post, bool, error) {
	var none broadcast.Post
	if !s.on(ctx) {
		return none, false, ErrOff
	}
	p.Kind, p.Status = broadcast.KindText, broadcast.PostQueued
	if !store.KnownAudience(p.Audience) || p.Key == "" || p.CreatedBy == 0 || check(p) != nil {
		return none, false, broadcast.ErrInvalid
	}
	if old, err := s.feed.BroadcastByKey(ctx, p.Key); !errors.Is(err, broadcast.ErrNotFound) {
		return old, false, err
	}
	n, err := s.ready(ctx, p.Audience)
	if err != nil {
		return none, false, err
	}
	p.Total = n
	out, err := s.feed.CreateBroadcast(ctx, p)
	if err != nil {
		// the same request, a moment ago
		if old, again := s.feed.BroadcastByKey(ctx, p.Key); again == nil {
			return old, false, nil
		}
		return none, false, err
	}
	s.runner.Wake()
	return out, true, nil
}

// Draft opens a copy or forward that waits for the admin's message in the bot.
func (s *Service) Draft(ctx context.Context, p broadcast.Post) (broadcast.Post, error) {
	if !s.on(ctx) {
		return broadcast.Post{}, ErrOff
	}
	p.Status, p.Text, p.Key = broadcast.PostAwaiting, "", ""
	if (p.Kind != broadcast.KindCopy && p.Kind != broadcast.KindForward) || !store.KnownAudience(p.Audience) || check(p) != nil {
		return broadcast.Post{}, broadcast.ErrInvalid
	}
	return s.feed.CreateBroadcast(ctx, p)
}

// Confirm sends a draft that has its message.
func (s *Service) Confirm(ctx context.Context, id int64) (broadcast.Post, error) {
	if !s.on(ctx) {
		return broadcast.Post{}, ErrOff
	}
	p, err := s.feed.Broadcast(ctx, id)
	if err != nil {
		return broadcast.Post{}, err
	}
	if p.Status != broadcast.PostReady {
		return broadcast.Post{}, broadcast.ErrState
	}
	if _, err := s.ready(ctx, p.Audience); err != nil {
		return broadcast.Post{}, err
	}
	out, err := s.feed.ConfirmBroadcast(ctx, id)
	if errors.Is(err, broadcast.ErrNotFound) {
		return out, broadcast.ErrState
	}
	if err == nil {
		s.runner.Wake()
	}
	return out, err
}

// move changes an existing broadcast: ErrNotFound when there is none,
// ErrState when it cannot do that now.
func (s *Service) move(ctx context.Context, id int64, change func(context.Context, int64) error) (broadcast.Post, error) {
	if _, err := s.feed.Broadcast(ctx, id); err != nil {
		return broadcast.Post{}, err
	}
	if err := change(ctx, id); errors.Is(err, broadcast.ErrNotFound) {
		return broadcast.Post{}, broadcast.ErrState
	} else if err != nil {
		return broadcast.Post{}, err
	}
	return s.feed.Broadcast(ctx, id)
}

// Pause stops sending until Resume.
func (s *Service) Pause(ctx context.Context, id int64) (broadcast.Post, error) {
	return s.move(ctx, id, s.feed.PauseBroadcast)
}

// Resume goes on where Pause stopped.
func (s *Service) Resume(ctx context.Context, id int64) (broadcast.Post, error) {
	if !s.on(ctx) {
		return broadcast.Post{}, ErrOff
	}
	p, err := s.move(ctx, id, func(ctx context.Context, id int64) error {
		busy, err := s.st.BroadcastBusy(ctx)
		if err != nil {
			return err
		}
		if p, err := s.feed.Broadcast(ctx, id); err == nil && p.Status == broadcast.PostPaused && busy {
			return broadcast.ErrBusy
		}
		return s.feed.ResumeBroadcast(ctx, id)
	})
	if err == nil {
		s.runner.Wake()
	}
	return p, err
}

// Cancel ends it for good.
func (s *Service) Cancel(ctx context.Context, id int64) (broadcast.Post, error) {
	return s.move(ctx, id, s.feed.CancelBroadcast)
}

// DeleteMessages deletes every message the broadcast sent, stopping it first.
func (s *Service) DeleteMessages(ctx context.Context, id int64) (broadcast.Post, error) {
	return s.move(ctx, id, func(ctx context.Context, id int64) error {
		_, err := s.feed.RequestBroadcastDelete(ctx, id)
		return err
	})
}
