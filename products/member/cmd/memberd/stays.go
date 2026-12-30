package main

import (
	"context"
	"log/slog"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/member/internal/check"
	"github.com/mrjvadi/products/member/internal/registry"
	"github.com/mrjvadi/products/member/internal/stays"
)

// wireStays ties the outages of the link records to the channels' health.
func wireStays(reg *registry.Registry, s *stays.Stays) {
	reg.Lost, reg.Healthy = s.Lost, s.Healthy
}

// recheckStays asks, after an outage, who of the people recorded inside still
// is. Only a clear answer counts.
func recheckStays(s *stays.Stays, svc *check.Service, log *slog.Logger) func(context.Context) {
	ask := func(ctx context.Context, chat, user int64) (bool, bool) {
		res, err := svc.Check(ctx, "stays", chat, user)
		if err != nil {
			return false, false
		}
		switch res.State {
		case linkv1.StateMember:
			return true, true
		case linkv1.StateAbsent, linkv1.StateRequested:
			return false, true
		}
		return false, false
	}
	return func(ctx context.Context) {
		if err := s.Recheck(ctx, ask); err != nil && ctx.Err() == nil {
			log.Warn("re-checking link records", "err", err)
		}
	}
}
