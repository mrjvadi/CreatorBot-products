package telegram

import (
	"context"
	"sync"
)

// Fake is a recording Client for tests and the local demo mode. FailNext
// injects one error into the next Send; FailChat makes sends to a chat
// always fail with the given error (e.g. ErrNotAdmin).
type Fake struct {
	mu       sync.Mutex
	nextID   int64
	Sent     []Outgoing
	Edits    []EditRecord
	Deleted  [][2]int64
	Answered []string
	FailNext error
	FailChat map[int64]error
	Members  map[int64]int
}

// EditRecord is one recorded edit.
type EditRecord struct {
	ChatID, MessageID int64
	Msg               Outgoing
}

// NewFake returns an empty fake.
func NewFake() *Fake {
	return &Fake{nextID: 1000, FailChat: map[int64]error{}, Members: map[int64]int{}}
}

// Send records and returns a fresh message id per media item (min 1).
func (f *Fake) Send(_ context.Context, msg Outgoing) ([]int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.FailNext != nil {
		err := f.FailNext
		f.FailNext = nil
		return nil, err
	}
	if err, ok := f.FailChat[msg.ChatID]; ok {
		return nil, err
	}
	f.Sent = append(f.Sent, msg)
	n := len(msg.Media)
	if n == 0 {
		n = 1
	}
	ids := make([]int64, n)
	for i := range ids {
		f.nextID++
		ids[i] = f.nextID
	}
	return ids, nil
}

// Edit records the edit.
func (f *Fake) Edit(_ context.Context, chatID, messageID int64, msg Outgoing) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Edits = append(f.Edits, EditRecord{chatID, messageID, msg})
	return nil
}

// Delete records the deletion.
func (f *Fake) Delete(_ context.Context, chatID, messageID int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Deleted = append(f.Deleted, [2]int64{chatID, messageID})
	return nil
}

// AnswerCallback records the callback id answered.
func (f *Fake) AnswerCallback(_ context.Context, callbackID, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Answered = append(f.Answered, callbackID)
	return nil
}

// ChatMemberCount returns the configured count.
func (f *Fake) ChatMemberCount(_ context.Context, chatID int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Members[chatID], nil
}
