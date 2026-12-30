package pipeline_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/mrjvadi/mediaarchive/internal/store"
)

// withIdentity adds what tgagent reports beyond the old summary: the media id,
// the album id and the protected-content flag.
func withIdentity(m map[string]any, mediaID, groupID string, noForwards bool) map[string]any {
	m["media"].(map[string]any)["id"] = mediaID
	if groupID != "" {
		m["grouped_id"] = groupID
	}
	if noForwards {
		m["noforwards"] = true
	}
	return m
}

func forwardedIDs(e *env) [][]int {
	var out [][]int
	for _, c := range callsOf(e, "forward_messages") {
		var ids []int
		for _, v := range c.Args["message_ids"].([]any) {
			ids = append(ids, int(v.(float64)))
		}
		out = append(out, ids)
	}
	return out
}

func TestAnAlbumOfThreeIsOneAssetForwardedInOneCall(t *testing.T) {
	e := newEnv(t)
	e.ag.On("read_messages", readsFrom("@src", []map[string]any{
		withIdentity(fileMsg(42, "Dune.2021.1080p.part3.mkv", 300, "Dune 2021 1080p"), "903", "alb1", false),
		withIdentity(fileMsg(41, "Dune.2021.1080p.part2.mkv", 200, ""), "902", "alb1", false),
		withIdentity(fileMsg(40, "Dune.2021.1080p.part1.mkv", 100, ""), "901", "alb1", false),
	})).On("forward_messages", forwards())
	e.steps(8)

	got := forwardedIDs(e)
	if len(got) != 1 || len(got[0]) != 3 || got[0][0] != 40 || got[0][1] != 41 || got[0][2] != 42 {
		t.Fatalf("forward calls %v", got)
	}
	it := e.item(40, 0)
	if it.State != store.StatePublished || len(it.AlbumIDs) != 3 || !strings.HasPrefix(it.Fingerprint, "a:") {
		t.Fatalf("%+v", it)
	}
	items, _, err := e.st.Items(context.Background(), store.ItemFilter{SourceID: e.src.ID, Limit: 50})
	if err != nil || len(items) != 1 {
		t.Fatalf("an album must be one item: %d %v", len(items), err)
	}
	if it.PostText != "Dune 2021 1080p" {
		t.Fatalf("the album keeps the caption of the member that has one: %q", it.PostText)
	}
	as, _, _ := e.st.Catalog(context.Background(), 0, 10)
	if len(as) != 1 || len(as[0].MessageIDs) != 3 {
		t.Fatalf("catalog %+v", as)
	}
}

func TestAProtectedPostIsMarkedBeforeAnyForwardIsTried(t *testing.T) {
	e := newEnv(t)
	e.ag.On("read_messages", readsFrom("@src", []map[string]any{
		withIdentity(fileMsg(50, "Heat.1995.1080p.mkv", 900, "Heat 1995"), "950", "", true),
	})).On("forward_messages", forwards())
	e.steps(6)
	it := e.item(50, 0)
	if it.State != store.StateProtected || it.Reason != "protected_content" {
		t.Fatalf("%+v", it)
	}
	if n := e.ag.Count("forward_messages"); n != 0 {
		t.Fatalf("a protected post was forwarded %d times", n)
	}
}

func TestTheSameMediaIdIsTheSameFileWhateverItIsNamedOrSized(t *testing.T) {
	e := newEnv(t)
	e.ag.On("read_messages", readsFrom("@src", []map[string]any{
		withIdentity(fileMsg(61, "Dune.2021.720p.mkv", 777, ""), "m-1", "", false),
		// Better looking quality, but the same Telegram file.
		withIdentity(fileMsg(60, "Dune.2021.1080p.mkv", 1500, ""), "m-1", "", false),
	})).On("forward_messages", forwards())
	e.steps(8)
	if n := e.ag.Count("forward_messages"); n != 1 {
		t.Fatalf("forwarded %d times", n)
	}
	dup := e.item(60, 0)
	if dup.State != store.StateDuplicate || !strings.HasPrefix(dup.Reason, "same_file") {
		t.Fatalf("%+v", dup)
	}
}

func TestAnAlbumFromABotIsOneItemForwardedTogether(t *testing.T) {
	e := newEnv(t)
	botScript(e,
		withIdentity(fileMsg(103, "Parasite.2019.1080p.part1.mkv", 5000, "Parasite 2019 1080p"), "a1", "bot-alb", false),
		withIdentity(fileMsg(104, "Parasite.2019.1080p.part2.mkv", 5001, ""), "a2", "bot-alb", false),
		withIdentity(fileMsg(105, "Parasite.2019.1080p.part3.mkv", 5002, ""), "a3", "bot-alb", false),
	)
	e.steps(24)
	got := forwardedIDs(e)
	if len(got) != 1 || len(got[0]) != 3 || got[0][0] != 103 || got[0][2] != 105 {
		t.Fatalf("forward calls %v", got)
	}
	items, _, err := e.st.Items(context.Background(), store.ItemFilter{SourceID: e.src.ID, Limit: 50})
	if err != nil || len(items) != 1 || len(items[0].AlbumIDs) != 3 {
		t.Fatalf("an album must be one item without extra parts: %d %v", len(items), err)
	}
}

func albumMsg(id int, group string) map[string]any {
	return withIdentity(fileMsg(id, "Dune.2021.1080p.part"+strconv.Itoa(id)+".mkv", int64(100+id), ""), "mid"+strconv.Itoa(id), group, false)
}

func postIDs(t *testing.T, e *env) map[int64]store.Item {
	t.Helper()
	items, _, err := e.st.Items(context.Background(), store.ItemFilter{SourceID: e.src.ID, Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	out := map[int64]store.Item{}
	for _, it := range items {
		out[it.PostID] = it
	}
	return out
}

func TestAnAlbumStillArrivingAtTheNewestEndWaitsAndStaysOneAsset(t *testing.T) {
	e := newEnv(t)
	hist := []map[string]any{albumMsg(41, "g"), albumMsg(40, "g"), textMsg(39, "chatter")}
	e.ag.On("read_messages", readsFrom("@src", hist)).On("forward_messages", forwards())
	e.steps(1)
	src, _ := e.st.Source(context.Background(), e.src.ID)
	if _, ok := postIDs(t, e)[40]; ok || src.Cursor != 39 {
		t.Fatalf("a half-seen album must wait; cursor %d", src.Cursor)
	}
	// the third member arrives: the album grew, so it still waits
	hist = append([]map[string]any{albumMsg(42, "g")}, hist...)
	e.ag.On("read_messages", readsFrom("@src", hist))
	e.steps(1)
	if _, ok := postIDs(t, e)[40]; ok {
		t.Fatal("a growing album was committed")
	}
	e.steps(1) // nothing new: it is complete
	it, ok := postIDs(t, e)[40]
	src, _ = e.st.Source(context.Background(), e.src.ID)
	if !ok || len(it.AlbumIDs) != 3 || src.Cursor != 42 {
		t.Fatalf("%+v cursor %d", it, src.Cursor)
	}
	e.steps(8)
	if got := forwardedIDs(e); len(got) != 1 || len(got[0]) != 3 {
		t.Fatalf("forward calls %v", got)
	}
}

func TestAnAlbumCutByThePageEdgeWalkingBackIsReadWholeAndOnce(t *testing.T) {
	e := newEnv(t)
	e.page = 3
	e.build()
	hist := []map[string]any{textMsg(8, "x"), albumMsg(7, "g"), albumMsg(6, "g"), albumMsg(5, "g"),
		textMsg(4, "x"), textMsg(3, "x"), textMsg(2, "x"), textMsg(1, "x")}
	e.ag.On("read_messages", readsFrom("@src", hist)).On("forward_messages", forwards())
	e.steps(1) // first read 8,7,6: the album's old edge is cut, so 7 and 6 wait
	src, _ := e.st.Source(context.Background(), e.src.ID)
	if got := postIDs(t, e); len(got) != 1 || src.Cursor != 8 || src.BackfillCursor != 8 {
		t.Fatalf("%v cursors %+v", got, src)
	}
	e.steps(12)
	src, _ = e.st.Source(context.Background(), e.src.ID)
	got := postIDs(t, e)
	if !src.BackfillDone || len(got) != 6 {
		t.Fatalf("done=%v posts %d", src.BackfillDone, len(got))
	}
	if a := got[5]; len(a.AlbumIDs) != 3 || a.AlbumIDs[0] != 5 {
		t.Fatalf("album %+v", a)
	}
	for _, id := range []int64{6, 7} {
		if _, ok := got[id]; ok {
			t.Fatalf("album member %d became its own post", id)
		}
	}
}
