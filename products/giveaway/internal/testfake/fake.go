// Package testfake mockهای وابستگی‌های بیرونی برای تست و اجرای محلی است:
// NATS، عضویت، پرداخت مشترک، تلگرام و ساعت. هیچ‌کدام شبکه واقعی نمی‌زنند.
package testfake

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/mrjvadi/products/giveaway/internal/platform"
)

// Clock ساعت دستی.
type Clock struct {
	mu sync.Mutex
	T  time.Time
}

func (c *Clock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.T }
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.T = c.T.Add(d)
}

// Bus رویدادهای منتشرشده را نگه می‌دارد.
type Bus struct {
	mu     sync.Mutex
	Events []Published
}

type Published struct {
	Subject string
	Event   platform.Event
}

func (b *Bus) Publish(_ context.Context, subject string, payload any) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	ev, _ := payload.(platform.Event)
	b.Events = append(b.Events, Published{Subject: subject, Event: ev})
	return nil
}

func (b *Bus) Subjects() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, len(b.Events))
	for i, e := range b.Events {
		out[i] = e.Subject
	}
	return out
}

// Membership عضویت قابل تنظیم؛ پیش‌فرض همه عضو و همه چت‌ها قابل چک‌اند.
type Membership struct {
	mu        sync.Mutex
	Members   map[[2]int64]bool // {chat,user} -> عضو؟
	Unknown   map[[2]int64]bool
	Uncovered map[int64]bool
}

func NewMembership() *Membership {
	return &Membership{Members: map[[2]int64]bool{}, Unknown: map[[2]int64]bool{}, Uncovered: map[int64]bool{}}
}

func (m *Membership) Set(chat, user int64, in bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Members[[2]int64{chat, user}] = in
}

func (m *Membership) Check(_ context.Context, chat, user int64) (platform.Verdict, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Unknown[[2]int64{chat, user}] {
		return platform.VerdictUnknown, nil
	}
	if in, ok := m.Members[[2]int64{chat, user}]; ok && !in {
		return platform.VerdictOut, nil
	}
	return platform.VerdictIn, nil
}

func (m *Membership) Covers(_ context.Context, chat int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.Uncovered[chat]
}

// Payments mock ماژول پرداخت مشترک؛ فقط فراخوانی‌ها را ثبت می‌کند.
type Payments struct {
	mu    sync.Mutex
	Calls []string
	Paid  bool
}

func (p *Payments) StartSubscription(_ context.Context, instanceID string, userID int64, plan string, months int) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	ref := fmt.Sprintf("sub:%s:%s:%d", instanceID, plan, months)
	p.Calls = append(p.Calls, "start "+ref)
	return ref, nil
}

func (p *Payments) SubscriptionPaid(_ context.Context, instanceID, ref string) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.Calls = append(p.Calls, "check "+ref)
	return p.Paid, nil
}

// Telegram پیام‌های ارسالی/ویرایشی و ترتیب فراخوانی‌ها را ثبت می‌کند تا قانون
// edit/پیام‌جدید و answerCallback فوری در تست قابل بررسی باشد.
type Telegram struct {
	mu     sync.Mutex
	Calls  []string
	Sent   []platform.Message
	Edited []platform.Message
	// RejectPremium اگر true باشد ارسالِ دارای استایل/ایموجی سفارشی ErrUnsupported می‌دهد.
	RejectPremium bool
	// FailEdit اگر true باشد ویرایش خطا می‌دهد (پیام قدیمی/حذف‌شده).
	FailEdit bool
	nextID   int64
}

func hasPremium(m platform.Message) bool {
	for _, row := range m.Buttons {
		for _, b := range row {
			if b.Style != "" || b.IconCustomEmojiID != "" {
				return true
			}
		}
	}
	return false
}

func (t *Telegram) Send(_ context.Context, m platform.Message) (int64, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.RejectPremium && hasPremium(m) {
		t.Calls = append(t.Calls, "send:unsupported")
		return 0, platform.ErrUnsupported
	}
	t.nextID++
	t.Calls = append(t.Calls, "send")
	t.Sent = append(t.Sent, m)
	return t.nextID, nil
}

func (t *Telegram) Edit(_ context.Context, chatID, messageID int64, m platform.Message) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.RejectPremium && hasPremium(m) {
		t.Calls = append(t.Calls, "edit:unsupported")
		return platform.ErrUnsupported
	}
	if t.FailEdit {
		t.Calls = append(t.Calls, "edit:fail")
		return fmt.Errorf("message can't be edited")
	}
	t.Calls = append(t.Calls, "edit")
	t.Edited = append(t.Edited, m)
	return nil
}

func (t *Telegram) AnswerCallback(_ context.Context, callbackID, text string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.Calls = append(t.Calls, "answer")
	return nil
}
