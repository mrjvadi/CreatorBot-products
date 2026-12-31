// Package fakes provides local-only mocks for every port: supplier,
// kit/payments, botpay, NATS bus and Telegram. No real supplier, payment,
// Telegram or server is ever contacted by this build.
package fakes

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/mrjvadi/products/digital-shop/internal/domain"
	"github.com/mrjvadi/products/digital-shop/internal/ports"
)

// MockSupplier simulates fulfilment. Behaviour knobs let tests drive every
// branch: success, definite rejection, pre-send unavailability, and the
// uncertain timeout (delivered or not, revealed only via Status).
type MockSupplier struct {
	mu       sync.Mutex
	Mode     string         // "ok" | "reject" | "unavailable" | "uncertain-delivered" | "uncertain-failed" | "uncertain-pending"
	Placed   map[string]int // clientRef -> times Place was called
	receipts map[string]ports.SupplierReceipt
}

func NewMockSupplier() *MockSupplier {
	return &MockSupplier{Mode: "ok", Placed: map[string]int{}, receipts: map[string]ports.SupplierReceipt{}}
}

func receiptFor(req ports.SupplierOrder) ports.SupplierReceipt {
	switch req.SKU.Delivery {
	case domain.DeliverCode:
		return ports.SupplierReceipt{Secret: "GIFT-TEST-CODE-42"}
	case domain.DeliverNumber:
		return ports.SupplierReceipt{Secret: "123456", Note: "+10000000042"}
	default:
		return ports.SupplierReceipt{Note: req.Recipient}
	}
}

func (s *MockSupplier) Place(_ context.Context, _ string, req ports.SupplierOrder) (ports.SupplierReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Placed[req.ClientRef]++
	if r, ok := s.receipts[req.ClientRef]; ok {
		return r, nil // supplier-side dedupe by client_ref
	}
	switch s.Mode {
	case "reject":
		return ports.SupplierReceipt{}, fmt.Errorf("%w: recipient invalid", ports.ErrRejected)
	case "unavailable":
		return ports.SupplierReceipt{}, ports.ErrUnavailable
	case "uncertain-delivered", "uncertain-failed", "uncertain-pending":
		if s.Mode == "uncertain-delivered" {
			s.receipts[req.ClientRef] = receiptFor(req)
		}
		return ports.SupplierReceipt{}, ports.ErrUncertain
	default:
		r := receiptFor(req)
		s.receipts[req.ClientRef] = r
		return r, nil
	}
}

func (s *MockSupplier) Status(_ context.Context, _, clientRef string) (ports.SupplierState, ports.SupplierReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r, ok := s.receipts[clientRef]; ok {
		return ports.SupplierDelivered, r, nil
	}
	switch s.Mode {
	case "uncertain-failed":
		return ports.SupplierFailed, ports.SupplierReceipt{}, nil
	case "uncertain-pending":
		return ports.SupplierPending, ports.SupplierReceipt{}, nil
	}
	return ports.SupplierUnknown, ports.SupplierReceipt{}, nil
}

// FakePayments stands in for the shared kit/payments engine. It records
// calls so tests can prove money flows buyer -> owner and refunds are
// idempotent. It is a test double, NOT a payment implementation.
type FakePayments struct {
	mu        sync.Mutex
	Paid      map[string]bool // instance/order -> paid
	Refunded  map[string]int  // instance/order -> refund calls that took effect
	Opened    []string
	RefundErr error // when set, Refund fails (refund-failure tests)
}

func NewFakePayments() *FakePayments {
	return &FakePayments{Paid: map[string]bool{}, Refunded: map[string]int{}}
}

func k(instance, order string) string { return instance + "/" + order }

// MarkPaid simulates the owner-side payment settling in kit/payments.
func (p *FakePayments) MarkPaid(instance, order string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Paid[k(instance, order)] = true
}

func (p *FakePayments) Choices(_ context.Context, _ string, _ int64) ([]ports.PayChoice, error) {
	return []ports.PayChoice{{Kind: "ton", Title: "TON"}, {Kind: "card", Title: "کارت بانکی"}}, nil
}

func (p *FakePayments) Open(_ context.Context, instance, order string, _ int64, amount domain.Money, kind string) (ports.PaySession, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Opened = append(p.Opened, k(instance, order))
	return ports.PaySession{
		Ref:          "pay-" + order,
		Instructions: fmt.Sprintf("پرداخت %d %s با روش %s به صاحب فروشگاه", amount.Minor, amount.Currency, kind),
	}, nil
}

func (p *FakePayments) Check(_ context.Context, instance, order string) (ports.PayState, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Refunded[k(instance, order)] > 0 {
		return ports.PayRefunded, nil
	}
	if p.Paid[k(instance, order)] {
		return ports.PayPaid, nil
	}
	return ports.PayOpen, nil
}

func (p *FakePayments) Refund(_ context.Context, instance, order, _ string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.RefundErr != nil {
		return p.RefundErr
	}
	if p.Refunded[k(instance, order)] == 0 {
		p.Refunded[k(instance, order)] = 1
	}
	return nil
}

// FakeBotPay reports a fixed subscription state.
type FakeBotPay struct{ Paid bool }

func (b FakeBotPay) SubscriptionActive(_ context.Context, _ string) (bool, time.Time, error) {
	return b.Paid, time.Now().Add(30 * 24 * time.Hour), nil
}

// FakeBus records NATS events instead of sending them.
type FakeBus struct {
	mu     sync.Mutex
	Events []ports.Event
}

func (b *FakeBus) Publish(_ context.Context, ev ports.Event) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.Events = append(b.Events, ev)
	return nil
}

func (b *FakeBus) Request(_ context.Context, subject string, ev ports.Event) (ports.Event, error) {
	ev.Subject = subject
	return ev, b.Publish(context.Background(), ev)
}

func (b *FakeBus) Subjects() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []string
	for _, e := range b.Events {
		out = append(out, e.Subject)
	}
	return out
}

// FakeTelegram records bot API calls in order, so UX tests can assert
// answer-first, edit-vs-new, and premium fallback behaviour.
type FakeTelegram struct {
	mu         sync.Mutex
	Calls      []string
	Sent       []ports.Message
	Edited     []ports.Message
	Answers    []string
	FailStyled bool // simulate API rejecting button style/custom emoji
	nextID     int64
}

func (t *FakeTelegram) record(s string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Calls = append(t.Calls, s)
}

func styled(msg ports.Message) bool {
	for _, row := range msg.Buttons {
		for _, b := range row {
			if b.Style != "" || b.CustomEmojiID != "" {
				return true
			}
		}
	}
	return false
}

func (t *FakeTelegram) Send(_ context.Context, _ int64, msg ports.Message) (int64, error) {
	t.record("send")
	if t.FailStyled && styled(msg) {
		return 0, fmt.Errorf("Bad Request: button style unsupported")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Sent = append(t.Sent, msg)
	t.nextID++
	return t.nextID, nil
}

func (t *FakeTelegram) Edit(_ context.Context, _, _ int64, msg ports.Message) error {
	t.record("edit")
	if t.FailStyled && styled(msg) {
		return fmt.Errorf("Bad Request: button style unsupported")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Edited = append(t.Edited, msg)
	return nil
}

func (t *FakeTelegram) AnswerCallback(_ context.Context, _, text string) error {
	t.record("answer")
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Answers = append(t.Answers, text)
	return nil
}

func (t *FakeTelegram) Delete(_ context.Context, _, _ int64) error {
	t.record("delete")
	return nil
}
