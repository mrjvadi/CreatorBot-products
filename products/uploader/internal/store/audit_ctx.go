package store

import (
	"context"
	"strings"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// The audit trail. A caller that acts for an admin (the bot answering a
// command, the web panel serving a request) puts the admin on the context
// with WithActor; the store methods that change something then write an
// audit row after they succeed. Background work and users' own actions carry
// no actor and write nothing.
//
// Values are never logged: a setting is recorded by key, a gateway key by
// method name, a password not at all.

type actorKey struct{}

type actor struct {
	id  int64
	via string
}

// WithActor marks ctx as acting for admin id; via names the entry point
// ("/protect", "web PUT /api/settings").
func WithActor(ctx context.Context, id int64, via string) context.Context {
	if id == 0 {
		return ctx
	}
	return context.WithValue(ctx, actorKey{}, actor{id: id, via: via})
}

func actorOf(ctx context.Context) (actor, bool) {
	a, ok := ctx.Value(actorKey{}).(actor)
	return a, ok
}

// auditCtx writes one audit row for the admin on ctx, or for fallback when
// there is none (fallback 0 = nobody: write nothing). Best effort: a failed
// audit write never fails the action that already happened.
func (s *Store) auditCtx(ctx context.Context, fallback int64, action, target, detail string) {
	a, ok := actorOf(ctx)
	if !ok {
		if fallback == 0 {
			return
		}
		a = actor{id: fallback}
	}
	if a.via != "" {
		if detail != "" {
			detail += " "
		}
		detail += "via " + a.via
	}
	_ = s.WriteAudit(context.WithoutCancel(ctx), Audit{Actor: a.id, Action: action, Target: target, Detail: detail})
}

// slugOf reads a code's slug for an audit row; "" when it cannot. Only called
// when an actor is on ctx.
func (s *Store) slugOf(ctx context.Context, id code.ID) string {
	if _, ok := actorOf(ctx); !ok {
		return ""
	}
	c, err := s.Code(ctx, id)
	if err != nil {
		return string(id)
	}
	return string(c.Slug)
}

func joinKeys(kv map[string]string) string {
	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	return strings.Join(keys, ",")
}
