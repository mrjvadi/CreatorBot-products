// Package mocks provides fake adapters for tests and the local demo.
// They never touch Telegram, NATS, a server or real money.
package mocks

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/mrjvadi/products/shop-support/internal/ports"
)

// Bus records published events; Request answers shop.plan.get from Plan.
type Bus struct {
	mu     sync.Mutex
	Events []ports.Event
	Plan   ports.Plan
	Err    error // when set, everything fails (fail-closed tests)
}

func (b *Bus) Publish(_ context.Context, _ string, payload any) error {
	if b.Err != nil {
		return b.Err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if ev, ok := payload.(ports.Event); ok {
		b.Events = append(b.Events, ev)
	}
	return nil
}

func (b *Bus) Request(_ context.Context, subject string, _, out any) error {
	if b.Err != nil {
		return b.Err
	}
	if subject != "shop.plan.get" {
		return errors.New("mock bus: unknown subject " + subject)
	}
	if p, ok := out.(*ports.Plan); ok {
		*p = b.Plan
		return nil
	}
	return errors.New("mock bus: bad out type")
}

// PlanProvider reads the plan through the mock bus, like production NATS.
type PlanProvider struct{ Bus *Bus }

func (p PlanProvider) Plan(ctx context.Context, instanceID string) (ports.Plan, error) {
	var plan ports.Plan
	err := p.Bus.Request(ctx, "shop.plan.get", map[string]string{"instance_id": instanceID}, &plan)
	return plan, err
}

// PayEngine fakes kit/payments: Open records the call, Check reports paid
// only after MarkPaid. It moves no money and holds no balance.
type PayEngine struct {
	mu       sync.Mutex
	Opened   []string // order refs, in order
	paidRefs map[string]bool
	Err      error
}

func (e *PayEngine) Open(_ context.Context, instanceID, orderRef string, _ int64, amount int64, currency string) (string, string, error) {
	if e.Err != nil {
		return "", "", e.Err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.Opened = append(e.Opened, orderRef)
	ref := fmt.Sprintf("pay-%s-%s", instanceID, orderRef)
	return ref, fmt.Sprintf("پرداخت مستقیم به فروشنده: %d %s (مرجع %s)", amount, currency, ref), nil
}

func (e *PayEngine) Check(_ context.Context, _, payRef string) (bool, error) {
	if e.Err != nil {
		return false, e.Err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.paidRefs[payRef], nil
}

// MarkPaid simulates kit/payments confirming settlement to the seller.
func (e *PayEngine) MarkPaid(payRef string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.paidRefs == nil {
		e.paidRefs = map[string]bool{}
	}
	e.paidRefs[payRef] = true
}

// Extractor is the safe non-AI fallback: title = first line, rest =
// description, price always missing. It never invents price or stock;
// the owner fills them in during approval. The AI adapter replaces it.
type Extractor struct{}

func (Extractor) Extract(_ context.Context, _, postText string) (ports.Extracted, error) {
	lines := strings.SplitN(strings.TrimSpace(postText), "\n", 2)
	ex := ports.Extracted{Title: strings.TrimSpace(lines[0]), Missing: []string{"price", "stock"}}
	if len(lines) > 1 {
		ex.Desc = strings.TrimSpace(lines[1])
	}
	return ex, nil
}

// Sender records Telegram calls so tests can assert edit-vs-new behavior.
type Sender struct {
	mu       sync.Mutex
	Answered []string
	Edited   []SentMessage
	Sent     []SentMessage
	nextID   int64
	FailEdit bool // simulate a non-editable message
}

// SentMessage is one recorded edit/send.
type SentMessage struct {
	ChatID    int64
	MessageID int64
	Msg       ports.Message
}

func (s *Sender) AnswerCallback(_ context.Context, callbackID, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Answered = append(s.Answered, callbackID)
	return nil
}

func (s *Sender) EditMessage(_ context.Context, chatID, messageID int64, msg ports.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.FailEdit {
		return errors.New("mock sender: message is not modified / too old")
	}
	s.Edited = append(s.Edited, SentMessage{chatID, messageID, msg})
	return nil
}

func (s *Sender) SendMessage(_ context.Context, chatID int64, msg ports.Message) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nextID++
	s.Sent = append(s.Sent, SentMessage{chatID, s.nextID, msg})
	return s.nextID, nil
}
