package bot_test

import (
	"context"
	"sort"
	"strings"
	"testing"

	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/bot/ui/uitest"
	"github.com/mrjvadi/products/uploader/internal/code"
)

// Integration of the three work packages (UX redesign): the wires between A,
// B and C, and the check that no button in any screen leads nowhere.

func init() {
	// The like and dislike buttons under a delivered file (👍 👎 are in the
	// shared icon table). Their message is the delivery's, not a title page.
	RegisterFlow(Flow{Section: secC, Name: "لایک و دیسلایک زیر فایل", Opts: uitest.Opts{NavExempt: true, NoTitle: true}, Run: func(t *testing.T, h *Harness) {
		h.cleanLocks(t)
		h.set(t, map[string]string{"buttons.like": "1", "buttons.count": "1"})
		h.seedCode(t, "abc", "", func(c *code.Code) {})
		h.tg.reset()
		h.Say(user, "abc")
		h.Press(user, "vu:abc")
		h.Press(user, "vd:abc")
	}})
}

// TestEveryButtonOfEveryScreenHasAHandler collects the callback data of every
// button the flows made, and presses each one on the rig the flow ran on. A
// route must claim it (prefix), and the press must not be the stale answer: it
// must draw something or say something.
func TestEveryButtonOfEveryScreenHasAHandler(t *testing.T) {
	if len(flowRegistry) == 0 {
		t.Skip("no flows registered")
	}
	routed := map[string]bool{}
	for _, p := range bot.CallbackPrefixes() {
		routed[p] = true
	}
	seen := map[string]bool{}
	for _, f := range flowRegistry {
		t.Run(f.Section+"/"+f.Name, func(t *testing.T) {
			h := newHarness(t)
			f.Run(t, h)
			type btn struct {
				chat int64
				data string
			}
			var all []btn
			for _, s := range h.Shots() {
				if s.KB == nil {
					continue
				}
				for _, row := range s.KB.InlineKeyboard {
					for _, b := range row {
						if b.CallbackData != "" {
							all = append(all, btn{s.Chat, b.CallbackData})
						}
					}
				}
			}
			done := map[btn]bool{}
			for _, b := range all {
				if done[b] {
					continue
				}
				done[b] = true
				i := strings.IndexByte(b.data, ':')
				if i < 0 || !routed[b.data[:i+1]] {
					t.Errorf("button %q has no route", b.data)
					continue
				}
				if seen[b.data] && strings.HasPrefix(b.data, "in:") {
					continue
				}
				seen[b.data] = true
				h.tg.mu.Lock()
				nOut, nAns := len(h.tg.out), len(h.tg.answers)
				h.tg.mu.Unlock()
				h.Press(b.chat, b.data)
				h.tg.mu.Lock()
				outs := len(h.tg.out) - nOut
				var ans []answered
				if len(h.tg.answers) > nAns {
					ans = h.tg.answers[nAns:]
				}
				h.tg.mu.Unlock()
				stale, said := false, false
				for _, a := range ans {
					stale = stale || a.text == ui.StaleToast
					said = said || a.text != ""
				}
				// u:s and u:sp stay silent when the renter has switched the
				// button off after the screen was made (a flow does exactly that).
				if b.data == "u:s" || b.data == "u:sp" {
					continue
				}
				if stale || (outs == 0 && !said) {
					t.Errorf("button %q (chat %d) leads nowhere: stale=%v new messages=%d answers=%+v", b.data, b.chat, stale, outs, ans)
				}
			}
		})
	}
	var keys []string
	for k := range seen {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	t.Logf("%d distinct callback data pressed", len(keys))
}

// /text and /welcome with no arguments open package C's editor, not a list.
func TestTextAndWelcomeWithoutArgumentsOpenTheEditor(t *testing.T) {
	r := setup(t)
	r.say(owner, "/text")
	lastIs(t, r, "<b>✏️ متن‌ها</b>")
	r.say(owner, "/welcome")
	lastIs(t, r, "<b>✏️ ")
	if strings.Contains(r.tg.last().text, "استفاده:") {
		t.Fatalf("usage text: %q", r.tg.last().text)
	}
}

// /cancel in the middle of an upload that has files is the «لغو» button: it
// asks, and only «بله» deletes the draft.
func TestCancelDuringAnUploadWithFilesAsksThenDeletesTheDraft(t *testing.T) {
	r := setup(t)
	r.press(owner, "n:go")
	r.sendDoc(owner, "F1")
	id := bDraftID(t, r)
	r.say(owner, "/cancel")
	l := r.tg.last()
	if !strings.Contains(l.text, "لغو آپلود") {
		t.Fatalf("/cancel must ask first: %q", l.text)
	}
	if _, err := r.st.Code(context.Background(), code.ID(id)); err != nil {
		t.Fatal("the draft was deleted without asking")
	}
	r.press(owner, "n:noy:"+id)
	if _, err := r.st.Code(context.Background(), code.ID(id)); err == nil {
		t.Fatal("the draft must be gone after the yes")
	}
}

// A user's /start and /help, and the buttons «a:h» and «a:help», are package
// C's home and help; an admin gets package A's.
func TestUserAndAdminHomeAndHelpUseOneHook(t *testing.T) {
	r := setup(t)
	r.say(user, "/start")
	if strings.Contains(r.tg.last().text, "مدیریت ربات") {
		t.Fatalf("a user got the admin home: %q", r.tg.last().text)
	}
	r.tg.reset()
	r.press(user, "a:h")
	if len(r.tg.out) == 0 {
		t.Fatal("a:h pressed by a user showed nothing")
	}
	r.press(user, "a:help")
	r.say(owner, "/help")
	lastIs(t, r, "<b>❓ راهنمای مدیر</b>")
	r.say(owner, "/help now")
	lastIs(t, r, "<b>❓ راهنمای مدیر</b>")
	r.say(owner, "/start")
	lastIs(t, r, "<b>🏠 مدیریت ربات</b>")
}
