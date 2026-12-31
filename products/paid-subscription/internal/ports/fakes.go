package ports

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Fakes for local runs and tests. No real Telegram/NATS/botpay/kit here.

// FakeBus records published events.
type FakeBus struct {
	mu     sync.Mutex
	Events []string
}

func (f *FakeBus) Publish(_ context.Context, subject string, _ []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Events = append(f.Events, subject)
	return nil
}
func (f *FakeBus) Request(_ context.Context, subject string, _ []byte) ([]byte, error) {
	return []byte(`{}`), nil
}
func (f *FakeBus) Has(subject string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.Events {
		if e == subject {
			return true
		}
	}
	return false
}

// FakeBotpay: entitlement switch + injectable error.
type FakeBotpay struct {
	OK  bool
	Err error
}

func (f *FakeBotpay) EntitlementOK(_ context.Context, _ string) (bool, error) {
	return f.OK, f.Err
}

// FakeKit records checkout/refund calls; it moves no money.
type FakeKit struct {
	mu        sync.Mutex
	Checkouts []CheckoutRequest
	Refunds   []string
	Err       error
	PaidRefs  map[string]bool
}

func (f *FakeKit) OpenCheckout(_ context.Context, req CheckoutRequest) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Err != nil {
		return "", f.Err
	}
	f.Checkouts = append(f.Checkouts, req)
	return "kit-checkout-" + req.OrderRef, nil
}
func (f *FakeKit) Refund(_ context.Context, _, orderRef, _, reason string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Refunds = append(f.Refunds, orderRef+":"+reason)
	return nil
}

// FakeTelegram records calls in order ("answer", "send", "edit", ...)
// so UX tests can assert answer-first and edit-vs-new behaviour.
type FakeTelegram struct {
	mu            sync.Mutex
	Calls         []string
	Sent          []Message
	Edited        []Message
	Approved      []int64
	Declined      []int64
	Kicked        []int64
	KickErr       error
	PremiumReject bool // reject styled buttons once per message shape
	nextID        int64
}

func (f *FakeTelegram) record(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, s)
}
func (f *FakeTelegram) hasStyle(m Message) bool {
	for _, row := range m.Buttons {
		for _, b := range row {
			if b.Style != "" || b.CustomEmojiID != "" {
				return true
			}
		}
	}
	return false
}
func (f *FakeTelegram) AnswerCallback(_ context.Context, _, _ string) error {
	f.record("answer")
	return nil
}
func (f *FakeTelegram) Send(_ context.Context, m Message) (int64, error) {
	if f.PremiumReject && f.hasStyle(m) {
		f.record("send_rejected_premium")
		return 0, ErrPremiumUnsupported
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "send")
	f.Sent = append(f.Sent, m)
	f.nextID++
	return f.nextID, nil
}
func (f *FakeTelegram) Edit(_ context.Context, _ int64, m Message) error {
	if f.PremiumReject && f.hasStyle(m) {
		f.record("edit_rejected_premium")
		return ErrPremiumUnsupported
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "edit")
	f.Edited = append(f.Edited, m)
	return nil
}
func (f *FakeTelegram) CreateInviteLink(_ context.Context, chatID int64, exp time.Time) (string, error) {
	f.record("invite")
	return fmt.Sprintf("https://t.me/+fake%d_%d", chatID, exp.Unix()), nil
}
func (f *FakeTelegram) RevokeInviteLink(_ context.Context, _ int64, _ string) error {
	f.record("revoke")
	return nil
}
func (f *FakeTelegram) ApproveJoinRequest(_ context.Context, _, userID int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "approve")
	f.Approved = append(f.Approved, userID)
	return nil
}
func (f *FakeTelegram) DeclineJoinRequest(_ context.Context, _, userID int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "decline")
	f.Declined = append(f.Declined, userID)
	return nil
}
func (f *FakeTelegram) Kick(_ context.Context, _, userID int64) error {
	if f.KickErr != nil {
		f.record("kick_failed")
		return f.KickErr
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, "kick")
	f.Kicked = append(f.Kicked, userID)
	return nil
}
func (f *FakeTelegram) IsMember(_ context.Context, _, _ int64) (bool, error) { return false, nil }

// CheckoutURL is the fake payment page (demo only, moves no money).
func (f *FakeKit) CheckoutURL(_ context.Context, _, checkoutRef string) (string, error) {
	if f.Err != nil {
		return "", f.Err
	}
	return "https://pay.example.invalid/checkout/" + checkoutRef, nil
}

func (f *FakeKit) CheckPaid(_ context.Context, _, checkoutRef string) (bool, error) {
	if f.Err != nil {
		return false, f.Err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.PaidRefs[checkoutRef], nil
}

// MarkPaid simulates kit/payments confirming settlement.
func (f *FakeKit) MarkPaid(checkoutRef string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.PaidRefs == nil {
		f.PaidRefs = map[string]bool{}
	}
	f.PaidRefs[checkoutRef] = true
}
