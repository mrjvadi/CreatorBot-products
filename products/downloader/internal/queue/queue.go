// Package queue is the bounded, priority job queue in front of the
// resolver. Three lanes (VIP > Pro > Free), a hard pending cap with
// backpressure (Free is shed first, then everyone — the queue never grows
// unboundedly), per-job timeout and limited retry of transient errors.
//
// In production this maps to a JetStream stream with the same lanes/caps;
// the interface here is what the service depends on either way.
package queue

import (
	"container/heap"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/mrjvadi/products/downloader/internal/domain"
	"github.com/mrjvadi/products/downloader/internal/resolver"
)

// ErrFull is returned when backpressure rejects a job.
var ErrFull = errors.New("queue full")

// Outcome is a finished job's result.
type Outcome struct {
	Media domain.Media
	Err   error
}

// Task is one unit of resolve work.
type Task struct {
	Key      string // dedupe key (source:shortcode)
	Priority int    // higher first
	Run      func(ctx context.Context) (domain.Media, error)
	Done     chan Outcome // buffered(1), receives exactly one Outcome

	seq int64
	idx int
}

type taskHeap []*Task

func (h taskHeap) Len() int { return len(h) }
func (h taskHeap) Less(i, j int) bool {
	if h[i].Priority != h[j].Priority {
		return h[i].Priority > h[j].Priority
	}
	return h[i].seq < h[j].seq // FIFO inside a lane
}
func (h taskHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i]; h[i].idx, h[j].idx = i, j }
func (h *taskHeap) Push(x any)   { t := x.(*Task); t.idx = len(*h); *h = append(*h, t) }
func (h *taskHeap) Pop() any {
	old := *h
	t := old[len(old)-1]
	*h = old[:len(old)-1]
	return t
}

// Queue is a worker pool over a priority heap.
type Queue struct {
	mu       sync.Mutex
	cond     *sync.Cond
	h        taskHeap
	seq      int64
	capacity int // max pending
	softFree int // pending level where Free jobs start being shed
	running  int
	closed   bool
	timeout  time.Duration
	retries  int
	wg       sync.WaitGroup
}

// Config sizes the queue. Zero values get safe defaults.
type Config struct {
	Workers  int
	Capacity int
	Timeout  time.Duration
	Retries  int // extra attempts for transient errors
}

// New starts the worker pool.
func New(cfg Config) *Queue {
	if cfg.Workers <= 0 {
		cfg.Workers = 8
	}
	if cfg.Capacity <= 0 {
		cfg.Capacity = 500
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 3 * time.Minute
	}
	if cfg.Retries < 0 {
		cfg.Retries = 0
	}
	q := &Queue{capacity: cfg.Capacity, softFree: cfg.Capacity * 4 / 5,
		timeout: cfg.Timeout, retries: cfg.Retries}
	q.cond = sync.NewCond(&q.mu)
	for i := 0; i < cfg.Workers; i++ {
		q.wg.Add(1)
		go q.worker()
	}
	return q
}

// Submit enqueues t or returns ErrFull (backpressure). It returns the
// approximate queue position for the "you are in the queue" message.
func (q *Queue) Submit(t *Task) (position int, err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return 0, ErrFull
	}
	pending := q.h.Len()
	if pending >= q.capacity || (t.Priority == 0 && pending >= q.softFree) {
		return 0, ErrFull
	}
	q.seq++
	t.seq = q.seq
	if t.Done == nil {
		t.Done = make(chan Outcome, 1)
	}
	heap.Push(&q.h, t)
	q.cond.Signal()
	return pending + q.running + 1, nil
}

// Depth reports pending+running (panel/stats, ETA).
func (q *Queue) Depth() (pending, running int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.h.Len(), q.running
}

// Close stops accepting jobs and waits for workers to drain.
func (q *Queue) Close() {
	q.mu.Lock()
	q.closed = true
	q.cond.Broadcast()
	q.mu.Unlock()
	q.wg.Wait()
}

func (q *Queue) worker() {
	defer q.wg.Done()
	for {
		q.mu.Lock()
		for q.h.Len() == 0 && !q.closed {
			q.cond.Wait()
		}
		if q.h.Len() == 0 && q.closed {
			q.mu.Unlock()
			return
		}
		t := heap.Pop(&q.h).(*Task)
		q.running++
		q.mu.Unlock()

		out := q.run(t)

		q.mu.Lock()
		q.running--
		q.mu.Unlock()
		t.Done <- out
	}
}

func (q *Queue) run(t *Task) Outcome {
	var last error
	for attempt := 0; attempt <= q.retries; attempt++ {
		ctx, cancel := context.WithTimeout(context.Background(), q.timeout)
		m, err := t.Run(ctx)
		cancel()
		if err == nil {
			return Outcome{Media: m}
		}
		last = err
		// Only transient errors retry; private/not-found are final, and a
		// rate-limited resolver must cool down, not be hammered.
		if !errors.Is(err, resolver.ErrTransient) {
			break
		}
	}
	return Outcome{Err: last}
}
