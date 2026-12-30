package web_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mrjvadi/products/promo/internal/premium"
)

type fakeChecker struct {
	res premium.Result
	err error
	got []int64
}

func (f *fakeChecker) Check(_ context.Context, chat int64) (premium.Result, error) {
	f.got = append(f.got, chat)
	return f.res, f.err
}

type fakeRefusals map[int32]string

func (f fakeRefusals) Why(id int32) string { return f[id] }

func TestHowABannerStaysAndRepeatsIsSavedAndShownBack(t *testing.T) {
	r := bannerRig(t)
	id, v := r.newBanner("offer", 5, 10)
	p := path("/api/banners/%d", id)
	body := map[string]any{"name": "offer", "version": v, "stay_full_cycle": false, "lifetime_minutes": 10, "reply_mode": "repeat",
		"repeat_every_minutes": 5, "repeat_delete_minutes": 2, "premium": true,
		"replies": []map[string]any{{"message_id": 100, "minutes": 5}, {"message_id": 101, "minutes": 10}}}
	out := r.ok(uBanners, "PUT", p, body)["banner"].(map[string]any)
	if out["stay_full_cycle"] != false || out["lifetime_minutes"].(float64) != 10 || out["reply_mode"] != "repeat" ||
		out["repeat_every_minutes"].(float64) != 5 || out["repeat_delete_minutes"].(float64) != 2 || out["premium"] != true {
		t.Fatal(out)
	}
	body["version"], body["stay_full_cycle"], body["reply_mode"] = out["version"], true, "sequential"
	back := r.ok(uBanners, "PUT", p, body)["banner"].(map[string]any)
	if back["stay_full_cycle"] != true || back["lifetime_minutes"].(float64) != 0 || back["reply_mode"] != "sequential" || back["repeat_every_minutes"].(float64) != 0 {
		t.Fatal("full cycle and sequential carry no minutes:", back)
	}
	body["version"], body["reply_mode"], body["repeat_every_minutes"] = back["version"], "repeat", 0
	r.refused(uBanners, "PUT", p, body, 400, "invalid")
}

func TestABannerCannotStayLongerThanTheCycleOfACampaignThatShowsIt(t *testing.T) {
	r := bannerRig(t)
	id, v := r.newBanner("offer")
	r.ok(uBanners, "POST", "/api/campaigns", map[string]any{"name": "c", "banners": []int{id}, "chats": []int{-100}, "delete_after_minutes": 30})
	p := path("/api/banners/%d", id)
	r.refused(uBanners, "PUT", p, map[string]any{"name": "offer", "version": v, "stay_full_cycle": false, "lifetime_minutes": 45}, 400, "invalid")
	r.ok(uBanners, "PUT", p, map[string]any{"name": "offer", "version": v, "stay_full_cycle": false, "lifetime_minutes": 30})
}

func TestACampaignCannotCutABannerShorterThanItsOwnStay(t *testing.T) {
	r := bannerRig(t)
	id, v := r.newBanner("offer")
	r.ok(uBanners, "PUT", path("/api/banners/%d", id), map[string]any{"name": "offer", "version": v, "stay_full_cycle": false, "lifetime_minutes": 45})
	r.refused(uBanners, "POST", "/api/campaigns", map[string]any{"name": "c", "banners": []int{id}, "chats": []int{-100}, "delete_after_minutes": 30}, 400, "invalid")
	r.ok(uBanners, "POST", "/api/campaigns", map[string]any{"name": "c", "banners": []int{id}, "chats": []int{-100}, "delete_after_minutes": 60})
}

func TestThePremiumCheckNeedsTheBannerPermissionAndSaysWhatItFound(t *testing.T) {
	r := bannerRig(t)
	chk := &fakeChecker{res: premium.Result{Capable: true, Chat: -100, CheckedAt: r.now}}
	r.refused(uChannels, "GET", "/api/premium", nil, 403, "")
	r.refused(uBanners, "POST", "/api/premium/check", map[string]any{"chat_id": -100}, 503, "unavailable")
	r.h.Premium = chk
	r.refused(uChannels, "POST", "/api/premium/check", map[string]any{"chat_id": -100}, 403, "")

	if got := r.ok(uBanners, "GET", "/api/premium", nil)["premium"].(map[string]any); got["checked"] != false {
		t.Fatal("never checked:", got)
	}
	out := r.ok(uBanners, "POST", "/api/premium/check", map[string]any{"chat_id": -100})["premium"].(map[string]any)
	if out["capable"] != true || out["checked"] != true || out["chat_id"].(float64) != -100 || len(chk.got) != 1 {
		t.Fatal(out)
	}
	if err := r.w.Store.SavePremium(context.Background(), false, -100, r.now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := r.ok(uBanners, "GET", "/api/premium", nil)["premium"].(map[string]any); got["capable"] != false || got["checked"] != true {
		t.Fatal("the stored verdict is what the panel reads:", got)
	}
	chk.err = premium.ErrChannel
	r.refused(uBanners, "POST", "/api/premium/check", map[string]any{"chat_id": -100}, 400, "channel_unusable")
	chk.err = errors.New("telegram is down")
	r.refused(uBanners, "POST", "/api/premium/check", map[string]any{"chat_id": -100}, 502, "telegram")
}

func TestARunningCampaignTheBudgetRefusedCarriesItsReason(t *testing.T) {
	r := bannerRig(t)
	id, _ := r.newBanner("offer")
	c := r.ok(uBanners, "POST", "/api/campaigns", map[string]any{"name": "c", "banners": []int{id}, "chats": []int{-100}})["campaign"].(map[string]any)
	cid := int32(c["id"].(float64))
	r.h.Refused = fakeRefusals{cid: "repeats in 40 channels need 400 calls a minute"}
	p := path("/api/campaigns/%d", cid)
	if got := r.ok(uBanners, "GET", p, nil)["campaign"].(map[string]any); got["refusal"] != nil {
		t.Fatal("a campaign that does not run is not refused:", got)
	}
	run := r.ok(uBanners, "POST", p+"/resume", map[string]any{"version": c["version"]})["campaign"].(map[string]any)
	if run["refusal"] == nil || run["refusal"] == "" {
		t.Fatal("the reason must reach the panel:", run)
	}
}
