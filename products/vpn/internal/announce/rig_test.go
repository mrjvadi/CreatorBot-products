package announce_test

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/broadcast"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/vpn/internal/announce"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

// telegram records who got a message and answers with fail when set.
type telegram struct {
	mu      sync.Mutex
	got     map[int64]int
	fail    func(chat int64, nth int) error
	nextID  int64
	copies  []int64
	pinned  []int64
	deleted []int64
}

func (t *telegram) reach(chat int64) (int64, error) {
	t.mu.Lock()
	t.got[chat]++
	n := t.got[chat]
	t.nextID++
	id := t.nextID
	t.mu.Unlock()
	if t.fail != nil {
		if err := t.fail(chat, n); err != nil {
			return 0, err
		}
	}
	return id, nil
}

func (t *telegram) SendMessage(_ context.Context, chat int64, _ string, _ *tg.InlineKeyboardMarkup) (tg.Message, error) {
	id, err := t.reach(chat)
	return tg.Message{MessageID: id}, err
}

func (t *telegram) CopyMessage(_ context.Context, chat, _, source int64, _ tg.CopyOpts) (tg.MessageID, error) {
	id, err := t.reach(chat)
	t.mu.Lock()
	t.copies = append(t.copies, source)
	t.mu.Unlock()
	return tg.MessageID{MessageID: id}, err
}

func (t *telegram) ForwardMessage(_ context.Context, chat, _, _ int64, _ bool) (tg.Message, error) {
	id, err := t.reach(chat)
	return tg.Message{MessageID: id}, err
}

func (t *telegram) PinChatMessage(_ context.Context, _, message int64, _ bool) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pinned = append(t.pinned, message)
	return nil
}

func (t *telegram) delete(_ context.Context, _, message int64) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.deleted = append(t.deleted, message)
	return nil
}

func (t *telegram) times(chat int64) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.got[chat]
}

type rig struct {
	t     *testing.T
	st    *store.Store
	tg    *telegram
	s     *announce.Service
	slept []time.Duration
}

func open(t *testing.T, dsn, instance string) *store.Store {
	t.Helper()
	box, _ := secretbox.New("")
	st, err := store.Open(context.Background(), dsn, instance, box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st
}

// service is a new process over the same database, as after a restart.
func (r *rig) service() *announce.Service {
	r.t.Helper()
	s, err := announce.New(announce.Options{Store: r.st, Delete: r.tg.delete,
		Telegram: broadcast.Telegram{Client: r.tg, Copier: r.tg, Pinner: r.tg}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Sleep: func(_ context.Context, d time.Duration) { r.slept = append(r.slept, d) }})
	if err != nil {
		r.t.Fatal(err)
	}
	return s
}

func setup(t *testing.T, users ...int64) *rig {
	t.Helper()
	r := &rig{t: t, st: open(t, testdb.New(t).AppDSN, "inst_A"), tg: &telegram{got: map[int64]int{}}}
	for _, u := range users {
		addUser(t, r.st, u)
	}
	r.s = r.service()
	return r
}

func addUser(t *testing.T, st *store.Store, id int64) {
	t.Helper()
	if _, _, err := st.EnsureUser(context.Background(), id, ""); err != nil {
		t.Fatal(err)
	}
}

func text(by int64, key, audience string) broadcast.Post {
	return broadcast.Post{CreatedBy: by, Key: key, Audience: audience, Text: "سلام"}
}

func (r *rig) start(s *announce.Service, key, audience string) broadcast.Post {
	r.t.Helper()
	b, _, err := s.Start(context.Background(), text(1, key, audience))
	if err != nil {
		r.t.Fatal(err)
	}
	return b
}

func (r *rig) read(id int64) broadcast.Post {
	r.t.Helper()
	list, err := r.s.List(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	for _, b := range list {
		if b.ID == id {
			return b
		}
	}
	r.t.Fatal("not listed", id)
	return broadcast.Post{}
}
