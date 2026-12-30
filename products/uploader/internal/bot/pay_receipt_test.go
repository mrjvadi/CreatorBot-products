package bot_test

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// startCardPayment walks the user to the point where the bot waits for the
// receipt, and returns the payment id as the admin buttons name it.
func startCardPayment(t *testing.T, r *rig) {
	t.Helper()
	r.build(t, "vip")
	r.sellMonthly(t)
	r.say(owner, "/paywall vip any")
	r.tg.reset()
	r.say(user, "vip")
	r.press(user, button(r.tg.last(), "pay:p:"))
	r.press(user, button(r.tg.last(), "pay:m:"))
	if !strings.Contains(r.tg.last().text, "عکس رسید") || strings.Contains(r.tg.last().text, "کد پیگیری") {
		t.Fatalf("the card instructions must ask for a photo, not a tracking code: %q", r.tg.last().text)
	}
	r.tg.reset()
}

func (r *rig) adminNotice(t *testing.T) sent {
	t.Helper()
	for _, o := range r.tg.out {
		if o.chat == owner && button(o, "pa:c:") != "" {
			return o
		}
	}
	t.Fatal("the admin was not asked")
	return sent{}
}

func TestCardPaymentWantsAPhotoNotText(t *testing.T) {
	r := paidRig(t, true)
	startCardPayment(t, r)

	// Text is refused with a clear hint, and the payment stays open.
	r.say(user, "TRACK-778899")
	if got := r.tg.last().text; !strings.Contains(got, "عکس رسید") {
		t.Fatalf("text should be refused with a hint about the photo: %q", got)
	}
	for _, o := range r.tg.out {
		if o.chat == owner {
			t.Fatalf("a typed reference reached the admin: %+v", o)
		}
	}

	// A photo is accepted: the largest size is stored, the admin gets the picture
	// with the decision buttons.
	r.sendPhoto(user, "RCPT-1", "uniq-1")
	if !strings.Contains(r.tg.last().text, "ثبت شد") {
		t.Fatalf("photo not accepted: %q", r.tg.last().text)
	}
	n := r.adminNotice(t)
	if n.media != "photo:RCPT-1" {
		t.Fatalf("the admin notice must carry the largest photo size, got %q", n.media)
	}
	if button(n, "pa:r:") == "" || !strings.Contains(n.text, "پرداخت تازه") {
		t.Fatalf("admin notice lost its buttons or caption: %+v", n)
	}
}

func TestCardPaymentAcceptsAnImageSentAsDocument(t *testing.T) {
	r := paidRig(t, true)
	startCardPayment(t, r)
	r.sendDoc(user, "RCPT-DOC")
	if !strings.Contains(r.tg.last().text, "ثبت شد") {
		t.Fatalf("document receipt not accepted: %q", r.tg.last().text)
	}
	if n := r.adminNotice(t); n.media != "document:RCPT-DOC" {
		t.Fatalf("admin notice media = %q", n.media)
	}
}

func TestTheSameReceiptPhotoIsNotAcceptedTwice(t *testing.T) {
	r := paidRig(t, true)
	startCardPayment(t, r)
	r.sendPhoto(user, "RCPT-1", "uniq-1")
	n := r.adminNotice(t)

	// Another payer forwards a copy of the same picture: a different file_id,
	// the same file_unique_id. While the first is live it is a duplicate.
	buy := func(who int64) {
		r.tg.reset()
		r.say(who, "vip")
		r.press(who, button(r.tg.last(), "pay:p:"))
		r.press(who, button(r.tg.last(), "pay:m:"))
	}
	buy(user + 1)
	r.sendPhoto(user+1, "COPY", "uniq-1")
	if got := r.tg.last().text; !strings.Contains(got, "قبلاً ثبت شده") {
		t.Fatalf("the same photo was accepted twice: %q", got)
	}
	r.sendPhoto(user+1, "FRESH", "uniq-2")
	if !strings.Contains(r.tg.last().text, "ثبت شد") {
		t.Fatalf("a different photo is fine: %q", r.tg.last().text)
	}

	// Once the first payment is rejected its picture is free again.
	r.press(owner, button(n, "pa:r:"))
	buy(user + 2)
	r.sendPhoto(user+2, "COPY2", "uniq-1")
	if !strings.Contains(r.tg.last().text, "ثبت شد") {
		t.Fatalf("a rejected receipt frees its picture: %q", r.tg.last().text)
	}
}

func TestDecisionEditsTheUsersAndEveryAdminsMessage(t *testing.T) {
	for _, how := range []string{"bot button on the photo", "panel (service)", "reject"} {
		t.Run(how, func(t *testing.T) {
			r := paidRig(t, true)
			startCardPayment(t, r)
			r.sendPhoto(user, "RCPT-1", "uniq-1")
			n := r.adminNotice(t)
			r.tg.mu.Lock()
			r.tg.edits = nil
			r.tg.mu.Unlock()
			r.tg.reset()

			switch how {
			case "bot button on the photo":
				r.pressOn(owner, n.id, button(n, "pa:c:"))
			case "panel (service)":
				id := idOf(button(n, "pa:c:"))
				if _, changed, err := lastPaySvc.Confirm(context.Background(), atoi64t(t, id), owner); err != nil || !changed {
					t.Fatalf("confirm: %v %v", changed, err)
				}
			case "reject":
				r.pressOn(owner, n.id, button(n, "pa:r:"))
			}

			approved := how != "reject"
			var userEdit, adminEdit *edited
			r.tg.mu.Lock()
			for i := range r.tg.edits {
				e := &r.tg.edits[i]
				switch e.chat {
				case user:
					userEdit = e
				case owner:
					adminEdit = e
				}
			}
			r.tg.mu.Unlock()
			if userEdit == nil || adminEdit == nil {
				t.Fatalf("the user's and the admin's messages must both be edited: %+v", r.tg.edits)
			}
			want := "پرداخت تأیید شد ✅"
			if !approved {
				want = "پرداخت رد شد ❌"
			}
			if !strings.Contains(userEdit.text, want) {
				t.Fatalf("the user's waiting message = %q, want %q", userEdit.text, want)
			}
			if !adminEdit.caption {
				t.Fatal("a photo notice must be edited with editMessageCaption")
			}
			if !strings.Contains(adminEdit.text, "توسط") || !strings.Contains(adminEdit.text, "tg://user?id=") || !strings.Contains(adminEdit.text, "پرداخت تازه") {
				t.Fatalf("the admin notice must show who decided and keep the details: %q", adminEdit.text)
			}
			if adminEdit.kb == nil || len(adminEdit.kb.InlineKeyboard) != 0 {
				t.Fatalf("the buttons must be removed: %+v", adminEdit.kb)
			}
			// Pressing the (now stale) button again changes nothing and edits nothing more.
			r.tg.mu.Lock()
			before := len(r.tg.edits)
			r.tg.mu.Unlock()
			r.pressOn(owner, n.id, button(n, "pa:c:"))
			r.tg.mu.Lock()
			after := len(r.tg.edits)
			r.tg.mu.Unlock()
			if after != before {
				t.Fatalf("a repeated press edited again (%d -> %d)", before, after)
			}
		})
	}
}

func TestAnEditThatFailsNeverBlocksTheDecision(t *testing.T) {
	r := paidRig(t, true)
	startCardPayment(t, r)
	r.sendPhoto(user, "RCPT-1", "uniq-1")
	n := r.adminNotice(t)
	r.tg.mu.Lock()
	r.tg.editErr = errors.New("Bad Request: message can't be edited")
	r.tg.mu.Unlock()
	r.pressOn(owner, n.id, button(n, "pa:c:"))
	// The subscription exists even though no message could be edited.
	r.tg.reset()
	r.say(user, "vip")
	if got := r.tg.files(); len(got) != 1 {
		t.Fatalf("the approval was blocked by a failed edit: %v / %q", got, r.tg.last().text)
	}
}

func TestLifetimePlanNeverExpiresAndIsShownAsSuch(t *testing.T) {
	r := paidRig(t, true)
	r.build(t, "vip")
	r.say(owner, "/plan add 90000 IRT همیشگی همیشه")
	if !strings.Contains(r.tg.last().text, "ساخته شد") {
		t.Fatalf("a lifetime plan (days 0 / «همیشگی») must be creatable: %q", r.tg.last().text)
	}
	r.say(owner, "/payset card 6037 9912 3456 7893 علی")
	r.say(owner, "/payset on card")
	r.say(owner, "/paywall vip any")
	r.tg.reset()
	r.say(user, "vip")
	planBtn := r.tg.last()
	if !strings.Contains(kbText(planBtn), "نامحدود / همیشگی") {
		t.Fatalf("the plan offer must say lifetime, got %q", kbText(planBtn))
	}
	r.press(user, button(planBtn, "pay:p:"))
	if !strings.Contains(r.tg.last().text, "نامحدود / همیشگی") {
		t.Fatalf("the plan page must say lifetime: %q", r.tg.last().text)
	}
	r.press(user, button(r.tg.last(), "pay:m:"))
	r.sendPhoto(user, "RCPT-L", "uniq-L")
	confirm := button(r.adminNotice(t), "pa:c:")
	r.tg.reset()
	r.press(owner, confirm)
	if !strings.Contains(r.tg.joined(), "نامحدود / همیشگی") {
		t.Fatalf("the confirmation must say lifetime: %q", r.tg.joined())
	}

	// Decades later the subscription still holds; /plans shows lifetime, not a date.
	*r.nowRef = r.now.AddDate(40, 0, 0)
	r.tg.reset()
	r.say(user, "vip")
	if got := r.tg.files(); len(got) != 1 {
		t.Fatalf("a lifetime subscription expired: %v", got)
	}
	r.tg.reset()
	r.say(user, "/plans")
	if !strings.Contains(r.tg.joined(), "نامحدود / همیشگی") {
		t.Fatalf("/plans must show lifetime: %q", r.tg.joined())
	}
}

func kbText(m sent) string {
	var b strings.Builder
	if m.kb != nil {
		for _, row := range m.kb.InlineKeyboard {
			for _, x := range row {
				b.WriteString(x.Text + "\n")
			}
		}
	}
	return b.String()
}

func (f *fakeTG) joined() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var b strings.Builder
	for _, o := range f.out {
		b.WriteString(o.text + "\n")
	}
	return b.String()
}
