package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// receiver is ads: it can be away, refuse an event, and lose its answer.
type receiver struct {
	mu     sync.Mutex
	down   bool
	later  string // events holding this text are refused
	forget int    // answers lost after the event was taken
	got    []string
}

func (r *receiver) send(_ context.Context, subject string, data []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.down {
		return errors.New("no responders")
	}
	var v string
	_ = json.Unmarshal(data, &v)
	if r.later != "" && strings.Contains(v, r.later) {
		return ErrLater
	}
	r.got = append(r.got, v)
	if r.forget > 0 {
		r.forget--
		return errors.New("timeout")
	}
	return nil
}

func open(t *testing.T, path string, r *receiver, max int) *Outbox {
	t.Helper()
	q, err := Open(Options{Path: path, Send: r.send, Max: max})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = q.Close() })
	return q
}

func add(t *testing.T, q *Outbox, key string, values ...string) {
	t.Helper()
	for _, v := range values {
		if err := q.Add("join", key, v, false); err != nil {
			t.Fatal(err)
		}
	}
}

func flush(q *Outbox) {
	away := 0
	q.flush(context.Background(), &away)
}

func want(t *testing.T, r *receiver, values ...string) {
	t.Helper()
	if fmt.Sprint(r.got) != fmt.Sprint(values) {
		t.Fatalf("received %v, want %v", r.got, values)
	}
}

func TestJoinsWaitWhileAdsIsDownAndSurviveARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "outbox.jsonl")
	r := &receiver{down: true}
	q := open(t, path, r, 0)
	add(t, q, "chat:1", "join 7", "leave 7")
	flush(q)
	if q.Pending() != 2 {
		t.Fatalf("pending %d", q.Pending())
	}
	_ = q.Close()
	// A crash can leave half a line behind.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"seq":99,"subje`)
	_ = f.Close()

	q = open(t, path, r, 0)
	add(t, q, "chat:1", "join 8")
	r.down = false
	flush(q)
	want(t, r, "join 7", "leave 7", "join 8")
	_ = q.Close()
	if q = open(t, path, r, 0); q.Pending() != 0 {
		t.Fatalf("%d sent again", q.Pending())
	}
}

func TestALostAnswerSendsTheSameEventAgainBeforeTheNext(t *testing.T) {
	r := &receiver{forget: 1}
	q := open(t, "", r, 0)
	add(t, q, "chat:1", "join 7", "leave 7")
	flush(q)
	flush(q)
	want(t, r, "join 7", "join 7", "leave 7")
}

func TestARefusedEventHoldsBackItsChatOnly(t *testing.T) {
	r := &receiver{later: "one"}
	q := open(t, "", r, 0)
	add(t, q, "chat:1", "one", "two")
	add(t, q, "chat:2", "three")
	flush(q)
	want(t, r, "three")
	if q.Pending() != 2 {
		t.Fatalf("pending %d", q.Pending())
	}
}

func TestAFullQueueRefusesLoudlyButKeepsCoverageChanges(t *testing.T) {
	var logged strings.Builder
	path := filepath.Join(t.TempDir(), "outbox.jsonl")
	r := &receiver{down: true}
	q, err := Open(Options{Path: path, Send: r.send, Max: 2, Log: slog.New(slog.NewTextHandler(&logged, nil))})
	if err != nil {
		t.Fatal(err)
	}
	add(t, q, "chat:1", "a", "b")
	if err := q.Add("join", "chat:1", "c", false); !errors.Is(err, ErrFull) {
		t.Fatalf("%v", err)
	}
	if !strings.Contains(logged.String(), "level=ERROR") || !strings.Contains(logged.String(), "OUTBOX FULL") {
		t.Fatalf("not loud: %s", logged.String())
	}
	if err := q.Add("standing", "chat:1", "lost", true); err != nil {
		t.Fatal(err)
	}
	_ = q.Close()
	// Restarted with a full queue: everything is still there, in order.
	q = open(t, path, r, 2)
	if q.Pending() != 3 {
		t.Fatalf("pending %d", q.Pending())
	}
	r.down = false
	flush(q)
	want(t, r, "a", "b", "lost")
}

// disk is a journal that runs out of room in the middle of one write.
type disk struct {
	journal
	full    bool
	noTrunc bool
}

func (d *disk) Write(p []byte) (int, error) {
	if d.full {
		d.full = false
		n, _ := d.journal.Write(p[:len(p)/2])
		return n, errors.New("no space left on device")
	}
	return d.journal.Write(p)
}

func (d *disk) Truncate(n int64) error {
	if d.noTrunc {
		return errors.New("truncate failed")
	}
	return d.journal.Truncate(n)
}

func TestAHalfWrittenRecordDoesNotTakeTheNextOneWithIt(t *testing.T) {
	for _, noTrunc := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "outbox.jsonl")
		r := &receiver{down: true}
		q := open(t, path, r, 0)
		add(t, q, "chat:1", "first")
		d := &disk{journal: q.file, noTrunc: noTrunc}
		q.file = d
		d.full = true
		add(t, q, "chat:1", "half")
		add(t, q, "chat:1", "after")
		_ = q.Close()
		q = open(t, path, r, 0)
		r.down = false
		flush(q)
		// "half" was never written whole; what is before and after it survives.
		want(t, r, "first", "after")
	}
}
