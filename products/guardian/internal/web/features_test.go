package web_test

import (
	"context"
	"errors"
	"strconv"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/joinlink"
)

func TestTheFeaturesPageNeedsTheTextsPermissionAndFlagsWhatIsOff(t *testing.T) {
	r := setup(t)
	r.ok(ownerU, "PUT", "/api/admins/7", map[string]any{"perms": map[string]bool{"stats": true}})
	if code, _ := r.status(7, "PUT", "/api/features/lock", map[string]any{"value": "0"}); code != 403 {
		t.Fatal(code)
	}
	if code, _ := r.status(7, "GET", "/api/features", nil); code != 403 {
		t.Fatal(code)
	}
	if n := len(r.ok(ownerU, "GET", "/api/features", nil)["items"].([]any)); n != 23 {
		t.Fatal(n)
	}
	for _, key := range []string{"lock", "stats"} {
		r.ok(ownerU, "PUT", "/api/features/"+key, map[string]any{"value": "0"})
	}
	if r.ok(ownerU, "GET", "/api/locks", nil)["off"] != true || r.ok(ownerU, "GET", "/api/stats", nil)["off"] != true {
		t.Fatal("the pages must say the feature is off")
	}
}

// lockOf adds a lock and returns its path.
func (r *rig) lockOf(body map[string]any) (map[string]any, string) {
	r.t.Helper()
	l := r.ok(ownerU, "POST", "/api/locks", body)["lock"].(map[string]any)
	return l, "/api/locks/" + strconv.FormatInt(int64(l["id"].(float64)), 10)
}

func (r *rig) stored(chat int64) (url, source string) {
	r.t.Helper()
	ls, err := r.st.Locks(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	for _, l := range ls {
		if l.ChatID == chat {
			return l.URL, string(l.Source)
		}
	}
	r.t.Fatal("no lock")
	return "", ""
}

// restricted is a Telegram where the bot may not invite, or fails to.
type restricted struct {
	fakeMsg
	noRight bool
	down    *bool
}

func (m restricted) GetChatMember(ctx context.Context, chat, user int64) (tg.ChatMember, error) {
	cm, err := m.fakeMsg.GetChatMember(ctx, chat, user)
	if m.noRight {
		cm.Status, cm.CanInviteUsers = "administrator", false
	}
	return cm, err
}

func (m restricted) CreateChatInviteLink(ctx context.Context, chat int64, o tg.InviteLinkOpts) (tg.ChatInviteLink, error) {
	if m.down != nil && *m.down {
		return tg.ChatInviteLink{}, errors.New("flood")
	}
	return m.fakeMsg.CreateChatInviteLink(ctx, chat, o)
}

func TestWithoutTheInviteRightAPublicChatGetsItsAddressAndAPrivateOneIsRefused(t *testing.T) {
	r := setup(t)
	r.tg.Messenger = restricted{fakeMsg: r.msg, noRight: true}
	out := r.ok(ownerU, "POST", "/api/locks", map[string]any{"ref": "@pubchan", "source": "bot"})
	if out["public"] != true || out["lock"].(map[string]any)["url"] != "https://t.me/pubchan" {
		t.Fatal(out)
	}
	if code, e := r.status(ownerU, "POST", "/api/locks", map[string]any{"ref": "-1002", "source": "bot"}); code != 400 || e != "no_invite_right" {
		t.Fatal(code, e)
	}
}

func TestAnOwnLinkIsCheckedAndSourcesSwitchBothWays(t *testing.T) {
	r := setup(t)
	for url, want := range map[string]string{"": "link_required", "http://t.me/+AbCd12345": "bad_link",
		"https://example.com/+AbCd12345": "bad_link", "https://t.me/otherchan": "other_chat"} {
		if code, e := r.status(ownerU, "POST", "/api/locks", map[string]any{"ref": "@pubchan", "source": "own", "url": url}); code != 400 || e != want {
			t.Errorf("%q: %d %s, want %s", url, code, e, want)
		}
	}
	_, path := r.lockOf(map[string]any{"ref": "@pubchan", "source": "own", "url": "https://t.me/pubchan"})
	down := true
	r.tg.Messenger = restricted{fakeMsg: r.msg, down: &down}
	if code, e := r.status(ownerU, "PATCH", path, map[string]any{"source": "bot"}); code != 400 || e != "telegram_link" {
		t.Fatal(code, e)
	}
	if url, source := r.stored(-1001); url != "https://t.me/pubchan" || source != "own" {
		t.Fatal("a Telegram failure must keep the old link", url, source)
	}
	down = false
	r.ok(ownerU, "PATCH", path, map[string]any{"source": "bot"})
	if url, source := r.stored(-1001); url != "https://t.me/+invite1001" || source != "bot" {
		t.Fatal(url, source)
	}
	down = true
	if code, _ := r.status(ownerU, "PATCH", path, map[string]any{"renew": true}); code != 400 {
		t.Fatal("renewing asks Telegram", code)
	}
	r.ok(ownerU, "PATCH", path, map[string]any{"source": "bot", "title": "Kept"}) // no new link wanted
	if code, e := r.status(ownerU, "PATCH", path, map[string]any{"source": "own", "url": ""}); code != 400 || e != "link_required" {
		t.Fatal(code, e)
	}
	r.ok(ownerU, "PATCH", path, map[string]any{"source": "own", "url": "https://t.me/+mine12345"})
	if url, source := r.stored(-1001); url != "https://t.me/+mine12345" || source != "own" {
		t.Fatal(url, source)
	}
}

func TestALockFromBeforeSourcesIsUntouchedByAnUnrelatedEdit(t *testing.T) {
	r := setup(t)
	old, err := r.st.AddLock(context.Background(), -1001, "Old", own("https://example.org/join"))
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/locks/" + strconv.FormatInt(old.ID, 10)
	r.ok(ownerU, "PATCH", path, map[string]any{"title": "New", "url": "https://example.org/join"})
	if url, source := r.stored(-1001); url != "https://example.org/join" || source != "own" {
		t.Fatal(url, source)
	}
}

func own(url string) joinlink.State { return joinlink.State{Source: joinlink.Own, URL: url} }

func TestWithConnectionsOffNothingNewIsPaired(t *testing.T) {
	r := setup(t)
	r.ok(ownerU, "PUT", "/api/features/connected_bots", map[string]any{"value": "0"})
	if code, _ := r.status(ownerU, "POST", "/api/links", map[string]any{}); code != 403 {
		t.Fatal("a new pairing was accepted", code)
	}
	r.ok(ownerU, "GET", "/api/links", nil)
}
