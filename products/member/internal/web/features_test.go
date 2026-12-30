package web_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/member/internal/admin"
	"github.com/mrjvadi/products/member/internal/store"
)

type fakeInviter struct {
	err  error
	made []tg.InviteLinkOpts
}

func (f *fakeInviter) CreateChatInviteLink(_ context.Context, _ int64, o tg.InviteLinkOpts) (tg.ChatInviteLink, error) {
	if f.err != nil {
		return tg.ChatInviteLink{}, f.err
	}
	f.made = append(f.made, o)
	return tg.ChatInviteLink{InviteLink: "https://t.me/+made12345"}, nil
}

func (r *rig) channel(chat int64, username string, canInvite bool) {
	r.t.Helper()
	_, err := r.st.Observe(context.Background(), store.Observation{ChatID: chat, Title: "News", Username: username, OK: true,
		IsAdmin: true, Rights: store.Rights{InviteUsers: canInvite}, By: owner, At: r.now})
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) link(chat int64) (string, string) {
	r.t.Helper()
	c, err := r.st.Channel(context.Background(), chat)
	if err != nil {
		r.t.Fatal(err)
	}
	return c.InviteURL, string(c.LinkSource)
}

func TestSwitchingAChannelsLinkSourceBothWays(t *testing.T) {
	r := setup(t)
	f := &fakeInviter{}
	r.h.Inviter = f
	r.channel(-100, "newsroom", true)
	const path = "/api/channels/-100"
	for url, want := range map[string]string{"": "link_required", "http://t.me/+AbCd12345": "bad_link",
		"https://example.com/x": "bad_link", "https://t.me/otherchan": "other_chat"} {
		r.refused(owner, "PATCH", path, map[string]any{"link_source": "own", "link_url": url}, 400, want)
	}
	r.ok(owner, "PATCH", path, map[string]any{"link_source": "own", "link_url": "https://t.me/newsroom"})
	f.err = errors.New("flood")
	r.refused(owner, "PATCH", path, map[string]any{"link_source": "bot", "accept_requests": false}, 400, "telegram_link")
	if url, source := r.link(-100); url != "https://t.me/newsroom" || source != "own" {
		t.Fatal("a Telegram failure must keep the old link", url, source)
	}
	if c, _ := r.st.Channel(t.Context(), -100); !c.AcceptRequests {
		t.Fatal("a failed change must change nothing")
	}
	f.err = nil
	r.ok(owner, "PATCH", path, map[string]any{"link_source": "bot"})
	if url, source := r.link(-100); url != "https://t.me/+made12345" || source != "bot" || !f.made[0].CreatesJoinRequest {
		t.Fatal(url, source, f.made)
	}
	r.ok(owner, "PATCH", path, map[string]any{"link_source": "bot"}) // no new link wanted
	r.ok(owner, "PATCH", path, map[string]any{"renew_link": true})
	if len(f.made) != 2 {
		t.Fatal("one link per request for one", len(f.made))
	}
	r.refused(owner, "PATCH", path, map[string]any{"link_source": "own", "link_url": ""}, 400, "link_required")
}

func TestWithoutTheInviteRightThePublicAddressStandsIn(t *testing.T) {
	r := setup(t)
	f := &fakeInviter{}
	r.h.Inviter = f
	r.channel(-100, "newsroom", false)
	r.channel(-200, "", false)
	r.ok(owner, "PATCH", "/api/channels/-100", map[string]any{"accept_requests": false})
	r.ok(owner, "PATCH", "/api/channels/-200", map[string]any{"link_source": "own", "link_url": "https://t.me/+mine12345"})
	r.ok(owner, "PATCH", "/api/channels/-100", map[string]any{"link_source": "own", "link_url": "https://t.me/newsroom"})
	out := r.ok(owner, "PATCH", "/api/channels/-100", map[string]any{"link_source": "bot"})
	if out["public"] != true || len(f.made) != 0 {
		t.Fatal(out)
	}
	r.refused(owner, "PATCH", "/api/channels/-200", map[string]any{"link_source": "bot"}, 400, "no_invite_right")
}

func TestStatsOffHidesTheNumbersAndTheFeaturesNeedSettings(t *testing.T) {
	r := setup(t)
	r.channel(-100, "", true)
	r.addAdmin(7, admin.Perms{Stats: true})
	r.refused(7, "PUT", "/api/features/stats", map[string]any{"value": "0"}, 403, "")
	r.ok(owner, "PUT", "/api/features/stats", map[string]any{"value": "0"})
	if r.ok(owner, "GET", "/api/stats", nil)["off"] != true || r.ok(owner, "GET", "/api/dashboard", nil)["stats_off"] != true ||
		r.ok(owner, "GET", "/api/channels", nil)["stats_off"] != true {
		t.Fatal("every page must say statistics are off")
	}
	// The notices switch and the settings page are one setting.
	r.ok(owner, "PUT", "/api/features/channel_notices", map[string]any{"value": "0"})
	vals, err := r.st.Settings(t.Context())
	if err != nil || vals["notify.channel_state"] != "0" || vals["feature.channel_notices"] != "" {
		t.Fatal(vals, err)
	}
}
