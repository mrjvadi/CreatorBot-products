package pool

import (
	"context"
	"slices"
	"sort"
	"sync"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
)

// learnAll asks every bot with no belief about the chat to look at its own
// rights there, in parallel, and publishes a coverage flip if one results.
func (p *Pool) learnAll(ctx context.Context, chat int64) {
	var todo []*Bot
	for _, b := range p.Bots() {
		if b.Member() && b.Healthy() && !b.chk.StandingIn(chat).Known {
			todo = append(todo, b)
		}
	}
	if len(todo) == 0 {
		return
	}
	var wg sync.WaitGroup
	for _, b := range todo {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p.transition(ctx, chat, nil, func() { b.learn(ctx, chat, p.now()) })
		}()
	}
	wg.Wait()
}

// Standing answers svc.v1.member.standing.
func (p *Pool) Standing(ctx context.Context, req memberv1.StandingRequest) (memberv1.StandingReply, error) {
	if err := req.Validate(); err != nil {
		return memberv1.StandingReply{}, invalid(err)
	}
	p.learnAll(ctx, req.ChatID)
	reply := memberv1.StandingReply{Bots: []memberv1.BotStanding{}}
	for _, b := range p.Bots() {
		name := b.Username()
		if !b.Member() || !b.Healthy() || name == "" {
			continue
		}
		st := b.chk.StandingIn(req.ChatID)
		reply.Bots = append(reply.Bots, memberv1.BotStanding{Username: name, Admin: st.Admin, CanInvite: st.Admin && st.CanInvite})
		reply.Covered = reply.Covered || (st.Admin && st.CanInvite)
	}
	return reply, nil
}

// score ranks a bot by how loaded it is: covered chats weigh more than checks.
func score(chats, checks int) int { return chats*ChatWeight + checks }

// Suggest answers svc.v1.member.suggest: the healthy bots under the least load.
func (p *Pool) Suggest(req memberv1.SuggestRequest) (memberv1.SuggestReply, error) {
	if err := req.Validate(); err != nil {
		return memberv1.SuggestReply{}, invalid(err)
	}
	now := p.now()
	var all []memberv1.Suggestion
	for _, b := range p.Bots() {
		name := b.Username()
		if !b.Member() || !b.Healthy() || name == "" || !b.Suggested() {
			continue
		}
		all = append(all, memberv1.Suggestion{
			Username: name, Chats: b.chk.InviteChats(), ChecksPerHour: b.load.perHour(now), AddURL: memberv1.AddURL(name),
		})
	}
	sort.SliceStable(all, func(i, j int) bool {
		si, sj := score(all[i].Chats, all[i].ChecksPerHour), score(all[j].Chats, all[j].ChecksPerHour)
		if si != sj {
			return si < sj
		}
		return all[i].Username < all[j].Username
	})
	if n := req.Count(); len(all) > n {
		all = all[:n]
	}
	if all == nil {
		all = []memberv1.Suggestion{}
	}
	return memberv1.SuggestReply{Bots: all}, nil
}

// View answers svc.v1.member.admin.pool: every bot, healthy or not, and never
// a token.
func (p *Pool) View(req memberv1.PoolRequest) (memberv1.PoolReply, error) {
	if err := req.Validate(); err != nil {
		return memberv1.PoolReply{}, invalid(err)
	}
	bots := p.Bots()
	reply := memberv1.PoolReply{Bots: make([]memberv1.PoolBot, 0, len(bots))}
	for _, b := range bots {
		if b.tg == nil && b.health() == pending {
			continue // the placeholder of a pool with no token at all
		}
		reply.Bots = append(reply.Bots, p.Row(b))
	}
	return reply, nil
}

// Row is one bot as the operator sees it.
func (p *Pool) Row(b *Bot) memberv1.PoolBot {
	return memberv1.PoolBot{
		ID: b.ID(), Username: b.Username(), Source: b.Source(), Suggest: b.Suggested(),
		Chats: b.chk.InviteChats(), ChecksPerHour: b.load.perHour(p.now()), Healthy: b.Healthy(), Roles: b.Roles(),
	}
}

// probeParallel bounds how many chats OnlyCoveredBy asks Telegram about at once.
const probeParallel = 8

// OnlyCoveredBy splits the chats no bot but target covers: those target does
// cover, and how many Telegram would not say about.
func (p *Pool) OnlyCoveredBy(ctx context.Context, target *Bot, chats []int64) (only []int64, unchecked int) {
	chats = slices.Clone(chats)
	slices.Sort(chats)
	chats = slices.Compact(chats)
	others := slices.DeleteFunc(p.Bots(), func(b *Bot) bool { return b == target })

	var mu sync.Mutex
	var wg sync.WaitGroup
	slot := make(chan struct{}, probeParallel)
	for _, chat := range chats {
		wg.Add(1)
		slot <- struct{}{}
		go func() {
			defer func() { <-slot; wg.Done() }()
			if slices.ContainsFunc(others, func(b *Bot) bool { return b.Covers(ctx, chat) }) {
				return
			}
			covers := target.Covers(ctx, chat)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case covers:
				only = append(only, chat)
			case !target.chk.StandingIn(chat).Known:
				unchecked++
			}
		}()
	}
	wg.Wait()
	slices.Sort(only)
	return only, unchecked
}
