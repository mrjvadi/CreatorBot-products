package pool

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"

	"github.com/mrjvadi/memberbot/internal/checker"
)

type health int32

const (
	// pending: the token has not been through getMe yet. The bot already takes
	// checks (they just come back unverifiable if Telegram says no), but it is
	// not offered to advertisers: it has no username to add.
	pending health = iota
	healthy
	rejected
)

// probeEvery bounds how often the bot asks Telegram about its own rights in
// one chat it knows nothing about.
const probeEvery = 30 * time.Second

// probeMax bounds the throttle map.
const probeMax = 10_000

// Bot is one token of the pool: its checker, what it is called, how loaded it
// is and whether Telegram accepted its token.
type Bot struct {
	chk *checker.Checker
	tg  checker.Telegram // asked about the bot itself; nil without a token

	state    atomic.Int32
	mu       sync.Mutex
	id       int64
	username string
	probed   map[int64]time.Time

	load load

	fromPanel atomic.Bool // added by the operator; else configured on the server
	hidden    atomic.Bool // not offered to advertisers

	// Zero values are a member bot and no poster: what every bot was before
	// roles existed.
	noMember atomic.Bool
	poster   atomic.Bool
}

// SetRoles says what the bot is for.
func (b *Bot) SetRoles(member, poster bool) {
	b.noMember.Store(!member)
	b.poster.Store(poster)
}

// Member reports whether the bot counts members and serves publishers.
func (b *Bot) Member() bool { return !b.noMember.Load() }

// Poster reports whether the bot posts for customers.
func (b *Bot) Poster() bool { return b.poster.Load() }

// Roles are the bot's roles by name.
func (b *Bot) Roles() []string {
	var out []string
	if b.Member() {
		out = append(out, memberv1.RoleMember)
	}
	if b.Poster() {
		out = append(out, memberv1.RolePoster)
	}
	return out
}

// SetSource records where the token came from (memberv1.Source*).
func (b *Bot) SetSource(source string) { b.fromPanel.Store(source == memberv1.SourcePanel) }

// Source is memberv1.SourceEnv or memberv1.SourcePanel.
func (b *Bot) Source() string {
	if b.fromPanel.Load() {
		return memberv1.SourcePanel
	}
	return memberv1.SourceEnv
}

// SetSuggest turns "offered to advertisers" on or off.
func (b *Bot) SetSuggest(on bool) { b.hidden.Store(!on) }

// Suggested reports whether advertisers are asked to add the bot.
func (b *Bot) Suggested() bool { return !b.hidden.Load() }

// ID is Telegram's id of the bot; 0 until getMe passed.
func (b *Bot) ID() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.id
}

// NewBot wraps a checker. tg may be nil.
func NewBot(chk *checker.Checker, tg checker.Telegram) *Bot {
	return &Bot{chk: chk, tg: tg, probed: map[int64]time.Time{}}
}

// Checker is the bot's own membership checker.
func (b *Bot) Checker() *checker.Checker { return b.chk }

// SetIdentity records what getMe said and marks the bot healthy.
func (b *Bot) SetIdentity(id int64, username string) {
	b.mu.Lock()
	b.id, b.username = id, username
	b.mu.Unlock()
	b.state.Store(int32(healthy))
}

// Reject marks the bot unhealthy for good: Telegram refused its token.
func (b *Bot) Reject() { b.state.Store(int32(rejected)) }

func (b *Bot) health() health { return health(b.state.Load()) }

// Healthy reports whether Telegram accepted the token.
func (b *Bot) Healthy() bool { return b.health() == healthy }

// Username is the bot's @name without the "@"; empty until getMe passed.
func (b *Bot) Username() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.username
}

// learn asks Telegram for the bot's own rights in a chat nothing is known
// about. A restart loses the in-memory map and Telegram does not replay
// my_chat_member, so without this a covered chat looks uncovered until the next
// change. Failures are throttled and leave the chat unknown.
func (b *Bot) learn(ctx context.Context, chat int64, now time.Time) {
	b.mu.Lock()
	id := b.id
	last, seen := b.probed[chat]
	if b.tg == nil || id == 0 || (seen && now.Sub(last) < probeEvery) {
		b.mu.Unlock()
		return
	}
	if len(b.probed) >= probeMax {
		clear(b.probed)
	}
	b.probed[chat] = now
	b.mu.Unlock()

	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	own, err := b.tg.GetChatMember(ctx, chat, id)
	if err != nil {
		return
	}
	b.chk.LearnOwn(chat, own)
}

// covers reports whether the bot may count joins in the chat.
func (b *Bot) covers(chat int64) bool {
	st := b.chk.StandingIn(chat)
	return b.Member() && b.Healthy() && st.Admin && st.CanInvite
}

// Covers reports whether the bot may count joins and create invite links in the
// chat. A chat nothing is known about is asked of Telegram first (throttled),
// so a restart does not make a covered chat look uncovered.
func (b *Bot) Covers(ctx context.Context, chat int64) bool {
	if !b.covers(chat) {
		b.learn(ctx, chat, time.Now())
	}
	return b.covers(chat)
}
