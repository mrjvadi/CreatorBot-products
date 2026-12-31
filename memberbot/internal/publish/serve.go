package publish

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	publisherv1 "github.com/mrjvadi/platform-contracts/publisher/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

// Responder registers a queue handler; *natsx.Conn satisfies it.
type Responder interface {
	QueueRespond(subject, queue string, h natsx.Handler) error
}

func reply[Req, Res any](log *slog.Logger, name string, fn func(context.Context, Req) (Res, error)) natsx.Handler {
	return func(ctx context.Context, body []byte) (any, error) {
		req, err := natsx.Decode[Req](body)
		if err != nil {
			log.Warn("request refused", "request", name, "reason", "malformed")
			return errorsv1.Fail[Res](errorsv1.New(errorsv1.CodeInvalidArgument, "malformed request")), nil //nolint:nilerr // the refusal is the reply
		}
		res, err := fn(ctx, req)
		if err != nil {
			var we *errorsv1.Error
			if !errors.As(err, &we) {
				log.Error("request failed", "request", name, "err", err)
				we = errorsv1.New(errorsv1.CodeInternal, "internal error")
			}
			return errorsv1.Fail[Res](we), nil
		}
		return errorsv1.Ok(res), nil
	}
}

// Serve registers post, unpost and ask for this bot's own id, in the
// member-workers queue. Call it only on the replica that polls: the channel
// list and open asks live there.
func (a *Agent) Serve(r Responder, log *slog.Logger) error {
	routes := map[string]natsx.Handler{
		publisherv1.PostSubject(publisherv1.BotMember, a.id):   reply(log, "post", a.Post),
		publisherv1.UnpostSubject(publisherv1.BotMember, a.id): reply(log, "unpost", a.Unpost),
		publisherv1.AskSubject(publisherv1.BotMember, a.id):    reply(log, "ask", a.Ask),
	}
	for subject, h := range routes {
		if err := r.QueueRespond(subject, memberv1.SubjQueue, h); err != nil {
			return err
		}
	}
	return nil
}

// Hub is every bot of the pool, for the requests that name a chat, not a bot:
// invite links.
type Hub struct {
	mu     sync.Mutex
	agents []*Agent
	served map[string]bool // bot ids whose subjects are registered

	linkMu sync.Mutex // one link at a time, so a repeat finds the first
}

// Add joins an agent to the hub.
func (h *Hub) Add(a *Agent) {
	h.mu.Lock()
	h.agents = append(h.agents, a)
	h.mu.Unlock()
}

// Remove takes an agent out: it makes no more links and answers no requests.
func (h *Hub) Remove(a *Agent) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.agents = slices.DeleteFunc(slices.Clone(h.agents), func(other *Agent) bool { return other == a })
}

func (h *Hub) agent(id string) (*Agent, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, a := range h.agents {
		if a.id == id {
			return a, nil
		}
	}
	return nil, errorsv1.New(errorsv1.CodeUnavailable, "that bot is not in the pool")
}

// ServeAgent is Agent.Serve for a pool whose bots come and go: a bot id's
// subjects are registered once, and whichever agent of that id is in the hub
// answers. A transport subscription is never made twice for one id.
func (h *Hub) ServeAgent(r Responder, a *Agent, log *slog.Logger) error {
	id := a.id
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.served[id] {
		return nil
	}
	routes := map[string]natsx.Handler{
		publisherv1.PostSubject(publisherv1.BotMember, id): reply(log, "post", func(ctx context.Context, req publisherv1.PostRequest) (publisherv1.PostReply, error) {
			live, err := h.agent(id)
			if err != nil {
				return publisherv1.PostReply{}, err
			}
			return live.Post(ctx, req)
		}),
		publisherv1.UnpostSubject(publisherv1.BotMember, id): reply(log, "unpost", func(ctx context.Context, req publisherv1.UnpostRequest) (publisherv1.UnpostReply, error) {
			live, err := h.agent(id)
			if err != nil {
				return publisherv1.UnpostReply{}, err
			}
			return live.Unpost(ctx, req)
		}),
		publisherv1.AskSubject(publisherv1.BotMember, id): reply(log, "ask", func(ctx context.Context, req publisherv1.AskRequest) (publisherv1.AskReply, error) {
			live, err := h.agent(id)
			if err != nil {
				return publisherv1.AskReply{}, err
			}
			return live.Ask(ctx, req)
		}),
	}
	for subject, handler := range routes {
		if err := r.QueueRespond(subject, memberv1.SubjQueue, handler); err != nil {
			return err
		}
	}
	if h.served == nil {
		h.served = map[string]bool{}
	}
	h.served[id] = true
	return nil
}

func (h *Hub) covering(ctx context.Context, chat int64) []*Agent {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []*Agent
	for _, a := range h.agents {
		if a.covers(ctx, chat) {
			out = append(out, a)
		}
	}
	return out
}

var errNoCover = errorsv1.New(errorsv1.CodeFailedPrecondition, "no pool bot is an administrator with the invite right in that chat")

// CreateLink makes a named, expiring invite link with a bot that may.
func (h *Hub) CreateLink(ctx context.Context, req memberv1.LinkCreateRequest) (memberv1.LinkReply, error) {
	if err := req.Validate(); err != nil {
		return memberv1.LinkReply{}, errorsv1.New(errorsv1.CodeInvalidArgument, err.Error())
	}
	as := h.covering(ctx, req.ChatID)
	if len(as) == 0 {
		return memberv1.LinkReply{}, errNoCover
	}
	h.linkMu.Lock()
	defer h.linkMu.Unlock()
	key := linkKey(req)
	for _, a := range as {
		if url, ok := a.linkMade(key); ok {
			return memberv1.LinkReply{URL: url, Bot: a.name()}, nil
		}
	}
	a := as[0]
	var l tg.ChatInviteLink
	err := a.call(ctx, func(c context.Context) (e error) {
		l, e = a.tg.CreateChatInviteLink(c, req.ChatID, tg.InviteLinkOpts{Name: req.Name, ExpireAt: req.ExpiresAt, CreatesJoinRequest: req.CreatesJoinRequest})
		return e
	})
	if err != nil {
		a.log.Warn("creating an invite link failed", "bot", a.id, "chat", req.ChatID, "err", err)
		if linkLimit(err) {
			return memberv1.LinkReply{}, errorsv1.New(errorsv1.CodeResourceExhausted, "the chat has too many invite links").
				WithReason(memberv1.ReasonLinkLimit)
		}
		return memberv1.LinkReply{}, mapTG(err)
	}
	a.keepLink(key, l.InviteLink, req.ExpiresAt)
	return memberv1.LinkReply{URL: l.InviteLink, Bot: a.name()}, nil
}

// linkLimit reports a refusal that reads like a cap on invite links. Telegram
// documents neither the cap nor its error text, so this goes by the words such
// errors use; a 429 is a rate limit and handled as one.
func linkLimit(err error) bool {
	var api *tg.APIError
	if !errors.As(err, &api) || api.Code == 429 {
		return false
	}
	d := strings.ToLower(strings.ReplaceAll(api.Description, "_", " "))
	return strings.Contains(d, "too much") || strings.Contains(d, "too many") || strings.Contains(d, "limit")
}

// RevokeLink revokes with whichever covering bot made the link: Telegram lets
// only the creator revoke, so each is tried until one succeeds.
func (h *Hub) RevokeLink(ctx context.Context, req memberv1.LinkRevokeRequest) (memberv1.LinkReply, error) {
	if err := req.Validate(); err != nil {
		return memberv1.LinkReply{}, errorsv1.New(errorsv1.CodeInvalidArgument, err.Error())
	}
	as := h.covering(ctx, req.ChatID)
	if len(as) == 0 {
		return memberv1.LinkReply{}, errNoCover
	}
	var last error
	for _, a := range as {
		err := a.call(ctx, func(c context.Context) error {
			_, e := a.tg.RevokeChatInviteLink(c, req.ChatID, req.URL)
			return e
		})
		if err == nil {
			for _, other := range as {
				other.forgetLink(req.URL)
			}
			return memberv1.LinkReply{URL: req.URL}, nil
		}
		last = err
	}
	return memberv1.LinkReply{}, mapTG(last)
}

// Serve registers the two link subjects.
func (h *Hub) Serve(r Responder, log *slog.Logger) error {
	if err := r.QueueRespond(memberv1.SubjLinkCreate, memberv1.SubjQueue, reply(log, "link.create", h.CreateLink)); err != nil {
		return err
	}
	return r.QueueRespond(memberv1.SubjLinkRevoke, memberv1.SubjQueue, reply(log, "link.revoke", h.RevokeLink))
}
