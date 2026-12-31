package main

import (
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/memberbot/internal/pool"
	"github.com/mrjvadi/memberbot/internal/publish"
	"github.com/mrjvadi/memberbot/internal/store"
)

// fanSink feeds the pool, the publisher agent and the helper service from one
// poller, each by the bot's roles.
type fanSink struct {
	pool.Sink
	agent  *publish.Agent
	bot    *pool.Bot
	helper *helperUpdates
}

func (f fanSink) OnMyChatMember(u tg.ChatMemberUpdated) {
	f.Sink.OnMyChatMember(u)
	if f.bot.Member() {
		f.agent.OnMyChatMember(u)
	}
	// Recorded whatever the role, so a bot made a poster later knows its chats.
	if f.helper != nil {
		f.helper.s.OnMyChatMember(f.helper.ctx, f.helper.id, u)
	}
}

func (f fanSink) OnChatMember(u tg.ChatMemberUpdated) {
	f.Sink.OnChatMember(u)
	if f.bot.Member() {
		f.agent.OnChatMember(u)
	}
}

func (f fanSink) OnChatJoinRequest(r tg.ChatJoinRequest) {
	if f.bot.Member() {
		f.agent.OnChatJoinRequest(r)
	}
}

func (f fanSink) OnMessage(m tg.Message) {
	if f.bot.Member() {
		f.agent.OnMessage(m)
	}
	if f.helper != nil && f.bot.Poster() {
		f.helper.message(m)
	}
}

func (f fanSink) OnCallback(q tg.CallbackQuery) {
	if f.bot.Member() {
		f.agent.OnCallback(q)
	}
}

func (r *runner) setRole(id int64, role store.Role) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.roles[id] = role
}

func (r *runner) forgetRole(id int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.roles, id)
}

// applyRole gives a bot the roles the operator set for it, if any.
func (r *runner) applyRole(b *pool.Bot) {
	r.mu.Lock()
	role, ok := r.roles[b.ID()]
	r.mu.Unlock()
	if ok {
		b.SetRoles(role.Member, role.Poster)
	}
}
