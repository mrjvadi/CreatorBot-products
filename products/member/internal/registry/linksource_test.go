package registry_test

import (
	"testing"

	"github.com/mrjvadi/products/kit/joinlink"
	"github.com/mrjvadi/products/member/internal/settings"
)

func TestANewChannelStartsWithTheOwnersDefaultSource(t *testing.T) {
	for value, want := range map[string]struct {
		source joinlink.Source
		links  int
	}{"": {joinlink.Bot, 1}, "1": {joinlink.Bot, 1}, "0": {joinlink.Own, 0}} {
		r := setup(t)
		if err := r.st.SetSetting(t.Context(), settings.KeyAutoLink, value); err != nil {
			t.Fatal(err)
		}
		r.reg.OnMyChatMember(t.Context(), promoted(2, "administrator", true))
		c, err := r.st.Channel(t.Context(), chat)
		if err != nil || c.LinkSource != want.source || c.LinkLegacy || r.tg.links != want.links {
			t.Errorf("%q: %+v, links %d, %v", value, c, r.tg.links, err)
		}
	}
}

func TestAnAdminsOwnLinkIsNeverReplacedByTheBot(t *testing.T) {
	r := setup(t)
	_ = r.st.SetSetting(t.Context(), settings.KeyAutoLink, "0")
	r.reg.OnMyChatMember(t.Context(), promoted(2, "administrator", true))
	_ = r.st.SetSetting(t.Context(), settings.KeyAutoLink, "1")
	r.reg.OnMyChatMember(t.Context(), promoted(2, "member", false))
	r.reg.OnMyChatMember(t.Context(), promoted(2, "administrator", true)) // recovery
	if c, _ := r.st.Channel(t.Context(), chat); c.InviteURL != "" || r.tg.links != 0 {
		t.Fatal(c, r.tg.links)
	}
}

func TestWithNoticesOffNobodyHearsOfALoss(t *testing.T) {
	r := setup(t)
	r.reg.OnMyChatMember(t.Context(), promoted(2, "administrator", true))
	sent := len(r.out.all)
	if err := r.st.SetSetting(t.Context(), settings.KeyNotify, "0"); err != nil {
		t.Fatal(err)
	}
	r.reg.OnMyChatMember(t.Context(), promoted(2, "member", false))
	if len(r.out.all) != sent {
		t.Fatal(r.out.all[sent:])
	}
}
