// Package pool runs several member-bot tokens as one service (POOL-SPEC §1).
//
// Each token has its own Telegram bot and membercheck.Checker. The pool routes
// a membership check to a bot that is an administrator of the chat, answers
// which chats are covered, suggests the least loaded bots to an advertiser, and
// announces when a chat gains or loses coverage.
package pool

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

// ChatWeight is how many checks per hour one covered chat counts for when bots
// are ranked by load: a chat is a standing commitment, a check is a moment.
const ChatWeight = 10

// publishTimeout bounds one event publish.
const publishTimeout = 2 * time.Second

// Publisher sends an event; *natsx.Conn satisfies it.
type Publisher interface {
	Publish(ctx context.Context, subject string, payload any) error
}

// Pool is the set of bots. Safe for concurrent use.
type Pool struct {
	mu   sync.RWMutex // guards bots, which the operator changes while running
	bots []*Bot
	pub  Publisher
	now  func() time.Time
	log  *slog.Logger

	// OnDemand, when set before the pool is used, hears of every check a bot
	// could answer: which chats are worth keeping covered, and for whom.
	OnDemand func(chat int64, caller string)

	// tx makes "read coverage, apply an update, read coverage" one step, so two
	// bots' updates for the same chat cannot hide each other's transition.
	tx sync.Mutex
}

// New builds a pool. pub may be nil (no events); now may be nil (real time).
func New(bots []*Bot, pub Publisher, now func() time.Time, log *slog.Logger) *Pool {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Pool{bots: bots, pub: pub, now: now, log: log}
}

// Bots are the pool's bots: the configured ones in order, then the added ones.
func (p *Pool) Bots() []*Bot {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return slices.Clone(p.bots)
}

// Add puts a bot into the running pool.
func (p *Pool) Add(b *Bot) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.bots = append(p.bots, b)
}

// Remove takes a bot out and announces, for each named chat, a coverage that
// went with it.
func (p *Pool) Remove(ctx context.Context, b *Bot, chats []int64) {
	p.tx.Lock()
	before := make([]bool, len(chats))
	for i, chat := range chats {
		before[i] = p.covered(chat)
	}
	p.mu.Lock()
	p.bots = slices.DeleteFunc(slices.Clone(p.bots), func(other *Bot) bool { return other == b })
	p.mu.Unlock()
	var lost []int64
	for i, chat := range chats {
		if before[i] && !p.covered(chat) {
			lost = append(lost, chat)
		}
	}
	p.tx.Unlock()
	for _, chat := range lost {
		p.announce(ctx, chat, false, nil)
	}
}

// SetRoles changes what a bot is for, and announces the coverage the named
// chats lose with its member role (or gain back).
func (p *Pool) SetRoles(ctx context.Context, b *Bot, member, poster bool, chats []int64) {
	p.tx.Lock()
	before := make([]bool, len(chats))
	for i, chat := range chats {
		before[i] = p.covered(chat)
	}
	b.SetRoles(member, poster)
	var changed []int
	for i, chat := range chats {
		if before[i] != p.covered(chat) {
			changed = append(changed, i)
		}
	}
	p.tx.Unlock()
	for _, i := range changed {
		p.announce(ctx, chats[i], !before[i], nil)
	}
}

// covered is whether any healthy bot may count joins in the chat.
func (p *Pool) covered(chat int64) bool {
	for _, b := range p.Bots() {
		if b.covers(chat) {
			return true
		}
	}
	return false
}

// transition runs apply and, if it flipped the chat's coverage, publishes the
// change. Publishing is best-effort and happens outside the lock.
func (p *Pool) transition(ctx context.Context, chat int64, by *tg.User, apply func()) {
	p.tx.Lock()
	before := p.covered(chat)
	apply()
	after := p.covered(chat)
	p.tx.Unlock()
	if before != after {
		p.announce(ctx, chat, after, by)
	}
}

func (p *Pool) announce(ctx context.Context, chat int64, after bool, by *tg.User) {
	p.log.Info("chat coverage changed", "chat", chat, "covered", after)
	if p.pub == nil {
		return
	}
	ev := memberv1.StandingChanged{ChatID: chat, Covered: after, At: p.now().UTC()}
	if !after && by != nil && by.ID != 0 {
		ev.RemovedBy, ev.RemovedByName = by.ID, personName(*by)
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), publishTimeout)
	defer cancel()
	if err := p.pub.Publish(ctx, memberv1.SubjStandingChanged, ev); err != nil {
		p.log.Warn("publishing the standing change failed", "chat", chat, "err", err)
	}
}

// personName is what Telegram shows for someone.
func personName(u tg.User) string {
	name := u.FirstName
	if u.Username != "" {
		name = strings.TrimSpace(name + " @" + u.Username)
	}
	return name
}

// Sink is what one bot's update poller feeds: updates.Sink.
func (p *Pool) Sink(b *Bot) Sink { return Sink{p: p, b: b} }

// Sink routes one bot's updates into the pool.
type Sink struct {
	p *Pool
	b *Bot
}

// OnMyChatMember records the bot's own rights and publishes a coverage flip.
func (s Sink) OnMyChatMember(u tg.ChatMemberUpdated) {
	if u.Chat.Type == "private" {
		return
	}
	s.p.transition(context.Background(), u.Chat.ID, &u.From, func() { s.b.chk.OnMyChatMember(u) })
}

// OnChatMember feeds the bot's cache. It also proves the bot administers the
// chat, which may be news.
func (s Sink) OnChatMember(u tg.ChatMemberUpdated) {
	s.p.transition(context.Background(), u.Chat.ID, nil, func() { s.b.chk.OnChatMember(u) })
}
