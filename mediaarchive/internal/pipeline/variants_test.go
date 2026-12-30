package pipeline_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/mrjvadi/mediaarchive/internal/fakeagent"
	"github.com/mrjvadi/mediaarchive/internal/pipeline"
	"github.com/mrjvadi/mediaarchive/internal/store"
)

// seasonPostMap is a season post of n episodes as tgagent reports it, with its
// text links.
func seasonPostMap(t *testing.T, id, episodes int) map[string]any {
	t.Helper()
	post := pipeline.SeasonPost(episodes)
	post.ID = id
	raw, err := json.Marshal(post)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m["id"] = id // the scripted channel reads ids as ints
	return m
}

func TestASeasonPostGivesSubAndDubOfEveryEpisodeAsSeparateAssetsOfOneGroup(t *testing.T) {
	e := newEnv(t)
	const episodes = 3
	bot := newFakeBot("@MovieBot")
	n := 0
	bot.onStart = func(b *fakeBot) {
		n++
		clear(b.msgs) // a new conversation: one file for this link
		b.add(fileMsg(0, fmt.Sprintf("clip_%d.mp4", n), int64(7000+n), ""))
	}
	hist := &history{}
	hist.add(seasonPostMap(t, 20, episodes))
	e.ag.On("read_messages", hist.reads("@src")).On("forward_messages", forwards())
	bot.install(e.ag)

	if !e.until(2000, func() bool { return e.published() == 2*episodes }) {
		t.Fatalf("published %d", e.published())
	}
	as, _, err := e.st.Catalog(context.Background(), 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	type id struct {
		ep      int
		variant string
	}
	seen := map[id]bool{}
	for _, a := range as {
		if a.Kind != "series" || a.Season != 5 || a.Title != "اصیل ها · Originals" || a.Year != 2018 || a.GroupKey != "s|originals" {
			t.Errorf("asset %+v", a)
		}
		k := id{a.Episode, a.Variant}
		if seen[k] {
			t.Errorf("two assets for episode %d %s", a.Episode, a.Variant)
		}
		seen[k] = true
	}
	for ep := 1; ep <= episodes; ep++ {
		for _, v := range []string{"sub", "dub"} {
			if !seen[id{ep, v}] {
				t.Errorf("missing episode %d %s", ep, v)
			}
		}
	}
	assertForwardedOnce(t, e)
}

func TestSkippedPostsAreReadAgainAndTakenWithoutRepeatingAnything(t *testing.T) {
	e := newEnv(t)
	bot := newFakeBot("@MovieBot")
	n := 0
	bot.onStart = func(b *fakeBot) {
		n++
		clear(b.msgs) // a new conversation: one file for this link
		b.add(fileMsg(0, fmt.Sprintf("clip_%d.mp4", n), int64(8000+n), ""))
	}
	full := seasonPostMap(t, 20, 2)
	// What an older tgagent reported: the text, no links.
	bare := map[string]any{"id": 20, "text": full["text"]}
	hist := &history{}
	hist.add(bare)
	e.ag.On("read_messages", hist.reads("@src")).On("forward_messages", forwards())
	bot.install(e.ag)
	ctx := context.Background()
	e.steps(8)
	if it := e.item(20, 0); it.State != store.StateSkipped || it.Reason != pipeline.ReasonNoFile {
		t.Fatalf("%+v", it)
	}

	// tgagent now gives the links: the post is read again by id.
	hook := e.ag.Handler("get_message")
	e.ag.On("get_message", func(a fakeagent.Args) (any, error) {
		if a.Str("peer") == "@src" && a.Int("id") == 20 {
			return map[string]any{"message": full}, nil
		}
		return hook(a)
	})
	queued, err := e.st.QueueReprocess(ctx, e.src.ID, pipeline.ReasonNoFile)
	if err != nil || queued != 1 {
		t.Fatalf("queued %d %v", queued, err)
	}
	if again, _ := e.st.QueueReprocess(ctx, e.src.ID, pipeline.ReasonNoFile); again != 0 {
		t.Fatalf("a second command queued %d", again)
	}
	if !e.until(2000, func() bool { return e.published() == 4 }) {
		t.Fatalf("published %d", e.published())
	}
	assertForwardedOnce(t, e)
}

func TestOnlyPostsSkippedForHavingNothingAreReprocessed(t *testing.T) {
	e := newEnv(t)
	hist := &history{}
	hist.add(textMsg(21, "hello"))
	hist.add(map[string]any{"id": 22, "service": "PinMessage"})
	e.ag.On("read_messages", hist.reads("@src"))
	e.steps(6)
	n, err := e.st.QueueReprocess(context.Background(), e.src.ID, pipeline.ReasonNoFile)
	if err != nil || n != 1 {
		t.Fatalf("queued %d %v", n, err)
	}
	if it := e.item(22, 0); it.State != store.StateSkipped || it.Reason != pipeline.ReasonServiceMessage {
		t.Fatalf("a service message must stay skipped: %+v", it)
	}
}
