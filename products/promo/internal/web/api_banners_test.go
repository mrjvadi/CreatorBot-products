package web_test

import (
	"context"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/channels"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/jobs"
)

const (
	uBanners  = int64(20)
	uChannels = int64(21)
)

type fakeRecheck struct{ got []int64 }

func (f *fakeRecheck) Recheck(_ context.Context, c int64) (channels.Channel, error) {
	f.got = append(f.got, c)
	return channels.Channel{ChatID: c}, nil
}

func bannerRig(t *testing.T) *rig {
	t.Helper()
	r := setup(t)
	ctx := context.Background()
	for id, p := range map[int64]admin.Perms{uBanners: {Banners: true}, uChannels: {Channels: true}} {
		if _, err := r.w.Store.ChangeAdmin(ctx, owner, id, &p); err != nil {
			t.Fatal(err)
		}
	}
	_, err := r.w.Store.Registry().Observe(ctx, channels.Observation{ChatID: -100, Title: "News", OK: true, IsAdmin: true,
		Rights: channels.Rights{PostMessages: true, EditMessages: true, DeleteMessage: true}, By: owner, At: r.now})
	if err != nil {
		t.Fatal(err)
	}
	r.h.Days = jobs.NewTimeline(r.w.Store, func(int) int { return 0 }, func() time.Time { return r.now })
	r.h.Recheck = &fakeRecheck{}
	return r
}

func (r *rig) newBanner(name string, replyMins ...int) (id int, version float64) {
	r.t.Helper()
	out := r.ok(uBanners, "POST", "/api/banners", map[string]any{"name": name, "source_chat_id": owner, "main_message_id": 10})
	b := out["banner"].(map[string]any)
	id = int(b["id"].(float64))
	for i, m := range replyMins {
		if _, err := r.w.Store.AddReply(context.Background(), int32(id), int64(100+i), m, banner.Content{}); err != nil {
			r.t.Fatal(err)
		}
	}
	cur := r.ok(uBanners, "GET", path("/api/banners/%d", id), nil)["banner"].(map[string]any)
	return id, cur["version"].(float64)
}

func TestTheBannerEndpointsNeedTheirOwnPermissions(t *testing.T) {
	r := bannerRig(t)
	for _, c := range []struct {
		user         int64
		method, path string
	}{
		{uAds, "GET", "/api/banners"}, {uChannels, "GET", "/api/banners"}, {uStats, "GET", "/api/campaigns"},
		{uBanners, "GET", "/api/chats"}, {uAds, "GET", "/api/chats"}, {uBanners, "GET", "/api/chat-tags"},
		{uChannels, "GET", "/api/timeline"}, {uChannels, "GET", "/api/templates"},
	} {
		r.refused(c.user, c.method, c.path, nil, 403, "")
	}
	r.ok(uBanners, "GET", "/api/banners", nil)
	r.ok(uChannels, "GET", "/api/chats", nil)
	r.ok(owner, "GET", "/api/timeline", nil)
}

func TestABannerIsMadeFromAMessageAnAdminSentAndEditedWithRepliesReordered(t *testing.T) {
	r := bannerRig(t)
	r.refused(uBanners, "POST", "/api/banners", map[string]any{"name": "x", "source_chat_id": 999, "main_message_id": 10}, 400, "invalid")
	id, v := r.newBanner("offer", 5, 10)
	p := path("/api/banners/%d", id)
	out := r.ok(uBanners, "PUT", p, map[string]any{"name": "offer 2", "keep_as_last": true, "version": v,
		"replies": []map[string]any{{"message_id": 101, "minutes": 20}, {"message_id": 100, "minutes": 3}},
		"buttons": [][]map[string]string{{{"text": "Join", "url": "https://t.me/x"}}}})["banner"].(map[string]any)
	reps := out["replies"].([]any)
	if out["name"] != "offer 2" || out["keep_as_last"] != true || reps[0].(map[string]any)["message_id"].(float64) != 101 ||
		reps[1].(map[string]any)["minutes"].(float64) != 3 {
		t.Fatal(out)
	}
	r.refused(uBanners, "PUT", p, map[string]any{"name": "late", "version": v}, 409, "stale")
	cur := out["version"].(float64)
	r.refused(uBanners, "PUT", p, map[string]any{"name": "x", "version": cur, "replies": []map[string]any{{"message_id": 555, "minutes": 5}}}, 400, "invalid")
	r.refused(uBanners, "PUT", p, map[string]any{"name": "x", "version": cur, "buttons": [][]map[string]string{{{"text": "a", "url": "http://x"}}}}, 400, "invalid")
	r.ok(uBanners, "DELETE", p, nil)
	r.refused(uBanners, "GET", p, nil, 404, "not_found")
}

func TestACampaignHasADefaultWindowStaleSavesAreRefusedAndStatesFollowTheRules(t *testing.T) {
	r := bannerRig(t)
	bid, _ := r.newBanner("offer")
	out := r.ok(uBanners, "POST", "/api/campaigns", map[string]any{"name": "c", "banners": []int{bid}, "chats": []int{-100}})["campaign"].(map[string]any)
	ws := out["windows"].([]any)
	if len(ws) != 1 || ws[0].(map[string]any)["from"].(float64) != 480 || ws[0].(map[string]any)["to"].(float64) != 1380 {
		t.Fatal("the default window of the settings was not used:", ws)
	}
	id, v := int(out["id"].(float64)), out["version"].(float64)
	p := path("/api/campaigns/%d", id)
	if out["state"] != "draft" || out["interval_minutes"].(float64) != 60 || out["order"] != "rotate" {
		t.Fatal(out)
	}
	run := r.ok(uBanners, "POST", p+"/resume", map[string]any{"version": v})["campaign"].(map[string]any)
	r.refused(uBanners, "POST", p+"/pause", map[string]any{"version": v}, 409, "stale")
	edit := r.ok(uBanners, "PUT", p, map[string]any{"name": "c2", "windows": []any{}, "interval_minutes": 30, "order": "random",
		"banners": []int{bid}, "chats": []int{-100}, "version": run["version"]})["campaign"].(map[string]any)
	if edit["order"] != "random" || len(edit["windows"].([]any)) != 0 {
		t.Fatal(edit)
	}
	r.refused(uBanners, "PUT", p, map[string]any{"name": "x", "interval_minutes": 0, "order": "sideways", "version": edit["version"]}, 400, "invalid")
	r.refused(uBanners, "DELETE", p, nil, 400, "invalid") // running: end it first
	ended := r.ok(uBanners, "POST", p+"/end", map[string]any{"version": edit["version"]})["campaign"].(map[string]any)
	r.refused(uBanners, "POST", p+"/resume", map[string]any{"version": ended["version"]}, 409, "bad_state")
	r.ok(uBanners, "DELETE", p, nil)
}

func TestTheTimelineAnswersADayAndFiltersByCampaignAndChannel(t *testing.T) {
	r := bannerRig(t)
	bid, _ := r.newBanner("offer")
	c := r.ok(uBanners, "POST", "/api/campaigns", map[string]any{"name": "c", "windows": []any{}, "interval_minutes": 120,
		"banners": []int{bid}, "chats": []int{-100}})["campaign"].(map[string]any)
	r.ok(uBanners, "POST", path("/api/campaigns/%d/resume", int(c["id"].(float64))), map[string]any{"version": c["version"]})
	out := r.ok(uBanners, "GET", "/api/timeline?day=2026-12-13", nil)
	items := out["items"].([]any)
	if out["day"] != "2026-12-13" || len(items) != 12 || items[0].(map[string]any)["state"] != "projected" {
		t.Fatal(out)
	}
	first := items[0].(map[string]any)
	if first["banner"].(map[string]any)["name"] != "offer" || first["channel"].(map[string]any)["title"] != "News" {
		t.Fatal(first)
	}
	if got := r.ok(uBanners, "GET", "/api/timeline?day=2026-12-13&channel=-999", nil)["items"].([]any); len(got) != 0 {
		t.Fatal("the channel filter did nothing")
	}
	if got := r.ok(uBanners, "GET", "/api/timeline?day=2026-12-13&channel=-100", nil)["items"].([]any); len(got) != 12 {
		t.Fatal(len(got))
	}
	r.refused(uBanners, "GET", "/api/timeline?day=soon", nil, 400, "invalid")
}

func TestChannelsShowMissingRightsTagsAndPostButtonsAndCanBeRechecked(t *testing.T) {
	r := bannerRig(t)
	ctx := context.Background()
	_, _ = r.w.Store.Registry().Observe(ctx, channels.Observation{ChatID: -200, Title: "Weak", OK: false, Reason: channels.ReasonNoDeleteRight,
		IsAdmin: true, Rights: channels.Rights{PostMessages: true, EditMessages: true}, By: owner, At: r.now})
	items := r.ok(uChannels, "GET", "/api/chats", nil)["items"].([]any)
	var weak map[string]any
	for _, it := range items {
		if m := it.(map[string]any); m["chat_id"].(float64) == -200 {
			weak = m
		}
	}
	if weak == nil || weak["ok"] != false || weak["missing"].([]any)[0] != "no_delete_right" {
		t.Fatal(items)
	}
	root := r.ok(uChannels, "POST", "/api/chat-tags", map[string]any{"name": "news"})["tag"].(map[string]any)
	sub := r.ok(uChannels, "POST", "/api/chat-tags", map[string]any{"name": "sports", "parent_id": root["id"]})["tag"].(map[string]any)
	if sub["parent_id"] != root["id"] {
		t.Fatal(sub)
	}
	r.refused(uChannels, "PATCH", path("/api/chat-tags/%d", int(root["id"].(float64))), map[string]any{"name": "news", "parent_id": sub["id"]}, 400, "invalid")
	got := r.ok(uChannels, "PUT", "/api/chats/-100/tags", map[string]any{"tags": []any{sub["id"]}})["chat"].(map[string]any)
	if len(got["tags"].([]any)) != 1 {
		t.Fatal(got)
	}
	pb := r.ok(uChannels, "PUT", "/api/chats/-100/post-buttons", map[string]any{"enabled": true,
		"rows": [][]map[string]string{{{"text": "Join", "url": "https://t.me/x"}}}})["chat"].(map[string]any)["post_buttons"].(map[string]any)
	if pb["enabled"] != true || len(pb["rows"].([]any)) != 1 {
		t.Fatal(pb)
	}
	r.refused(uChannels, "PUT", "/api/chats/-100/post-buttons", map[string]any{"enabled": true,
		"rows": [][]map[string]string{{{"text": "x", "url": "javascript:1"}}}}, 400, "invalid")
	r.ok(uChannels, "POST", "/api/chats/-100/recheck", nil)
	if f := r.h.Recheck.(*fakeRecheck); len(f.got) != 1 || f.got[0] != -100 {
		t.Fatal(f.got)
	}
	r.refused(uChannels, "POST", "/api/chats/-777/recheck", nil, 404, "not_found")
}

func TestTemplatesSaveValidateAndApply(t *testing.T) {
	r := bannerRig(t)
	r.refused(uBanners, "POST", "/api/templates", map[string]any{"kind": "banner", "name": "t", "data": map[string]any{"nonsense": 1}}, 400, "invalid")
	tpl := r.ok(uBanners, "POST", "/api/templates", map[string]any{"kind": "banner", "name": "sticky", "data": map[string]any{
		"keep_as_last": true, "pin": true, "delete_previous": true, "buttons": [][]map[string]string{{{"text": "Go", "url": "https://t.me/x"}}},
		"reply_minutes": []int{7}}})["template"].(map[string]any)
	id, v := r.newBanner("offer", 5)
	out := r.ok(uBanners, "POST", path("/api/banners/%d/from-template", id), map[string]any{"template_id": tpl["id"], "version": v})["banner"].(map[string]any)
	if out["pin"] != true || out["replies"].([]any)[0].(map[string]any)["minutes"].(float64) != 7 {
		t.Fatal(out)
	}
	ct := r.ok(uBanners, "POST", "/api/templates", map[string]any{"kind": "campaign", "name": "night", "data": map[string]any{
		"windows": []map[string]int{{"days": 127, "from": 1320, "to": 120}}, "interval_minutes": 45, "order": "random"}})["template"].(map[string]any)
	c := r.ok(uBanners, "POST", "/api/campaigns/from-template", map[string]any{"template_id": ct["id"], "name": "from tpl",
		"banners": []int{id}, "chats": []int{-100}})["campaign"].(map[string]any)
	if c["interval_minutes"].(float64) != 45 || c["order"] != "random" || c["windows"].([]any)[0].(map[string]any)["from"].(float64) != 1320 {
		t.Fatal(c)
	}
	r.refused(uBanners, "POST", "/api/campaigns/from-template", map[string]any{"template_id": tpl["id"], "name": "x"}, 404, "not_found")
	r.ok(uBanners, "DELETE", path("/api/templates/%d", int(ct["id"].(float64))), nil)
	if n := len(r.ok(uBanners, "GET", "/api/templates", nil)["items"].([]any)); n != 1 {
		t.Fatal(n)
	}
	_ = banner.Rotate
}
