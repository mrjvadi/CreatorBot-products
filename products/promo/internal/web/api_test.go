package web_test

import (
	"testing"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
)

func TestAnAdIsMadeEditedAndListedWithItsFacts(t *testing.T) {
	r := setup(t)
	r.w.AddBot("bot1", "uploader")
	id, ver := r.newAd(func(m map[string]any) {
		m["windows"] = []linkv1.Window{{Days: 0x7f, From: 480, To: 1320}}
		m["priority"] = 4
		m["stop_after_joins"] = 20
	})
	ad := r.ok(uAds, "GET", path("/api/ads/%d", id), nil)["ad"].(map[string]any)
	if ad["state"] != "draft" || ad["label"] != "عضویت در News" || ad["reach"].(float64) != 1 || ad["shown_now"] != false || ad["priority"].(float64) != 4 {
		t.Fatal(ad)
	}
	put := adBody(func(m map[string]any) { m["title"] = "Renamed"; m["version"] = ver })
	got := r.ok(uAds, "PUT", path("/api/ads/%d", id), put)["ad"].(map[string]any)
	if got["title"] != "Renamed" || got["version"].(float64) != ver+1 {
		t.Fatal(got)
	}
	list := r.ok(uAds, "GET", "/api/ads?state=draft", nil)["items"].([]any)
	if len(list) != 1 {
		t.Fatal(list)
	}
	if l := r.ok(uAds, "GET", "/api/ads?state=active", nil)["items"].([]any); len(l) != 0 {
		t.Fatal(l)
	}
}

func TestARefusedFieldIsNamedAndNothingIsSaved(t *testing.T) {
	r := setup(t)
	code, out := r.do(uAds, "POST", "/api/ads", adBody(func(m map[string]any) { m["url"] = "http://evil" }))
	if code != 400 || out["error"] != "invalid" || out["field"] != "url" {
		t.Fatal(code, out)
	}
	r.refused(uAds, "POST", "/api/ads", map[string]any{"title": "x", "unknown": 1}, 400, "")
	if l := r.ok(uAds, "GET", "/api/ads", nil)["items"].([]any); len(l) != 0 {
		t.Fatal(l)
	}
}

// B7 through the API.
func TestTheSecondEditorIsToldTheAdChanged(t *testing.T) {
	r := setup(t)
	id, ver := r.newAd(nil)
	first := adBody(func(m map[string]any) { m["title"] = "First"; m["version"] = ver })
	second := adBody(func(m map[string]any) { m["title"] = "Second"; m["version"] = ver })
	r.ok(uAds, "PUT", path("/api/ads/%d", id), first)
	r.refused(uAds, "PUT", path("/api/ads/%d", id), second, 409, "stale")
	r.refused(uAds, "POST", path("/api/ads/%d/resume", id), map[string]any{"version": ver}, 409, "stale")
	got := r.ok(uAds, "GET", path("/api/ads/%d", id), nil)["ad"].(map[string]any)
	if got["title"] != "First" {
		t.Fatal(got)
	}
}

// B6: the panel is told how long a pause takes.
func TestStateChangesSayHowLongTheyTakeToReachTheBots(t *testing.T) {
	r := setup(t)
	id, ver := r.newAd(nil)
	steps := []struct {
		act, state string
	}{{"resume", "active"}, {"pause", "paused"}, {"resume", "active"}, {"end", "ended"}}
	for _, s := range steps {
		out := r.ok(uAds, "POST", path("/api/ads/%d/%s", id, s.act), map[string]any{"version": ver})
		ad := out["ad"].(map[string]any)
		if ad["state"] != s.state || out["effective_within_seconds"].(float64) != 60 {
			t.Fatal(s, out)
		}
		ver = ad["version"].(float64)
	}
	if ad := r.ok(uAds, "GET", path("/api/ads/%d", id), nil)["ad"].(map[string]any); ad["ended_reason"] != "manual" {
		t.Fatal(ad)
	}
	r.refused(uAds, "POST", path("/api/ads/%d/pause", id), map[string]any{"version": ver}, 409, "bad_state")
	r.refused(uAds, "PUT", path("/api/ads/%d", id), adBody(func(m map[string]any) { m["version"] = ver }), 409, "ended")
	if r.hits < 4 {
		t.Fatal("the background work was not woken", r.hits)
	}
}

func TestAnAdPastItsEndDateCannotBeResumed(t *testing.T) {
	r := setup(t)
	id, ver := r.newAd(func(m map[string]any) { m["ends_at"] = r.now.UnixMilli() - 1000 })
	r.refused(uAds, "POST", path("/api/ads/%d/resume", id), map[string]any{"version": ver}, 400, "expired")
}

func TestOnlyDraftAndEndedAdsCanBeDeleted(t *testing.T) {
	r := setup(t)
	id, ver := r.newAd(nil)
	r.ok(uAds, "POST", path("/api/ads/%d/resume", id), map[string]any{"version": ver})
	r.refused(uAds, "DELETE", path("/api/ads/%d", id), nil, 400, "invalid")
	r.ok(uAds, "POST", path("/api/ads/%d/end", id), map[string]any{"version": ver + 1})
	r.ok(uAds, "DELETE", path("/api/ads/%d", id), nil)
	r.refused(uAds, "GET", path("/api/ads/%d", id), nil, 404, "not_found")
}

func TestBotsShowTheirProductTagsAndLastPull(t *testing.T) {
	r := setup(t)
	bot := r.w.AddBot("bot1", "uploader")
	r.w.AddBot("bot2", "guardian")
	tag := r.ok(uBots, "POST", "/api/tags", map[string]any{"name": "vip"})
	tagID := tag["id"].(float64)
	r.ok(uBots, "PUT", "/api/bots/"+bot.Self.Address+"/tags", map[string]any{"tags": []float64{tagID, tagID}})
	adID, ver := r.newAd(nil)
	r.ok(uAds, "POST", path("/api/ads/%d/resume", adID), map[string]any{"version": ver})
	if _, err := bot.Plan(t.Context(), r.w.Self, 0); err != nil {
		t.Fatal(err)
	}
	items := r.ok(uBots, "GET", "/api/bots", nil)["items"].([]any)
	if len(items) != 2 { // the ممبر is paired too but is not a bot to serve
		t.Fatal(items)
	}
	var tagged map[string]any
	for _, it := range items {
		if m := it.(map[string]any); m["address"] == bot.Self.Address {
			tagged = m
		}
	}
	if tagged["active_ads"].(float64) != 1 {
		t.Fatal("the running ad reaches the bot", tagged)
	}
	if tagged["product"] != "uploader" || tagged["username"] != "bot1_bot" || len(tagged["tags"].([]any)) != 1 || tagged["last_pull_at"] == nil {
		t.Fatal(tagged)
	}
}

func TestOnlyAConnectedBotCanBeTaggedAndOnlyWithRealTags(t *testing.T) {
	r := setup(t)
	bot := r.w.AddBot("bot1", "uploader")
	r.refused(uBots, "PUT", "/api/bots/cccccccccccccccccccccccccc/tags", map[string]any{"tags": []int{}}, 404, "not_found")
	r.refused(uBots, "PUT", "/api/bots/"+bot.Self.Address+"/tags", map[string]any{"tags": []int{4242}}, 400, "invalid")
}

func TestTagsAreCreatedRenamedAndDeleted(t *testing.T) {
	r := setup(t)
	a := r.ok(uBots, "POST", "/api/tags", map[string]any{"name": " vip "})
	id := int(a["id"].(float64))
	if a["name"] != "vip" {
		t.Fatal(a)
	}
	r.refused(uBots, "POST", "/api/tags", map[string]any{"name": "VIP"}, 409, "conflict")
	r.refused(uBots, "POST", "/api/tags", map[string]any{"name": ""}, 400, "invalid")
	if got := r.ok(uBots, "PATCH", path("/api/tags/%d", id), map[string]any{"name": "gold"}); got["name"] != "gold" {
		t.Fatal(got)
	}
	r.ok(uBots, "DELETE", path("/api/tags/%d", id), nil)
	r.refused(uBots, "DELETE", path("/api/tags/%d", id), nil, 404, "not_found")
	if l := r.ok(uBots, "GET", "/api/tags", nil)["items"].([]any); len(l) != 0 {
		t.Fatal(l)
	}
}

func TestTheDashboardCountsWhatIsOnNowAndWhatChangesNext(t *testing.T) {
	r := setup(t)
	r.w.AddBot("bot1", "uploader")
	// 10:00 UTC is 13:30 in Tehran: the day window is on, the night one is not.
	day, v1 := r.newAd(func(m map[string]any) { m["windows"] = []linkv1.Window{{Days: 0x7f, From: 480, To: 1320}} })
	night, v2 := r.newAd(func(m map[string]any) { m["windows"] = []linkv1.Window{{Days: 0x7f, From: 1200, To: 120}} })
	r.ok(uAds, "POST", path("/api/ads/%d/resume", day), map[string]any{"version": v1})
	r.ok(uAds, "POST", path("/api/ads/%d/resume", night), map[string]any{"version": v2})
	r.newAd(nil) // a draft
	d := r.ok(uStats, "GET", "/api/dashboard", nil)
	if d["running"].(float64) != 2 || d["shown_now"].(float64) != 1 || d["waiting"].(float64) != 1 || d["bots"].(float64) != 1 || d["timezone"] != "Asia/Tehran" {
		t.Fatal(d)
	}
	next := d["next_changes"].([]any)
	if len(next) != 2 {
		t.Fatal(next)
	}
	first, second := next[0].(map[string]any), next[1].(map[string]any)
	if first["at"].(float64) >= second["at"].(float64) || first["on"] != true || second["on"] != false {
		t.Fatal("the night ad turns on at 20:00, before the day ad turns off at 22:00", next)
	}
}

func TestStatsGroupJoinsPerDayAdAndBot(t *testing.T) {
	r := setup(t)
	bot := r.w.AddBot("bot1", "uploader")
	id, _ := r.newAd(nil)
	if err := r.w.Store.SaveInvite(t.Context(), inviteOf(id, bot.Self.Address)); err != nil {
		t.Fatal(err)
	}
	if err := r.w.Store.SetJoins(t.Context(), "p1b1", r.now.Format("2006-01-02"), 6, 0); err != nil {
		t.Fatal(err)
	}
	if err := r.w.Store.SetJoins(t.Context(), "p1b1", r.now.AddDate(0, 0, -1).Format("2006-01-02"), 2, 0); err != nil {
		t.Fatal(err)
	}
	s := r.ok(uStats, "GET", "/api/stats?days=7", nil)
	perDay, perAd := s["per_day"].([]any), s["per_ad"].([]any)
	if len(perDay) != 2 || perAd[0].(map[string]any)["joined"].(float64) != 8 || len(s["per_bot"].([]any)) != 1 || len(s["rows"].([]any)) != 2 {
		t.Fatal(s)
	}
	if d := r.ok(uStats, "GET", "/api/dashboard", nil); d["joins_today"].(float64) != 6 || d["joins_7d"].(float64) != 8 {
		t.Fatal(d)
	}
}

func TestThePickerListsTheMemberChannels(t *testing.T) {
	r := setup(t)
	r.w.Member.SetChannels(linkv1.Channel{ChatID: -100, Title: "News", URL: "https://t.me/news", OK: true})
	out := r.ok(uAds, "GET", "/api/channels", nil)
	chs := out["channels"].([]any)
	if out["enabled"] != true || len(chs) != 1 || chs[0].(map[string]any)["member"] != "member_bot" {
		t.Fatal(out)
	}
}
