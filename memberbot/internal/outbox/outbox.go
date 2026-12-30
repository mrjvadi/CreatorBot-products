// Package outbox keeps the events ads must not miss (joins, leaves, coverage
// changes) until ads says it has stored them: a join is money, and a plain
// publish is lost whenever ads is restarting.
//
// Events are kept in an append-only journal, synced on every write, and sent
// as requests. Events with the same key (one chat) are delivered in the order
// they were added, so ads sees "the bot left", "it came back" and the joins in
// the order they happened. Delivery is at least once: ads applies them
// idempotently.
package outbox

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Send delivers one event and returns nil once it is stored on the other side.
// ErrLater means the receiver answered but could not take this one now; any
// other error means it could not be reached.
type Send func(ctx context.Context, subject string, data []byte) error

// ErrLater is a receiver's "try this one again".
var ErrLater = errors.New("outbox: the receiver could not apply the event yet")

// ErrFull is returned when the queue is at its bound: the event is not kept.
var ErrFull = errors.New("outbox: queue is full")

// Bounds and timings.
const (
	DefaultMax   = 50_000
	sendTimeout  = 10 * time.Second
	firstBackoff = time.Second
	downBackoff  = 30 * time.Second // the receiver is away
	itemBackoff  = 5 * time.Minute  // one event keeps being refused
	compactAfter = 1_000            // finished records before the journal is rewritten
)

type record struct {
	Seq     uint64          `json:"seq"`
	Done    bool            `json:"done,omitempty"`
	Subject string          `json:"subject,omitempty"`
	Key     string          `json:"key,omitempty"`
	Data    json.RawMessage `json:"data,omitempty"`
}

type item struct {
	record
	attempts int
	next     time.Time
}

// journal is the open journal file; *os.File.
type journal interface {
	io.Writer
	io.Seeker
	Sync() error
	Truncate(size int64) error
	Close() error
}

// Outbox is the queue. Safe for concurrent use.
type Outbox struct {
	send Send
	log  *slog.Logger
	path string
	max  int
	now  func() time.Time
	wake chan struct{}

	mu       sync.Mutex
	items    []*item // oldest first
	seq      uint64
	file     journal
	size     int64 // the journal's length up to its last whole record
	torn     bool  // a partial line could not be cut off
	finished int   // "done" records in the journal
	refused  int   // events lost to a full queue
}

// Options builds an Outbox.
type Options struct {
	Path string // the journal; "" keeps the queue in memory only
	Send Send
	Max  int // 0: DefaultMax
	Now  func() time.Time
	Log  *slog.Logger
}

// Open loads what was not delivered yet.
func Open(o Options) (*Outbox, error) {
	q := &Outbox{send: o.Send, log: o.Log, path: o.Path, max: o.Max, now: o.Now, wake: make(chan struct{}, 1)}
	if q.log == nil {
		q.log = slog.New(slog.DiscardHandler)
	}
	if q.max <= 0 {
		q.max = DefaultMax
	}
	if q.now == nil {
		q.now = time.Now
	}
	if q.path == "" {
		q.log.Warn("outbox has no state directory: undelivered joins are lost on a restart")
		return q, nil
	}
	if err := os.MkdirAll(filepath.Dir(q.path), 0o700); err != nil {
		return nil, fmt.Errorf("outbox: %w", err)
	}
	if err := q.load(); err != nil {
		return nil, err
	}
	if err := q.compactLocked(); err != nil {
		return nil, err
	}
	if len(q.items) > 0 {
		q.log.Info("outbox: undelivered events loaded", "pending", len(q.items))
	}
	return q, nil
}

func (q *Outbox) load() error {
	f, err := os.Open(q.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("outbox: %w", err)
	}
	defer f.Close()
	pending := map[uint64]*item{}
	var order []uint64
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		var r record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			// A write cut off by a crash; it was never acknowledged upstream.
			q.log.Error("outbox: unreadable journal line skipped", "err", err)
			continue
		}
		q.seq = max(q.seq, r.Seq)
		if r.Done {
			delete(pending, r.Seq)
			continue
		}
		pending[r.Seq] = &item{record: r}
		order = append(order, r.Seq)
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("outbox: reading the journal: %w", err)
	}
	for _, s := range order {
		if it, ok := pending[s]; ok {
			q.items = append(q.items, it)
		}
	}
	return nil
}

// compactLocked rewrites the journal with the pending events only.
func (q *Outbox) compactLocked() error {
	if q.path == "" {
		return nil
	}
	tmp := q.path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("outbox: %w", err)
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	for _, it := range q.items {
		if err = enc.Encode(it.record); err != nil {
			break
		}
	}
	if err == nil {
		err = w.Flush()
	}
	if err == nil {
		err = f.Sync()
	}
	if err == nil {
		err = os.Rename(tmp, q.path)
	}
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("outbox: rewriting the journal: %w", err)
	}
	if q.file != nil {
		_ = q.file.Close()
	}
	end, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("outbox: rewriting the journal: %w", err)
	}
	q.file, q.finished, q.size, q.torn = f, 0, end, false
	return nil
}

func (q *Outbox) appendLocked(r record) error {
	if q.file == nil {
		return nil
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	line := append(raw, '\n')
	if q.torn {
		line = append([]byte{'\n'}, line...)
	}
	n, err := q.file.Write(line)
	if err != nil {
		// A full disk can leave half a line, which would swallow the next
		// record too: cut back to the last whole one.
		if terr := q.file.Truncate(q.size); terr != nil {
			q.torn = n > 0
		} else if _, serr := q.file.Seek(q.size, io.SeekStart); serr != nil {
			q.torn = true
		}
		return err
	}
	q.size, q.torn = q.size+int64(n), false
	return q.file.Sync()
}

// Add queues an event. keep ignores the bound, for the few events (coverage
// changes) without which the joins around them would be judged wrongly. When
// the journal cannot be written the event is still sent from memory.
func (q *Outbox) Add(subject, key string, payload any, keep bool) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("outbox: %w", err)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if !keep && len(q.items) >= q.max {
		q.refused++
		q.log.Error("OUTBOX FULL: an event is LOST and a join may never be paid; check that ads is up and confirming",
			"subject", subject, "pending", len(q.items), "lost_so_far", q.refused)
		return ErrFull
	}
	q.seq++
	it := &item{record: record{Seq: q.seq, Subject: subject, Key: key, Data: data}}
	q.items = append(q.items, it)
	if n := len(q.items); n == q.max*4/5 {
		q.log.Error("outbox is 80% full: ads is not confirming events", "pending", n, "max", q.max)
	}
	select {
	case q.wake <- struct{}{}:
	default:
	}
	if err := q.appendLocked(it.record); err != nil {
		q.log.Error("outbox: event not written to disk; a restart would lose it", "err", err)
	}
	return nil
}

// Pending is how many events wait for confirmation.
func (q *Outbox) Pending() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.items)
}

// next is the oldest due event whose key has nothing older waiting, and
// otherwise how long to sleep.
func (q *Outbox) next() (*item, time.Duration) {
	q.mu.Lock()
	defer q.mu.Unlock()
	now := q.now()
	wait := time.Minute
	blocked := map[string]bool{}
	for _, it := range q.items {
		if blocked[it.Key] {
			continue
		}
		if !it.next.After(now) {
			return it, 0
		}
		blocked[it.Key] = true
		wait = min(wait, it.next.Sub(now))
	}
	return nil, wait
}

func (q *Outbox) done(it *item) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for i, x := range q.items {
		if x == it {
			q.items = append(q.items[:i], q.items[i+1:]...)
			break
		}
	}
	if err := q.appendLocked(record{Seq: it.Seq, Done: true}); err != nil {
		q.log.Error("outbox: delivery not written down; the event will be sent again", "err", err)
	}
	q.finished++
	if q.finished >= compactAfter && q.finished > len(q.items) {
		if err := q.compactLocked(); err != nil {
			q.log.Error("outbox: compaction failed", "err", err)
		}
	}
}

func backoff(attempts int, limit time.Duration) time.Duration {
	return min(firstBackoff<<min(attempts, 16), limit)
}

// Flush delivers what is due now, until nothing is or the receiver cannot be
// reached. It returns how long to wait before trying again, and whether that
// wait is because the receiver is away.
func (q *Outbox) flush(ctx context.Context, away *int) (time.Duration, bool) {
	for ctx.Err() == nil {
		it, wait := q.next()
		if it == nil {
			return wait, false
		}
		cctx, cancel := context.WithTimeout(ctx, sendTimeout)
		err := q.send(cctx, it.Subject, it.Data)
		cancel()
		switch {
		case err == nil:
			*away = 0
			q.done(it)
		case errors.Is(err, ErrLater):
			*away = 0
			q.mu.Lock()
			it.next = q.now().Add(backoff(it.attempts, itemBackoff))
			it.attempts++
			n := it.attempts
			q.mu.Unlock()
			if n%10 == 0 {
				q.log.Error("outbox: an event keeps being refused", "subject", it.Subject, "attempts", n)
			}
		default:
			d := backoff(*away, downBackoff)
			if *away == 0 {
				q.log.Warn("outbox: ads cannot be reached, events are kept", "pending", q.Pending(), "err", err)
			}
			*away++
			return d, true
		}
	}
	return time.Minute, false
}

// Run delivers until ctx ends.
func (q *Outbox) Run(ctx context.Context) {
	away := 0
	for {
		wait, down := q.flush(ctx, &away)
		t := time.NewTimer(wait)
		wake := q.wake
		if down {
			wake = nil // new events must not hammer a receiver that is away
		}
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		case <-wake:
			t.Stop()
		}
	}
}

// Close releases the journal.
func (q *Outbox) Close() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.file == nil {
		return nil
	}
	err := q.file.Close()
	q.file = nil
	return err
}
