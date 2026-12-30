package linkapi

import (
	"context"
	"errors"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/member/internal/invite"
)

func inviteHandler(inv Inviter) link.Handler {
	return func(ctx context.Context, _ link.Pair, body []byte) (any, error) {
		var b linkv1.InviteBody
		if err := linkv1.DecodeBody(body, &b); err != nil {
			return nil, link.Errorf("bad_request", "member.invite body: %v", err)
		}
		if err := b.Validate(); err != nil {
			return nil, link.Errorf("bad_request", "member.invite body: %v", err)
		}
		url, err := inv.Link(ctx, b.ChatID, b.Name)
		switch {
		case errors.Is(err, invite.ErrUnknownChannel):
			return nil, link.Errorf("unknown_channel", "chat %d", b.ChatID)
		case errors.Is(err, invite.ErrNoInviteRight):
			return nil, link.Errorf("no_invite_right", "chat %d", b.ChatID)
		case errors.Is(err, invite.ErrOff):
			return nil, link.Errorf("feature_off", "chat %d", b.ChatID)
		case errors.Is(err, invite.ErrTelegram):
			return nil, link.Errorf("telegram", "chat %d: %v", b.ChatID, err)
		case err != nil:
			return nil, err
		}
		res := linkv1.InviteResult{URL: url}
		if err := res.Validate(); err != nil {
			return nil, err
		}
		return res, nil
	}
}

func statsHandler(inv Inviter) link.Handler {
	return func(ctx context.Context, _ link.Pair, body []byte) (any, error) {
		var b linkv1.StatsBody
		if err := linkv1.DecodeBody(body, &b); err != nil {
			return nil, link.Errorf("bad_request", "member.stats body: %v", err)
		}
		if err := b.Validate(); err != nil {
			return nil, link.Errorf("bad_request", "member.stats body: %v", err)
		}
		rows, err := inv.Stats(ctx, b.Names, b.FromDay)
		if err != nil {
			return nil, err
		}
		out := linkv1.StatsResult{Rows: make([]linkv1.StatRow, len(rows))}
		for i, r := range rows {
			out.Rows[i] = linkv1.StatRow{Name: r.Name, Day: r.Day, Joined: int(r.Joined)}
		}
		return out, out.Validate()
	}
}
