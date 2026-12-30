package switches

import (
	"testing"

	"github.com/mrjvadi/products/kit/features"
)

// What a running bot had before there were switches is what it has after.
func TestNothingChangesForABotThatTouchedNoSwitch(t *testing.T) {
	if err := Catalogue.Check(); err != nil {
		t.Fatal(err)
	}
	fresh := Catalogue.Read(nil)
	for _, f := range Catalogue {
		if f.Fa == "" || f.HelpFa == "" || f.Group == "" {
			t.Errorf("%s has no words", f.Key)
		}
		// Off by default is exactly what was off before: opt-in settings.
		optIn := map[string]bool{Menu: true, AutoGroup: true, UserUploads: true, Signature: true, RemoveLinks: true,
			Likes: true, FileReport: true, Resend: true, DownloadCount: true, SharedArchive: true,
			Discounts: true, Referral: true,
			// the payment engine's new capabilities
			"pay_online": true, "pay_sms": true, "pay_auto_approve": true}
		if fresh.Own(f.Key) == optIn[f.Key] {
			t.Errorf("%s: default %v", f.Key, fresh.Own(f.Key))
		}
	}
}

func TestOldSettingsAreTheSwitches(t *testing.T) {
	set := Catalogue.Read(map[string]string{
		SettingPaused: "1", "warn.off": "1", "locks.leave_notice": "0", "buttons.like": "1", "inline.on": "0",
		"signature_on": "1", "spam.delay_s": "0",
	})
	for key, want := range map[string]bool{Bot: false, WarnNotice: false, LeaveNotice: false, Likes: true,
		InlineSearch: false, Signature: true, RateLimit: false} {
		if set.Own(key) != want {
			t.Errorf("%s: %v", key, set.Own(key))
		}
	}
}

func TestSwitchingTheThrottleOffRemembersItsDelay(t *testing.T) {
	f, _ := Catalogue.Find(RateLimit)
	off := f.Backing.Writes(map[string]string{"spam.delay_s": "20"}, features.ValueOff)
	rows := map[string]string{}
	for _, w := range off {
		rows[w.Key] = w.Value
	}
	for _, w := range f.Backing.Writes(rows, features.ValueOn) {
		rows[w.Key] = w.Value
	}
	if rows["spam.delay_s"] != "20" {
		t.Fatal(rows)
	}
}

func TestAChildIsOffWithItsParent(t *testing.T) {
	set := Catalogue.Read(map[string]string{features.Prefix + Lock: "0"})
	if set.On(JoinRequests) || !set.Own(JoinRequests) || set.On(LeaveNotice) || set.On(MemberBot) {
		t.Fatal("a part of the forced join works while it is off")
	}
}
