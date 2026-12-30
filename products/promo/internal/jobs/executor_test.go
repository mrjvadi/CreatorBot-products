package jobs_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/promo/internal/jobs"
)

var t0 = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

// memQueue is a Queue in memory; enough to see what the executor asks of it.
type memQueue struct {
	mu   sync.Mutex
	jobs map[int64]*memJob
}

type memJob struct {
	jobs.Job
	state, why string
}

func newQueue(js ...jobs.Job) *memQueue {
	q := &memQueue{jobs: map[int64]*memJob{}}
	for _, j := range js {
		q.jobs[j.ID] = &memJob{Job: j, state: "pending"}
	}
	return q
}

func (q *memQueue) Claim(_ context.Context, now time.Time, _ time.Duration, n int) ([]jobs.Job, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	var out []jobs.Job
	for id := int64(1); id <= int64(len(q.jobs)) && len(out) < n; id++ {
		if j := q.jobs[id]; j.state == "pending" && !j.RunAt.After(now) {
			j.state = "running"
			j.Attempts++
			out = append(out, j.Job)
		}
	}
	return out, nil
}
func (q *memQueue) set(id int64, state, why string, at time.Time, attempts int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	j := q.jobs[id]
	j.state, j.why = state, why
	if !at.IsZero() {
		j.RunAt = at
	}
	if attempts >= 0 {
		j.Attempts = attempts
	}
}
func (q *memQueue) Complete(_ context.Context, id int64) error {
	q.set(id, "done", "", time.Time{}, -1)
	return nil
}
func (q *memQueue) Retry(_ context.Context, id int64, at time.Time, why string) error {
	q.set(id, "pending", why, at, -1)
	return nil
}
func (q *memQueue) Defer(_ context.Context, id int64, at time.Time) error {
	q.set(id, "pending", "", at, q.state(id).Attempts-1)
	return nil
}
func (q *memQueue) Fail(_ context.Context, id int64, why string) error {
	q.set(id, "failed", why, time.Time{}, -1)
	return nil
}
func (q *memQueue) state(id int64) memJob { q.mu.Lock(); defer q.mu.Unlock(); return *q.jobs[id] }

type steps struct {
	mu   sync.Mutex
	runs []int64
	out  func(jobs.Job) jobs.Outcome
}

func (s *steps) Run(_ context.Context, j jobs.Job) jobs.Outcome {
	s.mu.Lock()
	s.runs = append(s.runs, j.ID)
	s.mu.Unlock()
	if s.out == nil {
		return jobs.Outcome{}
	}
	return s.out(j)
}

type health struct{ lost []int64 }

func (h *health) Lost(_ context.Context, chat int64, _ error) { h.lost = append(h.lost, chat) }

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func rig(q jobs.Queue, s jobs.Steps, h jobs.Health, c *clock) *jobs.Executor {
	return jobs.NewExecutor(q, s, jobs.NewLimiter(jobs.Limits{PerChatGap: time.Second, PerChatPerMinute: 18, GlobalPerSecond: 20}), h,
		jobs.DefaultConfig(), c.now, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func job(id, chat int64) jobs.Job { return jobs.Job{ID: id, Kind: jobs.Send, Chat: chat, RunAt: t0} }

func TestBackoffDoublesFromThirtySecondsUpToFifteenMinutes(t *testing.T) {
	want := []time.Duration{30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 15 * time.Minute, 15 * time.Minute}
	for i, w := range want {
		if got := jobs.Backoff(i + 1); got != w {
			t.Errorf("attempt %d: %v, want %v", i+1, got, w)
		}
	}
}

func TestATransientFailureRetriesWithBackoffAndGivesUpAtTheLimit(t *testing.T) {
	q, c := newQueue(job(1, -1)), &clock{t0}
	st := &steps{out: func(jobs.Job) jobs.Outcome { return jobs.Outcome{Action: jobs.Transient, Err: errors.New("net")} }}
	e := rig(q, st, &health{}, c)
	for attempt := 1; attempt <= 8; attempt++ {
		if n, _ := e.Tick(context.Background()); n != 1 {
			t.Fatalf("attempt %d: claimed %d", attempt, n)
		}
		got := q.state(1)
		if attempt < 8 && (got.state != "pending" || !got.RunAt.Equal(c.t.Add(jobs.Backoff(attempt)))) {
			t.Fatalf("attempt %d: %+v", attempt, got)
		}
		c.t = got.RunAt
	}
	if got := q.state(1); got.state != "failed" {
		t.Fatalf("the eighth failure should end the job: %+v", got)
	}
}

func TestA429PausesEveryChatForRetryAfterAndCostsNoAttempt(t *testing.T) {
	q, c := newQueue(job(1, -1), job(2, -2)), &clock{t0}
	first := true
	st := &steps{out: func(j jobs.Job) jobs.Outcome {
		if j.ID == 1 && first {
			first = false
			return jobs.Outcome{Action: jobs.Rate, After: 20 * time.Second, Err: errors.New("429")}
		}
		return jobs.Outcome{}
	}}
	e := rig(q, st, &health{}, c)
	_, _ = e.Tick(context.Background())
	if got := q.state(1); got.state != "pending" || got.Attempts != 0 || !got.RunAt.Equal(t0.Add(21*time.Second)) {
		t.Fatalf("the rate-limited job: %+v", got)
	}
	if got := q.state(2); got.state != "pending" {
		t.Fatalf("the other chat must wait too, not run into the limit: %+v", got)
	}
	c.t = t0.Add(10 * time.Second)
	if n, _ := e.Tick(context.Background()); n != 0 {
		t.Fatal("ran before retry_after was over")
	}
	c.t = t0.Add(22 * time.Second)
	_, _ = e.Tick(context.Background())
	if q.state(1).state != "done" || q.state(2).state != "done" {
		t.Fatal("both should have gone through after the pause")
	}
}

func TestLostRightsTellTheHealthAndEndTheJobForGood(t *testing.T) {
	q, c, h := newQueue(job(1, -7)), &clock{t0}, &health{}
	st := &steps{out: func(jobs.Job) jobs.Outcome { return jobs.Outcome{Action: jobs.Lost, Err: errors.New("403")} }}
	_, _ = rig(q, st, h, c).Tick(context.Background())
	if got := q.state(1); got.state != "failed" || len(h.lost) != 1 || h.lost[0] != -7 {
		t.Fatal(got, h.lost)
	}
}

func TestAPanicInAStepIsAFailedAttemptNotADeadWorker(t *testing.T) {
	q, c := newQueue(job(1, -1), job(2, -2)), &clock{t0}
	st := &steps{out: func(j jobs.Job) jobs.Outcome {
		if j.ID == 1 {
			panic("bug")
		}
		return jobs.Outcome{}
	}}
	_, _ = rig(q, st, &health{}, c).Tick(context.Background())
	if q.state(1).state != "pending" || q.state(2).state != "done" {
		t.Fatal(q.state(1), q.state(2))
	}
}

func TestACrowdedChatDefersAJobInsteadOfSleeping(t *testing.T) {
	q, c := newQueue(job(1, -1), job(2, -1), job(3, -2)), &clock{t0}
	st := &steps{}
	e := rig(q, st, &health{}, c)
	_, _ = e.Tick(context.Background())
	if q.state(1).state != "done" || q.state(3).state != "done" {
		t.Fatal("the first job of a chat and another chat's job go at once")
	}
	if got := q.state(2); got.state != "pending" || !got.RunAt.Equal(t0.Add(time.Second)) || got.Attempts != 0 {
		t.Fatalf("one message a second to one chat: %+v", got)
	}
}

func TestTwoExecutorsOnOneQueueRunEveryJobOnce(t *testing.T) {
	var js []jobs.Job
	for i := int64(1); i <= 30; i++ {
		js = append(js, job(i, -i)) // different chats: the limiter lets each chat through
	}
	q, c := newQueue(js...), &clock{t0}
	st := &steps{}
	// The clock stands still and one worker may take every job, so no budget may
	// defer one: a deferred job would not come due again in this test.
	lim := jobs.NewLimiter(jobs.Limits{PerChatGap: time.Second, PerChatPerMinute: 18, GlobalPerSecond: len(js)})
	var wg sync.WaitGroup
	for w := 0; w < 2; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e := jobs.NewExecutor(q, st, lim, &health{}, jobs.DefaultConfig(), c.now, slog.New(slog.NewTextHandler(io.Discard, nil)))
			for {
				if n, _ := e.Tick(context.Background()); n == 0 {
					return
				}
			}
		}()
	}
	wg.Wait()
	seen := map[int64]int{}
	for _, id := range st.runs {
		seen[id]++
	}
	if len(seen) != 30 {
		t.Fatalf("%d of 30 ran", len(seen))
	}
	for id, n := range seen {
		if n != 1 {
			t.Fatalf("job %d ran %d times", id, n)
		}
	}
}

func TestTheLimiterHoldsTheMinuteAndTheGlobalBudget(t *testing.T) {
	l := jobs.NewLimiter(jobs.Limits{PerChatGap: time.Second, PerChatPerMinute: 3, GlobalPerSecond: 4})
	if l.Take(-1, t0) != 0 || l.Take(-1, t0) == 0 {
		t.Fatal("two messages in the same second to one chat")
	}
	l.Take(-1, t0.Add(2*time.Second))
	l.Take(-1, t0.Add(4*time.Second))
	if w := l.Take(-1, t0.Add(6*time.Second)); w != 54*time.Second {
		t.Fatalf("the fourth message of the minute waits for the first to age out: %v", w)
	}
	if l.Take(-1, t0.Add(61*time.Second)) != 0 {
		t.Fatal("the minute passed")
	}
	g := jobs.NewLimiter(jobs.Limits{PerChatGap: time.Second, PerChatPerMinute: 99, GlobalPerSecond: 4})
	for chat := int64(1); chat <= 4; chat++ {
		if g.Take(-chat, t0) != 0 {
			t.Fatal("under the global budget")
		}
	}
	if g.Take(-9, t0) == 0 {
		t.Fatal("the fifth call in a second must wait")
	}
}
