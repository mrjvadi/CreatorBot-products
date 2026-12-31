package publish

import (
	"context"
	"strconv"
	"time"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

// The shared campaign link (LAW-ADS-LINK-01): a chat_join_request through it
// is decided by ads, which alone holds the click intents and the consumed
// attributions. This agent only validates the request's shape, asks, and
// executes approve/decline. Everything else — no decider, a failed or
// invalid decision, a pending answer, a malformed or forged-looking request
// — leaves the request pending: not approved, not declined, not paid.

const (
	// decideTimeout bounds one decision ask.
	decideTimeout = 5 * time.Second
	// joinSeenCap bounds the replay memory; over it, old entries go first.
	joinSeenCap = 50_000
)

// Decider asks ads what to do with one join request; nil leaves every
// request pending (fail closed until ads serves the subject).
type Decider func(ctx context.Context, req memberv1.JoinDecideRequest) (memberv1.JoinDecision, error)

// OnChatJoinRequest handles one chat_join_request update.
func (a *Agent) OnChatJoinRequest(r tg.ChatJoinRequest) {
	req, ok := a.joinDecideRequest(r)
	if !ok {
		return // not a campaign-shaped request: leave it untouched
	}
	key := strconv.FormatInt(req.ChatID, 10) + "|" + strconv.FormatInt(req.UserID, 10) + "|" +
		req.LinkURL + "|" + strconv.FormatInt(req.RequestedAt.Unix(), 10)
	a.mu.Lock()
	if a.joinSeen == nil {
		a.joinSeen = map[string]struct{}{}
	}
	if _, seen := a.joinSeen[key]; seen {
		a.mu.Unlock()
		return // a replayed update never decides or approves twice
	}
	a.mu.Unlock()

	if a.decide == nil {
		a.log.Info("join request left pending: no decider", "bot", a.id, "chat", req.ChatID)
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), decideTimeout)
	dec, err := a.decide(ctx, req)
	cancel()
	if err != nil {
		a.log.Warn("join request left pending: decision failed", "bot", a.id, "chat", req.ChatID, "err", err)
		return
	}
	if err := dec.Validate(); err != nil {
		a.log.Warn("join request left pending: invalid decision", "bot", a.id, "chat", req.ChatID, "err", err)
		return
	}

	acted := true
	switch dec.Action {
	case memberv1.JoinApprove:
		acted = a.actOnJoinRequest(req, dec, a.tg.ApproveChatJoinRequest)
	case memberv1.JoinDecline:
		acted = a.actOnJoinRequest(req, dec, a.tg.DeclineChatJoinRequest)
	default: // pending: for the advertiser, earns nothing
		a.log.Info("join request left pending", "bot", a.id, "chat", req.ChatID, "reason", dec.Reason)
	}
	if !acted {
		// Telegram refused the approve/decline (the bot lost its rights,
		// say): the request is not remembered, so a redelivered update
		// asks ads again — its recorded decision replays — and retries,
		// instead of a counted join nobody was let in for.
		return
	}
	a.mu.Lock()
	if len(a.joinSeen) >= joinSeenCap {
		clear(a.joinSeen)
	}
	a.joinSeen[key] = struct{}{}
	a.mu.Unlock()
}

func (a *Agent) actOnJoinRequest(req memberv1.JoinDecideRequest, dec memberv1.JoinDecision,
	fn func(ctx context.Context, chatID, userID int64) error) bool {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	err := a.call(ctx, func(c context.Context) error { return fn(c, req.ChatID, req.UserID) })
	if err != nil {
		a.log.Warn("acting on a join request failed", "bot", a.id, "chat", req.ChatID,
			"action", string(dec.Action), "campaign", dec.CampaignID, "err", err)
		return false
	}
	a.log.Info("join request decided", "bot", a.id, "chat", req.ChatID,
		"action", string(dec.Action), "campaign", dec.CampaignID, "reason", dec.Reason)
	return true
}

// joinDecideRequest copies a Telegram request into the contract, refusing
// shapes no campaign link can produce: a bot asking, no invite link, a link
// that does not create join requests, a primary link, a link with an expiry
// or a member limit, or a date in the future.
func (a *Agent) joinDecideRequest(r tg.ChatJoinRequest) (memberv1.JoinDecideRequest, bool) {
	if r.Chat.ID == 0 || r.From.ID == 0 || r.From.IsBot || r.InviteLink == nil {
		return memberv1.JoinDecideRequest{}, false
	}
	l := r.InviteLink
	if !l.CreatesJoinRequest || l.IsPrimary || l.ExpireDate != 0 || l.MemberLimit != 0 {
		return memberv1.JoinDecideRequest{}, false
	}
	at := a.now().UTC()
	if r.Date > 0 {
		at = time.Unix(r.Date, 0).UTC()
		if at.After(a.now().Add(time.Minute)) {
			return memberv1.JoinDecideRequest{}, false // dated in the future: forged
		}
	}
	req := memberv1.JoinDecideRequest{
		Bot: a.id, ChatID: r.Chat.ID, UserID: r.From.ID, UserChatID: r.UserChatID,
		LinkURL: l.InviteLink, LinkName: l.Name, CreatesJoinRequest: true,
		RequestedAt: at,
	}
	return req, req.Validate() == nil
}
