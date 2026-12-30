package bot

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/redisx"
)

func redisURL(t *testing.T) string {
	t.Helper()
	if u := os.Getenv("REDIS_TEST_URL"); u != "" {
		return u
	}
	bin, err := exec.LookPath("redis-server")
	if err != nil {
		t.Skip("no redis")
	}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	cmd := exec.Command(bin, "--port", fmt.Sprint(port), "--save", "", "--appendonly", "no", "--loglevel", "warning")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	url := fmt.Sprintf("redis://127.0.0.1:%d/0", port)
	for i := 0; i < 100; i++ {
		if c, err := redisx.Open(context.Background(), url, "probe"); err == nil {
			_ = c.Close()
			return url
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("redis did not start")
	return ""
}

func TestStateImplementations(t *testing.T) {
	r, err := redisx.Open(context.Background(), redisURL(t), "uploader:test")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	now := time.Now()
	for name, st := range map[string]State{
		"redis":  NewRedisState(r),
		"memory": NewMemoryState(func() time.Time { return now }),
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			if _, ok, err := st.Get(ctx, 1); err != nil || ok {
				t.Fatalf("empty: %v %v", ok, err)
			}
			want := pendingState{kind: pendingAttach, codeID: "c1", slug: "abc"}
			if err := st.Set(ctx, 1, want, time.Minute); err != nil {
				t.Fatal(err)
			}
			got, ok, err := st.Get(ctx, 1)
			if err != nil || !ok || got != want {
				t.Fatalf("round trip: %+v %v %v", got, ok, err)
			}
			if _, ok, _ := st.Get(ctx, 2); ok {
				t.Fatal("another user's state")
			}
			if err := st.Del(ctx, 1); err != nil {
				t.Fatal(err)
			}
			if _, ok, _ := st.Get(ctx, 1); ok {
				t.Fatal("not deleted")
			}
			// Expiry.
			if err := st.Set(ctx, 3, want, time.Second); err != nil {
				t.Fatal(err)
			}
			now = now.Add(2 * time.Second)      // memory
			time.Sleep(1200 * time.Millisecond) // redis
			if _, ok, _ := st.Get(ctx, 3); ok {
				t.Fatal("expired state still there")
			}
		})
	}
}
