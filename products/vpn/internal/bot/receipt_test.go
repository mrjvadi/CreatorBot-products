package bot_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/store/storetest"
)

func (r *rig) album(user int64, group string, ids ...string) {
	for _, id := range ids {
		r.upd++
		r.handle(tg.Update{UpdateID: r.upd, Message: &tg.Message{MessageID: r.upd, From: &tg.User{ID: user},
			Chat: tg.Chat{ID: user, Type: "private"}, MediaGroupID: group,
			Photo: []tg.FileRef{{FileID: id, FileUniqueID: id + "-u"}}}})
	}
}

// cardRig is a customer who opened the card screen.
func cardRig(t *testing.T) *rig {
	t.Helper()
	r := newRig(t)
	_ = r.st.SetSetting(context.Background(), "card_number", "6037997712345678")
	r.say(cust, "/start")
	r.press(cust, "b:l")
	r.press(cust, find(t, r.tg.last(cust), "b:p:"))
	r.press(cust, find(t, r.tg.last(cust), "b:c:"))
	r.press(cust, find(t, r.tg.last(cust), "y:c:"))
	return r
}

func (r *rig) receipts() []string {
	r.t.Helper()
	list, err := r.st.Payments(context.Background(), store.PaymentFilter{User: cust})
	if err != nil {
		r.t.Fatal(err)
	}
	var out []string
	for _, p := range list {
		if p.ReceiptFile != "" {
			out = append(out, p.ReceiptFile)
		}
	}
	return out
}

func TestAPictureOutsideThePaymentStepIsAskedAboutAndNotSentWithoutAYes(t *testing.T) {
	r := cardRig(t)
	r.press(cust, "h") // left the card screen
	r.photo(cust, "cat", "cat-u")
	asked := r.tg.last(cust)
	yes, no := find(t, asked, "rp:y:"), find(t, asked, "rp:n:")
	if len(r.receipts()) != 0 || r.tg.last(owner).kind == "file:cat" {
		t.Fatal("sent to the admins before a yes")
	}
	r.press(cust, no)
	r.press(cust, yes) // too late
	r.photo(cust, "cat2", "cat2-u")
	if got := find2(r.tg.last(cust), "rp:"); len(got) != 0 {
		t.Fatalf("asked again after a no: %v", got)
	}
	if len(r.receipts()) != 0 {
		t.Fatalf("a claim was made: %v", r.receipts())
	}

	// «فرستادن رسید» lets the next picture be asked about
	r.press(cust, "rp:r")
	r.photo(cust, "old", "old-u")
	stale := find(t, r.tg.last(cust), "rp:y:")
	r.photo(cust, "slip", "slip-u")
	fresh := find(t, r.tg.last(cust), "rp:y:")
	r.press(cust, stale)
	if len(r.receipts()) != 0 {
		t.Fatal("an old question sent a picture")
	}
	r.press(cust, fresh)
	if got := r.receipts(); len(got) != 1 || got[0] != "slip" {
		t.Fatalf("receipts = %v", got)
	}
	if r.tg.last(owner).kind != "file:slip" {
		t.Fatalf("the admin got %+v", r.tg.last(owner))
	}
}

func TestAnAlbumOutsideThePaymentStepIsOneQuestion(t *testing.T) {
	r := cardRig(t)
	r.press(cust, "h")
	before := len(r.tg.to(cust))
	r.album(cust, "g1", "a", "b", "c")
	got := r.tg.to(cust)[before:]
	if len(got) != 1 || !strings.HasPrefix(find(t, got[0], "rp:y:"), "rp:y:") {
		t.Fatalf("%d messages", len(got))
	}
}

func TestAnAlbumInThePaymentStepSendsOneReceiptAndAsksNothing(t *testing.T) {
	r := cardRig(t)
	before := len(r.tg.to(cust))
	r.album(cust, "g2", "a", "b")
	if got := r.receipts(); len(got) != 1 || got[0] != "a" {
		t.Fatalf("receipts = %v", got)
	}
	if n := len(r.tg.to(cust)) - before; n != 1 {
		t.Fatalf("%d messages to the payer", n)
	}
}

// waiting is a customer's payment whose receipt is in front of the owner.
func waiting(t *testing.T, topup bool) (r *rig, p store.Payment, notice *shown) {
	t.Helper()
	r = cardRig(t)
	ctx := context.Background()
	if topup {
		o, _, err := r.st.CreateOrder(ctx, store.NewOrder{User: cust, Kind: store.KindTopup, Key: "top", Amount: 5000, Currency: "IRT"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := storetest.OpenPayment(ctx, r.st, o.ID, cust); err != nil {
			t.Fatal(err)
		}
		r.press(cust, "h")
		r.photo(cust, "slip", "slip-u")
		r.press(cust, find(t, r.tg.last(cust), "rp:y:"))
	} else {
		r.photo(cust, "slip", "slip-u")
	}
	list, err := r.st.Payments(ctx, store.PaymentFilter{User: cust, OnlyReceipt: true})
	if err != nil || len(list) != 1 {
		t.Fatalf("payments = %v, %v", list, err)
	}
	return r, list[0], r.tg.last(owner)
}

func TestThePayerAndTheAdminSeeATrackingCodeAndNeverTheRowNumber(t *testing.T) {
	r := cardRig(t)
	card := r.tg.text(cust)
	r.photo(cust, "slip", "slip-u")
	list, _ := r.st.Payments(context.Background(), store.PaymentFilter{User: cust})
	p := list[0]
	if len(p.Code) != 6 {
		t.Fatalf("code = %q", p.Code)
	}
	received, notice := r.tg.text(cust), r.tg.last(owner)
	r.press(owner, find(t, notice, "pa:a:"))
	texts := map[string]string{"card": card, "received": received, "admin": notice.text, "admin after": r.tg.last(owner).text}
	for _, m := range r.tg.to(cust) {
		if strings.Contains(m.text, "تأیید شد") {
			texts["approved"] = m.text
		}
	}
	if texts["approved"] == "" {
		t.Error("the payer was not told of the approval")
	}
	for where, text := range texts {
		if !strings.Contains(text, p.Code) {
			t.Errorf("%s: no tracking code in %q", where, text)
		}
		if strings.Contains(text, "#") {
			t.Errorf("%s: a number is shown in %q", where, text)
		}
	}
	if got, err := r.st.Payments(context.Background(), store.PaymentFilter{Code: strings.ToLower(p.Code)}); err != nil || len(got) != 1 || got[0].ID != p.ID {
		t.Errorf("by code: %v, %v", got, err)
	}
	if got, err := r.st.Payments(context.Background(), store.PaymentFilter{Code: strconv.FormatInt(p.ID, 10)}); err != nil || len(got) != 0 {
		t.Errorf("a row number was taken as a code: %v, %v", got, err)
	}
}

func TestATopUpIsApprovedByAnAdminWithARealTelegramID(t *testing.T) {
	r, p, notice := waiting(t, true)
	r.press(owner, find(t, notice, "pa:a:"))
	if got, _ := r.st.Payment(context.Background(), p.ID); got.Status != store.PayApproved || got.DecidedBy != owner {
		t.Fatalf("payment = %+v, answers = %v", got, r.tg.answers)
	}
	if bal, _ := r.st.WalletBalance(context.Background(), cust, "IRT"); bal != 5000 {
		t.Fatalf("credited %d", bal)
	}
	if len(r.tg.answers) != 0 {
		t.Fatalf("answers = %v", r.tg.answers)
	}
	r.press(owner, "pa:a:"+strconv.FormatInt(p.ID, 10)) // an old button
	if len(r.tg.answers) != 1 || !strings.Contains(r.tg.answers[0], "قبلاً") {
		t.Fatalf("second press: %v", r.tg.answers)
	}
}

// breakDecisions makes the database refuse every write to a payment.
func (r *rig) breakDecisions() {
	r.t.Helper()
	ctx := context.Background()
	db, err := pgx.Connect(ctx, r.db.OwnerDSN)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = db.Close(ctx) }()
	if _, err := db.Exec(ctx, `revoke update on payments from vpn_app`); err != nil {
		r.t.Fatal(err)
	}
}

func TestAFailedDecisionIsNotCalledAlreadyDecided(t *testing.T) {
	r, p, notice := waiting(t, false)
	r.breakDecisions()
	r.press(owner, find(t, notice, "pa:a:"))
	if len(r.tg.answers) != 1 || strings.Contains(r.tg.answers[0], "قبلاً") {
		t.Fatalf("answers = %v", r.tg.answers)
	}
	if got, _ := r.st.Payment(context.Background(), p.ID); got.Status != store.PayPending {
		t.Fatalf("status = %s", got.Status)
	}
}
