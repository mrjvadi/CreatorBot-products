package pipeline_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"sync"

	"github.com/mrjvadi/mediaarchive/internal/fakeagent"
	"github.com/mrjvadi/mediaarchive/internal/tg"
)

// fakeBot is a scripted source bot: it keeps a conversation (messages with
// ids), answers the start message with its first reply, and reacts to a
// pressed button with whatever the test registered for that label. It records
// every press so a test can prove none was made twice.
type fakeBot struct {
	mu      sync.Mutex
	peer    string
	nextID  int
	msgs    map[int]map[string]any
	onStart func(b *fakeBot)
	onPress map[string]func(b *fakeBot, msgID int)
	// anyPress answers a press no onPress entry knows.
	anyPress func(b *fakeBot, msgID int, label string)
	presses  []string // "<message id>|<label>"
}

func newFakeBot(peer string) *fakeBot {
	return &fakeBot{peer: peer, nextID: 100, msgs: map[int]map[string]any{}, onPress: map[string]func(*fakeBot, int){}}
}

// add appends a message to the conversation and returns its id.
func (b *fakeBot) add(m map[string]any) int {
	b.nextID++
	m["id"] = b.nextID
	b.msgs[b.nextID] = m
	return b.nextID
}

// edit replaces the markup of a message in place, as a bot paging a list does.
func (b *fakeBot) edit(id int, markup map[string]any) {
	b.msgs[id]["reply_markup"] = markup
}

func buttons(labels ...string) map[string]any {
	var rows []any
	for i, l := range labels {
		rows = append(rows, []any{map[string]any{"row": i, "col": 0, "text": l, "kind": "callback"}})
	}
	return map[string]any{"kind": "inline", "rows": rows}
}

// episodeFile is a bot's file message for one episode.
func episodeFile(season, ep int, quality string) map[string]any {
	name := "Dark.S" + pad(season) + "E" + pad(ep) + "." + quality + "p.mkv"
	return fileMsg(0, name, int64(1000*season+10*ep+len(quality)), "Dark S"+pad(season)+"E"+pad(ep))
}

func pad(n int) string { return fmt.Sprintf("%02d", n) }

// install scripts the agent for this bot.
func (b *fakeBot) install(ag *fakeagent.Fake) {
	hook := func(tool string, h fakeagent.Handler) {
		prev := ag.Handler(tool)
		ag.On(tool, func(a fakeagent.Args) (any, error) {
			if a.Str("peer") == b.peer {
				return h(a)
			}
			if prev != nil {
				return prev(a)
			}
			return messages(), nil
		})
	}
	hook("send_message", func(a fakeagent.Args) (any, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.onStart != nil {
			b.onStart(b)
		}
		return map[string]any{"ok": true, "message_id": 100}, nil
	})
	hook("read_messages", func(a fakeagent.Args) (any, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		var ids []int
		for id := range b.msgs {
			if id > a.Int("min_id") {
				ids = append(ids, id)
			}
		}
		sort.Sort(sort.Reverse(sort.IntSlice(ids)))
		var out []map[string]any
		for _, id := range ids {
			out = append(out, b.msgs[id])
		}
		return messages(out...), nil
	})
	hook("wait_for_message", func(a fakeagent.Args) (any, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		best := 0
		for id := range b.msgs {
			if id > a.Int("after_id") && (best == 0 || id < best) {
				best = id
			}
		}
		if best == 0 {
			return map[string]any{"timed_out": true}, nil
		}
		return map[string]any{"event": "new", "message": b.msgs[best]}, nil
	})
	hook("get_message", func(a fakeagent.Args) (any, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		return map[string]any{"message": b.msgs[a.Int("id")]}, nil
	})
	hook("click_button", func(a fakeagent.Args) (any, error) {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.presses = append(b.presses, strconv.Itoa(a.Int("message_id"))+"|"+a.Str("text"))
		if f := b.onPress[a.Str("text")]; f != nil {
			f(b, a.Int("message_id"))
		} else if b.anyPress != nil {
			b.anyPress(b, a.Int("message_id"), a.Str("text"))
		}
		return map[string]any{"ok": true, "kind": "callback", "answered": true}, nil
	})
	ag.On("join", func(fakeagent.Args) (any, error) { return map[string]any{"ok": true}, nil })
}

// pressed is every press made, in order.
func (b *fakeBot) pressed() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.presses...)
}

// message reads a conversation message the way the pipeline sees it.
func (b *fakeBot) message(id int) tg.Message {
	b.mu.Lock()
	defer b.mu.Unlock()
	raw, _ := json.Marshal(b.msgs[id])
	var m tg.Message
	_ = json.Unmarshal(raw, &m)
	return m
}

// repeated names the first value that appears twice.
func repeated(xs []string) string {
	seen := map[string]bool{}
	for _, x := range xs {
		if seen[x] {
			return x
		}
		seen[x] = true
	}
	return ""
}

// history is a source channel that grows while a test runs.
type history struct {
	mu    sync.Mutex
	posts []map[string]any // newest first
}

func (h *history) add(m map[string]any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.posts = append([]map[string]any{m}, h.posts...)
}

func (h *history) reads(peer string) fakeagent.Handler {
	return func(a fakeagent.Args) (any, error) {
		h.mu.Lock()
		snap := append([]map[string]any(nil), h.posts...)
		h.mu.Unlock()
		return readsFrom(peer, snap)(a)
	}
}

// until steps the worker until cond holds or max steps pass.
func (e *env) until(max int, cond func() bool) bool {
	e.t.Helper()
	for i := 0; i < max; i++ {
		if cond() {
			return true
		}
		e.steps(1)
	}
	return cond()
}

// published counts the published assets of the catalog.
func (e *env) published() int {
	as, _, err := e.st.Catalog(context.Background(), 0, 500)
	if err != nil {
		e.t.Fatal(err)
	}
	n := 0
	for _, a := range as {
		if a.State == "published" {
			n++
		}
	}
	return n
}
