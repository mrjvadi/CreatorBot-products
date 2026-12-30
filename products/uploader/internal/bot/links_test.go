package bot_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/codelink"
	"github.com/mrjvadi/products/uploader/internal/gate"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

const (
	secretSlug  = "secretfilm"
	secretTitle = "Secret Title"
)

func (r *rig) secretCode(t *testing.T, mod func(*code.Code)) code.Code {
	t.Helper()
	c, err := code.New("csecret", secretSlug, secretTitle, owner, r.now)
	if err != nil {
		t.Fatal(err)
	}
	c, err = c.WithItem(code.Item{Kind: code.KindDocument, FileID: "F1", FileUniqueID: "U1", TokenFingerprint: fp}, r.now)
	if err != nil {
		t.Fatal(err)
	}
	if mod != nil {
		mod(&c)
	}
	if err := r.st.SaveCode(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	return c
}

func (r *rig) link(t *testing.T, c code.Code, l codelink.Link) codelink.Link {
	t.Helper()
	l.CodeID = c.ID
	if l.Name == "" {
		l.Name = "first channel"
	}
	out, err := r.st.CreateLink(context.Background(), l)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (r *rig) linkStats(t *testing.T, c code.Code, id int64) codelink.Stats {
	t.Helper()
	all, err := r.st.LinkStats(context.Background(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	return all[id]
}

func (r *rig) off(t *testing.T, c code.Code, l codelink.Link) {
	t.Helper()
	no := false
	if _, err := r.st.PatchLink(context.Background(), c.ID, l.ID, store.LinkPatch{Active: &no}); err != nil {
		t.Fatal(err)
	}
}

// deadLink checks the last answer is a link dead end that names nothing.
func (r *rig) deadLink(t *testing.T, want string) {
	t.Helper()
	got := r.tg.last().text
	if !strings.Contains(got, want) {
		t.Fatalf("answer %q does not say %q", got, want)
	}
	if strings.Contains(r.allText(), secretTitle) || strings.Contains(r.allText(), secretSlug) {
		t.Fatalf("a dead link names the code: %q", r.allText())
	}
}

func (r *rig) dataWith(prefix string) []string {
	var out []string
	for _, s := range r.sentTo(user) {
		if s.kb == nil {
			continue
		}
		for _, row := range s.kb.InlineKeyboard {
			for _, b := range row {
				if strings.HasPrefix(b.CallbackData, prefix) {
					out = append(out, b.CallbackData)
				}
			}
		}
	}
	return out
}

func TestALinkDeliversAndCountsWhileTheCodesOwnLinkKeepsWorking(t *testing.T) {
	r := setup(t)
	c := r.secretCode(t, nil)
	l := r.link(t, c, codelink.Link{})
	r.say(user, "/start "+l.Payload)
	r.say(user, "/start "+l.Payload)
	r.say(43, "/start "+secretSlug)
	if n := len(r.tg.files()); n != 3 {
		t.Fatalf("files sent: %d", n)
	}
	if st := r.linkStats(t, c, l.ID); st != (codelink.Stats{Opened: 1, Received: 1, Downloads: 2, Taken: 1}) {
		t.Fatalf("stats %+v", st)
	}
}

func TestADeadLinkSaysSoAndNeverNamesTheCode(t *testing.T) {
	r := setup(t)
	c := r.secretCode(t, nil)
	off := r.link(t, c, codelink.Link{Name: "off"})
	r.off(t, c, off)
	gone := r.link(t, c, codelink.Link{Name: "expired", ExpiresAt: r.now.Add(-time.Second)})
	full := r.link(t, c, codelink.Link{Name: "full", MaxPeople: 1})
	r.say(44, "/start "+full.Payload)
	r.tg.reset()

	r.say(user, "/start "+off.Payload)
	r.deadLink(t, "غیرفعال")
	r.say(user, "/start "+gone.Payload)
	r.deadLink(t, "مهلت")
	r.say(user, "/start "+full.Payload)
	r.deadLink(t, "ظرفیت")
	if len(r.tg.files()) != 0 {
		t.Fatal("a dead link delivered")
	}
	r.say(44, "/start "+full.Payload) // already counted: still served
	if len(r.tg.files()) != 1 {
		t.Fatal("a counted person was refused")
	}
}

func TestAPersonWhoMustJoinFirstIsStillCountedForTheirLink(t *testing.T) {
	r := setup(t)
	c := r.secretCode(t, func(c *code.Code) { c.Gates.RequireMembership = []int64{-500} })
	if err := r.st.SetSetting(context.Background(), "lock.-500", "Channel\nhttps://t.me/ch"); err != nil {
		t.Fatal(err)
	}
	l := r.link(t, c, codelink.Link{})
	r.say(user, "/start "+l.Payload)
	if got := r.dataWith("check:"); len(got) != 1 || got[0] != "check:"+l.Payload {
		t.Fatalf("the join button carries %v", got)
	}
	if st := r.linkStats(t, c, l.ID); st.Opened != 1 || st.Received != 0 || st.Taken != 0 {
		t.Fatalf("before joining: %+v", st)
	}
	r.tg.members[-500] = map[int64]string{user: "member"}
	r.press(user, "check:"+l.Payload)
	if st := r.linkStats(t, c, l.ID); st.Received != 1 || st.Downloads != 1 {
		t.Fatalf("after joining: %+v", st)
	}
}

func TestALinkRevokedMidwayStopsAtEveryLaterStep(t *testing.T) {
	r := setup(t)
	hash, err := gate.HashPassword("1234")
	if err != nil {
		t.Fatal(err)
	}
	c := r.secretCode(t, func(c *code.Code) { c.Gates.PasswordHash = hash })

	waiting := r.link(t, c, codelink.Link{Name: "password"})
	r.say(user, "/start "+waiting.Payload)
	r.off(t, c, waiting)
	r.say(user, "1234")
	if len(r.tg.files()) != 0 {
		t.Fatal("delivered through a link revoked during the password wait")
	}
	if !strings.Contains(r.tg.last().text, "غیرفعال") {
		t.Fatalf("answer %q", r.tg.last().text)
	}

	open := r.secretCode(t, nil)
	again := r.link(t, open, codelink.Link{Name: "again"})
	r.say(user, "/start "+again.Payload)
	r.off(t, open, again)
	for _, data := range []string{"rs:", "dl:", "pay:g:", "check:"} {
		r.press(user, data+again.Payload)
	}
	if n := len(r.tg.files()); n != 1 {
		t.Fatalf("a revoked link delivered again: %d files", n)
	}
}

func TestOnlyThroughNamedLinksClosesTheCodesOwnLink(t *testing.T) {
	r := setup(t)
	c := r.secretCode(t, nil)
	l := r.link(t, c, codelink.Link{})
	if err := r.st.SetNamedLinksOnly(context.Background(), c.ID, true); err != nil {
		t.Fatal(err)
	}
	r.say(user, "/start "+secretSlug)
	r.say(user, secretSlug)
	r.press(user, "dl:"+secretSlug)
	r.press(user, "check:"+secretSlug)
	if len(r.tg.files()) != 0 || strings.Contains(r.allText(), secretTitle) {
		t.Fatalf("the own link still works: %q", r.allText())
	}
	if got, err := r.st.Search(context.Background(), "Secret", 10); err != nil || len(got) != 0 {
		t.Fatalf("still listed: %v %v", got, err)
	}
	r.say(user, "/start "+l.Payload)
	r.say(owner, "/start "+secretSlug) // the renter previews it
	if n := len(r.tg.files()); n != 2 {
		t.Fatalf("files %d", n)
	}
}

func TestSendAgainAfterAutoDeleteGoesBackThroughTheLink(t *testing.T) {
	r := setup(t)
	c := r.secretCode(t, func(c *code.Code) { c.Gates.AutoDeleteAfter = time.Second })
	l := r.link(t, c, codelink.Link{})
	if err := r.st.SetSetting(context.Background(), texts.KeyResend, "1"); err != nil {
		t.Fatal(err)
	}
	r.say(user, "/start "+l.Payload)
	resend := r.dataWith("rs:")
	if len(resend) != 1 || resend[0] != "rs:"+l.Payload {
		t.Fatalf("send again carries %v", resend)
	}
	r.press(user, resend[0])
	if st := r.linkStats(t, c, l.ID); st.Received != 1 || st.Downloads != 2 {
		t.Fatalf("stats %+v", st)
	}
}

func TestAFailedSendGivesTheLinksPlaceBack(t *testing.T) {
	r := setup(t)
	c := r.secretCode(t, nil)
	l := r.link(t, c, codelink.Link{MaxPeople: 1})
	r.tg.fileErr = &tg.APIError{Code: 500, Description: "Internal Server Error"}
	r.say(user, "/start "+l.Payload)
	r.tg.fileErr = nil
	if st := r.linkStats(t, c, l.ID); st.Taken != 0 || st.Received != 0 {
		t.Fatalf("the place was not given back: %+v", st)
	}
	r.say(43, "/start "+l.Payload)
	if len(r.tg.files()) != 1 {
		t.Fatal("the next person did not get the place")
	}
}

func TestAnUnknownPayloadShapedStringIsOnlyNotFound(t *testing.T) {
	r := setup(t)
	r.say(user, "/start abcdefghijklmnop")
	if len(r.tg.files()) != 0 || r.tg.last().text == "" {
		t.Fatalf("got %+v", r.tg.last())
	}
}

func TestAnAdminMakesAndSwitchesALinkInTheBot(t *testing.T) {
	r := setup(t)
	c := r.secretCode(t, nil)
	r.press(owner, "ln:a:csecret")
	r.say(owner, "کانال اول")
	links, err := r.st.CodeLinks(context.Background(), c.ID)
	if err != nil || len(links) != 1 || links[0].Name != "کانال اول" {
		t.Fatalf("%+v %v", links, err)
	}
	id := "ln:t:csecret:" + itoa(links[0].ID)
	r.press(user, id) // a stranger changes nothing
	if l, _ := r.st.Link(context.Background(), links[0].ID); !l.Active {
		t.Fatal("a non-admin switched a link")
	}
	r.press(owner, id)
	if l, _ := r.st.Link(context.Background(), links[0].ID); l.Active {
		t.Fatal("not switched off")
	}
	r.press(owner, "ln:n:csecret") // asks first
	if only, _ := r.st.NamedLinksOnly(context.Background(), c.ID); only {
		t.Fatal("closed without asking")
	}
	r.press(owner, "ln:n:csecret:y")
	if only, _ := r.st.NamedLinksOnly(context.Background(), c.ID); !only {
		t.Fatal("not closed")
	}
}
