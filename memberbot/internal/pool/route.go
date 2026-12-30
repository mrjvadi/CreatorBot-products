package pool

import (
	"context"
	"sort"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"

	"github.com/mrjvadi/memberbot/internal/checker"
)

// maxAttempts bounds how many bots one check may try.
const maxAttempts = 3

// route orders the bots that may answer for a chat: those known to be
// administrators first, then those that do not know yet (Telegram will tell
// them), each group least loaded first. A rejected bot, and a bot known not to
// be an administrator, are never asked.
func (p *Pool) route(chat int64) []*Bot {
	now := p.now()
	var known, unknown []*Bot
	for _, b := range p.Bots() {
		if b.health() == rejected || !b.Member() {
			continue
		}
		switch st := b.chk.StandingIn(chat); {
		case st.Known && st.Admin:
			known = append(known, b)
		case !st.Known:
			unknown = append(unknown, b)
		}
	}
	byLoad := func(bs []*Bot) {
		sort.SliceStable(bs, func(i, j int) bool { return bs[i].load.perHour(now) < bs[j].load.perHour(now) })
	}
	byLoad(known)
	byLoad(unknown)
	return append(known, unknown...)
}

// Check answers svc.v1.member.check with the bot best placed to know. Only when
// no bot can say — none is an administrator of the chat, or every one that was
// asked came back unverifiable — is the answer unverifiable. The error, when
// there is one, is the checker's *errorsv1.Error (invalid_argument or
// resource_exhausted) and is returned as it is.
func (p *Pool) Check(ctx context.Context, req memberv1.CheckRequest) (checker.Result, error) {
	if err := req.Validate(); err != nil {
		return checker.Result{}, errorsv1.New(errorsv1.CodeInvalidArgument, err.Error())
	}
	last := memberv1.CheckReply{Status: memberv1.StatusUnknown, CheckedAt: p.now().UTC(), Unverifiable: true}
	for i, b := range p.route(req.ChatID) {
		if i == maxAttempts {
			break
		}
		b.load.add(p.now())
		res, err := b.chk.Check(ctx, req)
		if err != nil {
			return checker.Result{}, err
		}
		if !res.Reply.Unverifiable {
			if p.OnDemand != nil {
				p.OnDemand(req.ChatID, req.Caller)
			}
			return res, nil
		}
		last = res.Reply
	}
	return checker.Result{Reply: last}, nil
}
