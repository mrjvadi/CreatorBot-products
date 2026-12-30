package pipeline_test

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mrjvadi/products/kit/pgstore/testdb"

	"github.com/mrjvadi/mediaarchive/internal/fakeagent"
	"github.com/mrjvadi/mediaarchive/internal/pipeline"
	"github.com/mrjvadi/mediaarchive/internal/store"
	"github.com/mrjvadi/mediaarchive/internal/tg"
	"github.com/mrjvadi/mediaarchive/migrations"
)

const group int64 = -1006025973267

// clock is a test clock the test moves by hand.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

type env struct {
	t    *testing.T
	st   *store.Store
	ag   *fakeagent.Fake
	clk  *clock
	w    *pipeline.Worker
	src  store.Source
	dsn  string
	logs *syncBuf
	page int
}

// syncBuf is a log sink the test can read.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func spec() testdb.Spec {
	return testdb.Spec{Product: "mediaarchive", EnvOwner: "MEDIAARCHIVE_TEST_OWNER_DSN", AppRole: "mediaarchive_app",
		FS: migrations.FS, ProbeTable: "sources"}
}

// newEnv builds a real database, a worker over a scripted agent, and one
// running source @src.
func newEnv(t *testing.T) *env {
	t.Helper()
	db := testdb.New(t, spec())
	st, err := store.Open(context.Background(), db.AppDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	e := &env{t: t, st: st, ag: fakeagent.New(), clk: &clock{t: time.Now()}, dsn: db.AppDSN, logs: &syncBuf{}}
	e.src, err = st.SaveSource(context.Background(), 0, "@src", "acc1", 60)
	if err != nil {
		t.Fatal(err)
	}
	e.build()
	return e
}

// build (re)creates the worker, as a restart does: no in-memory state.
func (e *env) build() {
	cfg := pipeline.Config{GroupChat: group, FlowTimeout: 4 * time.Minute, PollEvery: time.Second, Settle: time.Second,
		GlobalGap: time.Millisecond, Backoff: time.Second, MaxAttempts: 3, ReadPage: e.page}
	tgFor := func(account string) pipeline.Telegram { return tg.Account{C: e.ag, Name: account} }
	e.w = pipeline.NewWorker(e.st, tgFor, cfg, e.clk.Now, slog.New(slog.NewTextHandler(e.logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
}

// steps runs n steps, advancing the clock past any wait the worker asks for.
func (e *env) steps(n int) {
	e.t.Helper()
	for i := 0; i < n; i++ {
		d := e.w.Step(context.Background(), e.src.ID)
		e.clk.Advance(d + time.Second)
	}
}

func (e *env) item(post int64, part int) store.Item {
	e.t.Helper()
	items, _, err := e.st.Items(context.Background(), store.ItemFilter{SourceID: e.src.ID, Limit: 200})
	if err != nil {
		e.t.Fatal(err)
	}
	for _, it := range items {
		if it.PostID == post && it.Part == part {
			return it
		}
	}
	e.t.Fatalf("no item for post %d part %d", post, part)
	return store.Item{}
}

// fileMsg builds a video message the way tgagent reports it.
func fileMsg(id int, name string, size int64, text string) map[string]any {
	return map[string]any{"id": id, "text": text, "media": map[string]any{"type": "video", "filename": name, "size": size, "mime": "video/x-matroska"}}
}

func textMsg(id int, text string) map[string]any { return map[string]any{"id": id, "text": text} }

func messages(ms ...map[string]any) map[string]any { return map[string]any{"messages": ms} }

// readsFrom scripts read_messages over a fixed newest-first history, honouring
// min_id and offset_id like Telegram does.
func readsFrom(peer string, history []map[string]any) fakeagent.Handler {
	return func(a fakeagent.Args) (any, error) {
		if a.Str("peer") != peer {
			return messages(), nil
		}
		var out []map[string]any
		for _, m := range history {
			id := m["id"].(int)
			if min := a.Int("min_id"); min > 0 && id <= min {
				continue
			}
			if off := a.Int("offset_id"); off > 0 && id >= off {
				continue
			}
			if out = append(out, m); len(out) == a.Int("limit") {
				break
			}
		}
		return messages(out...), nil
	}
}

// forwards scripts forward_messages: it answers with one new id per message
// forwarded, counting up from 501.
func forwards() fakeagent.Handler {
	n := 0
	return func(a fakeagent.Args) (any, error) {
		ids, _ := a["message_ids"].([]any)
		out := make([]int, len(ids))
		for i := range out {
			n++
			out[i] = 500 + n
		}
		return map[string]any{"ok": true, "new_message_ids": out}, nil
	}
}

// dump is every row of every table as text, to prove a secret is stored nowhere.
func (e *env) dump() string {
	e.t.Helper()
	ctx := context.Background()
	c, err := pgx.Connect(ctx, e.dsn)
	if err != nil {
		e.t.Fatal(err)
	}
	defer c.Close(ctx)
	var all string
	for _, tbl := range []string{"sources", "items", "assets", "settings", "audit"} {
		var s string
		if err := c.QueryRow(ctx, "select coalesce(string_agg(row_to_json(t)::text, ' '), '') from "+tbl+" t").Scan(&s); err != nil {
			e.t.Fatal(err)
		}
		all += s
	}
	return all
}
