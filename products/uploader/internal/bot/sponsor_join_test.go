package bot_test

import (
	"testing"

	"github.com/mrjvadi/products/uploader/internal/sponsor"
)

// LAW-ADS-LINK-01: a shared-link slot shows a callback button, not the URL.
// The click records the intent for the clicking user first; only then is
// the campaign's one link shown. A forged callback for another campaign
// records nothing and shows no link.
func TestASharedLinkSlotRecordsTheClickIntentBeforeShowingTheLink(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.sp.slots = []sponsor.Slot{{ChatID: -9, JoinURL: "https://t.me/+shared", Title: "Sponsor",
		SharedLink: true, CampaignID: 7}}

	r.say(user, "abc")
	btn := r.tg.last().kb.InlineKeyboard[0][0]
	if btn.URL != "" || btn.CallbackData != "sj:7:-9" {
		t.Fatalf("the shared link must not be shown before the click: %+v", btn)
	}
	if len(r.reports.intents) != 0 {
		t.Fatalf("showing the slot created an intent: %+v", r.reports.intents)
	}

	r.press(user, "sj:8:-9") // another campaign: forged or stale
	if len(r.reports.intents) != 0 {
		t.Fatalf("a forged click recorded an intent: %+v", r.reports.intents)
	}

	r.tg.reset()
	r.press(user, btn.CallbackData)
	if len(r.reports.intents) != 1 {
		t.Fatalf("intents %+v", r.reports.intents)
	}
	in := r.reports.intents[0]
	if in.Instance != "inst_bot" || in.CampaignID != 7 || in.ChatID != -9 || in.UserID != user || in.Nonce == "" {
		t.Fatalf("intent %+v", in)
	}
	last := r.tg.last()
	if last.kb == nil || last.kb.InlineKeyboard[0][0].URL != "https://t.me/+shared" {
		t.Fatalf("after the click the shared link is shown: %+v", last.kb)
	}
}
