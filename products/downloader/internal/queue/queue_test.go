package queue

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/downloader/internal/domain"
	"github.com/mrjvadi/products/downloader/internal/resolver"
)

func task(prio int, run func(ctx context.Context) (domain.Media, error)) *Task {
	return &Task{Priority: prio, Run: run, Done: make(chan Outcome, 1)}
}

func TestPriorityOrder(t *testing.T) {
	q := New(Config{Workers: 1, Capacity: 10})
	defer q.Close()
	release := make(chan struct{})
	var mu sync.Mutex
	var order []string
	mk := func(name string, prio int) *Task {
		return task(prio, func(ctx context.Context) (domain.Media, error) {
			mu.Lock()
			order = append(order, name)
			mu.Unlock()
			return domain.Media{Shortcode: name}, nil
		})
	}
	blocker := task(0, func(ctx context.Context) (domain.Media, error) {
		<-release
		return domain.Media{}, nil
	})
	if _, err := q.Submit(blocker); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond) // blocker is running
	free, vip, pro := mk("free", 0), mk("vip", 2), mk("pro", 1)
	for _, tk := range []*Task{free, vip, pro} {
		if _, err := q.Submit(tk); err != nil {
			t.Fatal(err)
		}
	}
	close(release)
	<-blocker.Done
	<-free.Done
	<-vip.Done
	<-pro.Done
	mu.Lock()
	defer mu.Unlock()
	if len(order) != 3 || order[0] != "vip" || order[1] != "pro" || order[2] != "free" {
		t.Fatalf("wrong order: %v", order)
	}
}

func TestBackpressureShedsFreeFirst(t *testing.T) {
	q := New(Config{Workers: 1, Capacity: 10}) // soft free limit = 8
	defer q.Close()
	release := make(chan struct{})
	blocker := task(2, func(ctx context.Context) (domain.Media, error) {
		<-release
		return domain.Media{}, nil
	})
	_, _ = q.Submit(blocker)
	time.Sleep(50 * time.Millisecond)
	noop := func(ctx context.Context) (domain.Media, error) { return domain.Media{}, nil }
	for i := 0; i < 8; i++ {
		if _, err := q.Submit(task(0, noop)); err != nil {
			t.Fatalf("free %d rejected early: %v", i, err)
		}
	}
	if _, err := q.Submit(task(0, noop)); !errors.Is(err, ErrFull) {
		t.Fatalf("free over soft limit not shed: %v", err)
	}
	if _, err := q.Submit(task(2, noop)); err != nil {
		t.Fatalf("vip should still fit: %v", err)
	}
	close(release)
}

func TestTransientRetryOnly(t *testing.T) {
	q := New(Config{Workers: 1, Capacity: 10, Retries: 2})
	defer q.Close()
	calls := 0
	flaky := task(1, func(ctx context.Context) (domain.Media, error) {
		calls++
		if calls < 3 {
			return domain.Media{}, resolver.ErrTransient
		}
		return domain.Media{Shortcode: "ok"}, nil
	})
	_, _ = q.Submit(flaky)
	if out := <-flaky.Done; out.Err != nil || calls != 3 {
		t.Fatalf("flaky: %+v calls=%d", out, calls)
	}
	calls = 0
	priv := task(1, func(ctx context.Context) (domain.Media, error) {
		calls++
		return domain.Media{}, resolver.ErrPrivate
	})
	_, _ = q.Submit(priv)
	if out := <-priv.Done; !errors.Is(out.Err, resolver.ErrPrivate) || calls != 1 {
		t.Fatalf("private must not retry: %+v calls=%d", out, calls)
	}
}
