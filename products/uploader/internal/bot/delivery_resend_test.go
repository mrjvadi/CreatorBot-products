package bot_test

import (
	"slices"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

const resendGone = "فایل حذف شد؛ برای دریافت دوباره دکمه را بزنید"

// sweep runs exactly one auto-delete pass. A short-lived RunAutoDelete made
// the store calls race their own deadline on a busy machine.
func (r *rig) sweep() { r.bot.RunOneAutoDelete(timeoutCtx(10 * time.Second)) }

func (r *rig) due(t *testing.T) {
	t.Helper()
	backdate(t, "update deliveries set delivered_at = now() - interval '31 seconds'")
}

func (r *rig) resendNotices() int {
	r.tg.mu.Lock()
	defer r.tg.mu.Unlock()
	n := 0
	for _, o := range r.tg.out {
		if o.text == resendGone && o.kb != nil && o.kb.InlineKeyboard[0][0].CallbackData == "rs:abc" {
			n++
		}
	}
	return n
}

func (r *rig) deliveredWithTimer(t *testing.T, kv map[string]string) {
	t.Helper()
	r.build(t, "abc")
	r.say(owner, "/autodel abc 30")
	r.set(t, kv)
	r.tg.reset()
	r.say(user, "abc")
}

func TestPassingTheJoinWallDeletesItBeforeTheFilesAndFailingDoesNot(t *testing.T) {
	r, _ := setupLocks(t)
	r.build(t, "abc")
	r.say(owner, "/gl add @mychannel")
	r.say(user, "abc")

	r.press(user, "check:abc") // still outside: the wall is updated, not removed
	if len(r.tg.deleted) != 0 || len(r.tg.files()) != 0 {
		t.Fatalf("still outside: deleted %v files %v", r.tg.deleted, r.tg.files())
	}
	r.tg.members[-100][user] = "member"
	r.press(user, "check:abc")
	if !slices.Contains(r.tg.deleted, 7) || len(r.tg.files()) != 1 {
		t.Fatalf("passed: deleted %v files %v", r.tg.deleted, r.tg.files())
	}
}

func TestWithResendOnAutoDeleteNeverRemovesTheMessageThatCarriesTheButton(t *testing.T) {
	r, _ := setupD(t)
	r.deliveredWithTimer(t, map[string]string{"buttons.resend": "1"})
	carrier := r.tg.nextID // the button message is the last one sent
	if !hasPrefixIn(r.lastKB(), "rs:abc") {
		t.Fatalf("the button must be under the file: %v", r.lastKB())
	}
	r.due(t)
	r.sweep()
	if len(r.tg.deleted) != 2 || slices.Contains(r.tg.deleted, carrier) {
		t.Fatalf("only the file and the timer notice may go: %v (carrier %d)", r.tg.deleted, carrier)
	}
	if r.resendNotices() != 0 {
		t.Fatal("the button still has its own message; no notice is needed")
	}
}

func TestWhenNoMessageCarriesTheButtonOneNoticeWithItIsPostedAfterTheFileIsDeleted(t *testing.T) {
	r, _ := setupD(t)
	r.deliveredWithTimer(t, map[string]string{"buttons.resend": "1"})
	backdate(t, "update deliveries set carrier_ids = '{}'") // the button was on a file itself
	r.due(t)
	r.sweep()
	if r.resendNotices() != 1 {
		t.Fatalf("one notice with the button: %+v", r.tg.last())
	}
	r.sweep()
	r.sweep()
	if r.resendNotices() != 1 {
		t.Fatal("the notice is at-most-once per delivery")
	}
}

func TestWithResendOffAutoDeleteRemovesEverythingAndPostsNoNotice(t *testing.T) {
	r, _ := setupD(t)
	r.deliveredWithTimer(t, map[string]string{"buttons.resend": "0", "buttons.like": "1"})
	r.due(t)
	r.sweep()
	if len(r.tg.deleted) != 3 || r.resendNotices() != 0 {
		t.Fatalf("file, timer notice and button message all go: %v", r.tg.deleted)
	}
}

func TestATransientDeleteErrorIsRetriedAndANotFoundOneIsDone(t *testing.T) {
	r, _ := setupD(t)
	r.deliveredWithTimer(t, map[string]string{"buttons.resend": "0"})
	flaky, gone := r.tg.nextID-1, r.tg.nextID // the file and the timer notice
	r.tg.deleteErr = map[int64]error{
		flaky: &tg.APIError{Code: 502, Description: "Bad Gateway"},
		gone:  &tg.APIError{Code: 400, Description: "Bad Request: message to delete not found"},
	}
	r.due(t)
	r.sweep()
	if slices.Contains(r.tg.deleted, flaky) {
		t.Fatalf("a failed delete cannot count as deleted: %v", r.tg.deleted)
	}
	before := len(r.tg.deleteTries)
	r.tg.deleteErr = nil
	r.sweep()
	if !slices.Contains(r.tg.deleted, flaky) {
		t.Fatalf("the transient failure must be retried: %v", r.tg.deleted)
	}
	if slices.Contains(r.tg.deleted, gone) || len(r.tg.deleteTries) != before+1 {
		t.Fatalf("not-found is done and never tried again: tries %v", r.tg.deleteTries)
	}
}

func TestTheDeadlineUsesTheDelayRecordedAtDeliveryNotTheCodesCurrentOne(t *testing.T) {
	r, _ := setupD(t)
	r.deliveredWithTimer(t, nil)
	r.say(owner, "/autodel abc 3600")
	r.due(t)
	r.sweep()
	if len(r.tg.deleted) == 0 {
		t.Fatal("the user was promised 30 seconds")
	}
}
