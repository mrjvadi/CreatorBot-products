package service

// Messages to a bot's users. This service keeps the queue and the counts; the
// bot, which holds the token, sends (kit/pbotcast).

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"

	"github.com/mrjvadi/products/kit/broadcast"
	"github.com/mrjvadi/products/kit/panelapi"

	"github.com/mrjvadi/platformbots/internal/store"
)

// The audiences of a message.
const (
	audienceStarted = "all"     // who has started the bot
	audienceHistory = "history" // also who is only known from older records
	audienceTest    = "test"    // the operator who writes it
)

var (
	errInvalid  = errors.New("invalid")
	errNotFound = errors.New("not found")
)

// recipients is who a post can still be tried for.
const recipients = `select user_id from users
	 where post.audience <> 'test' and blocked_at is null and (post.audience = 'history' or not from_history)
	 union all select post.created_by where post.audience = 'test'`

// messages is the broadcasts of one bot as the panel's routes see them: text
// with at most one link, tried on the operator before it goes to anyone.
type messages struct {
	feed  *broadcast.Feed
	store *store.Store
	audit func(ctx context.Context, action, detail string)
}

func (s *Service) newMessages(st *store.Store) *messages {
	audit := func(ctx context.Context, action, detail string) {
		s.audit(ctx, tenant{store: st}, action, detail)
	}
	return &messages{store: st, audit: audit, feed: broadcast.NewFeed(broadcast.FeedConfig{
		DB: st.Pool(), Segmented: true, Recipients: recipients, Invalid: errInvalid, NotFound: errNotFound,
		Audit: func(ctx context.Context, action string, id int64, _ string) {
			audit(ctx, action, "id="+strconv.FormatInt(id, 10))
		},
	})}
}

// Broadcasts lists, newest first.
func (m *messages) Broadcasts(ctx context.Context, limit int) ([]broadcast.Post, error) {
	return m.feed.Broadcasts(ctx, limit)
}

// Broadcast reads one.
func (m *messages) Broadcast(ctx context.Context, id int64) (broadcast.Post, error) {
	return m.feed.Broadcast(ctx, id)
}

// CancelBroadcast ends one for good.
func (m *messages) CancelBroadcast(ctx context.Context, id int64) error {
	return m.feed.CancelBroadcast(ctx, id)
}

// PauseBroadcast stops one where it is.
func (m *messages) PauseBroadcast(ctx context.Context, id int64) error {
	return m.feed.PauseBroadcast(ctx, id)
}

// ResumeBroadcast goes on after the last person taken.
func (m *messages) ResumeBroadcast(ctx context.Context, id int64) error {
	return m.feed.ResumeBroadcast(ctx, id)
}

// CreateBroadcast queues a message. A repeated request (same key) makes
// nothing new.
func (m *messages) CreateBroadcast(ctx context.Context, p broadcast.Post) (broadcast.Post, error) {
	if p.Audience == "" {
		p.Audience = audienceStarted
	}
	if why := refusal(p); why != "" {
		return broadcast.Post{}, fmt.Errorf("%s: %w", why, errInvalid)
	}
	if p.Audience == audienceTest {
		p.Key = "" // the same words may be tried again
	} else if old, done, err := m.made(ctx, p.Key); done || err != nil {
		return old, err
	} else if err := m.tried(ctx, p); err != nil {
		return broadcast.Post{}, err
	}
	out, err := m.feed.CreateBroadcast(ctx, p)
	if err == nil {
		m.audit(ctx, "broadcast.audience", "id="+strconv.FormatInt(out.ID, 10)+" "+out.Audience)
	}
	return out, err
}

// refusal is why a message is not one this version sends, or "".
func refusal(p broadcast.Post) string {
	plain := p.Kind == broadcast.KindText && !p.Pin && !p.ParseHTML && p.AutoDeleteAfter == 0
	msg := broadcast.Message{Text: p.Text, ButtonTitle: p.ButtonTitle, ButtonURL: p.ButtonURL}
	switch {
	case p.Audience != audienceStarted && p.Audience != audienceHistory && p.Audience != audienceTest:
		return "unknown audience"
	case !plain || msg.Check() != nil || len(p.Key) > 64:
		return "bad_message"
	}
	return ""
}

// made is the message an earlier request with this key created.
func (m *messages) made(ctx context.Context, key string) (broadcast.Post, bool, error) {
	if key == "" {
		return broadcast.Post{}, false, nil
	}
	old, err := m.feed.BroadcastByKey(ctx, key)
	if errors.Is(err, errNotFound) {
		return broadcast.Post{}, false, nil
	}
	return old, err == nil, err
}

// tried refuses a message whose test has not reached the operator.
func (m *messages) tried(ctx context.Context, p broadcast.Post) error {
	ok, err := m.store.Tested(ctx, p.CreatedBy, p.Text, p.ButtonTitle, p.ButtonURL)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("test_first: %w", errInvalid)
	}
	return nil
}

func (s *Service) broadcastRoutes(mux *http.ServeMux, t tenant) {
	broadcast.Panel{
		Store: t.messages, Invalid: errInvalid, NotFound: errNotFound,
		Allow:   func(_ http.ResponseWriter, r *http.Request) bool { return operator(r) != 0 },
		Actor:   operator,
		Enabled: func(ctx context.Context) bool { return t.features.Snapshot(ctx).On(pbotv1.KeyBroadcast) },
		Reply:   panelapi.Reply, Fail: panelapi.Fail, Decode: panelapi.Decode,
		Log: s.c.Log,
	}.Routes(mux)
}

// claim answers a bot's send loop.
func (s *Service) claim(ctx context.Context, bot string, req pbotv1.BroadcastClaim) (pbotv1.BroadcastClaimReply, bool) {
	t, ok := s.tenants[bot]
	if !ok || !s.authentic(ctx, bot, req.Caller) {
		return pbotv1.BroadcastClaimReply{}, false
	}
	reply, err := t.messages.work(ctx, req, func() (bool, error) {
		// Read, not cached: a switch turned off stops the next person.
		rows, err := t.store.Settings(ctx)
		return err == nil && t.features.Catalogue().Read(rows).On(pbotv1.KeyBroadcast), err
	})
	if err != nil {
		s.c.Log.Warn("broadcast work", "bot", bot, "op", req.Op, "err", err)
		return pbotv1.BroadcastClaimReply{}, false
	}
	return reply, true
}

func (m *messages) work(ctx context.Context, req pbotv1.BroadcastClaim, on func() (bool, error)) (pbotv1.BroadcastClaimReply, error) {
	var out pbotv1.BroadcastClaimReply
	q := m.feed.Queue()
	if req.Op == pbotv1.OpRecover {
		n, err := q.Recover(ctx, req.ID)
		out.Recovered = n
		return out, err
	}
	if enabled, err := on(); err != nil || !enabled {
		return out, err
	}
	switch req.Op {
	case pbotv1.OpRunning:
		b, found, err := q.Running(ctx)
		if err != nil || !found {
			return out, err
		}
		p, err := m.feed.Broadcast(ctx, b.ID)
		if err != nil {
			return out, err
		}
		return pbotv1.BroadcastClaimReply{Found: true, ID: b.ID, WaitUntil: b.WaitUntil,
			Text: p.Text, ButtonTitle: p.ButtonTitle, ButtonURL: p.ButtonURL}, nil
	case pbotv1.OpClaim:
		user, found, err := q.Claim(ctx, req.ID)
		out.User, out.Found = user, found
		return out, err
	}
	return out, errRefused
}

// settle takes a bot's report.
func (s *Service) settle(ctx context.Context, bot string, req pbotv1.BroadcastSettle) (pbotv1.BroadcastSettleReply, bool) {
	t, ok := s.tenants[bot]
	if !ok || !s.authentic(ctx, bot, req.Caller) {
		return pbotv1.BroadcastSettleReply{}, false
	}
	if err := t.messages.report(ctx, req); err != nil {
		s.c.Log.Warn("broadcast report", "bot", bot, "op", req.Op, "err", err)
		return pbotv1.BroadcastSettleReply{}, false
	}
	return pbotv1.BroadcastSettleReply{}, true
}

func (m *messages) report(ctx context.Context, req pbotv1.BroadcastSettle) error {
	q := m.feed.Queue()
	switch req.Op {
	case pbotv1.OpSettle:
		state := broadcast.State(req.State)
		switch state {
		case broadcast.Blocked:
			if err := m.store.Blocked(ctx, req.User); err != nil {
				return err
			}
		case broadcast.Sent, broadcast.Failed, broadcast.Unknown:
		default:
			return errRefused
		}
		return q.Settle(ctx, req.ID, req.User, state)
	case pbotv1.OpRelease:
		return q.Release(ctx, req.ID, req.User, req.Until)
	case pbotv1.OpFinish:
		return q.Finish(ctx, req.ID)
	case pbotv1.OpHalt:
		return q.Halt(ctx, req.ID, req.Reason)
	case pbotv1.OpFail:
		return q.Fail(ctx, req.ID, req.Reason)
	}
	return errRefused
}
