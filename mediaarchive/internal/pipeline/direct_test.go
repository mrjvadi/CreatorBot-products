package pipeline_test

import (
	"context"
	"strings"
	"testing"
	"time"

	archivev1 "github.com/mrjvadi/platform-contracts/archive/v1"

	"github.com/mrjvadi/mediaarchive/internal/fakeagent"
	"github.com/mrjvadi/mediaarchive/internal/store"
	"github.com/mrjvadi/mediaarchive/internal/tg"
)

func TestADirectFilePostIsForwardedOnceAndAppearsInTheCatalog(t *testing.T) {
	e := newEnv(t)
	e.ag.On("read_messages", readsFrom("@src", []map[string]any{
		fileMsg(10, "Inception.2010.1080p.BluRay.mkv", 4_000_000_000, "🎬 Inception 2010\n@promo https://t.me/ads"),
	})).On("forward_messages", forwards())
	e.steps(6)

	if n := e.ag.Count("forward_messages"); n != 1 {
		t.Fatalf("forwarded %d times", n)
	}
	fw := e.ag.Calls()[len(e.ag.Calls())-1]
	_ = fw
	var got fakeagent.Call
	for _, c := range e.ag.Calls() {
		if c.Tool == "forward_messages" {
			got = c
		}
	}
	if got.Args.Str("from_peer") != "@src" || got.Args.Str("to_peer") != "-1006025973267" {
		t.Fatalf("forward args %v", got.Args)
	}
	it := e.item(10, 0)
	if it.State != store.StatePublished || it.Title != "Inception" || it.Year != 2010 || it.Quality != "1080" {
		t.Fatalf("item %+v", it)
	}
	as, more, err := e.st.Catalog(context.Background(), 0, 10)
	if err != nil || more || len(as) != 1 {
		t.Fatalf("catalog %v %v %v", as, more, err)
	}
	if a := as[0]; a.State != "published" || a.GroupChat != group || len(a.MessageIDs) != 1 || a.MessageIDs[0] != 501 ||
		a.Kind != "film" || a.Caption != "🎬 Inception 2010" {
		t.Fatalf("asset %+v", a)
	}
}

func TestAPostThatIsNeitherAFileNorABotLinkIsSkippedWithAReason(t *testing.T) {
	e := newEnv(t)
	e.ag.On("read_messages", readsFrom("@src", []map[string]any{
		textMsg(3, "ساعت پخش تغییر کرد"), map[string]any{"id": 2, "service": "PinMessage"}, textMsg(1, "see t.me/somechannel/12"),
	}))
	e.steps(3)
	for _, id := range []int64{1, 2, 3} {
		it := e.item(id, 0)
		if it.State != store.StateSkipped || it.Reason == "" {
			t.Fatalf("post %d: %+v", id, it)
		}
	}
	if e.ag.Count("forward_messages") != 0 {
		t.Fatal("something was forwarded")
	}
}

func TestAnUnsureTitleWaitsForAPersonAndPublishesAfterApproval(t *testing.T) {
	e := newEnv(t)
	e.ag.On("read_messages", readsFrom("@src", []map[string]any{fileMsg(7, "video_0231.mp4", 900, "")})).
		On("forward_messages", forwards())
	e.steps(4)
	it := e.item(7, 0)
	if it.State != store.StateReview || it.Reason != "low_confidence" {
		t.Fatalf("%+v", it)
	}
	if e.ag.Count("forward_messages") != 0 {
		t.Fatal("an unreviewed file was forwarded")
	}
	ctx := context.Background()
	if _, err := e.st.FixMeta(ctx, it.ID, store.Meta{Kind: "series", Title: "سقوط", Quality: "720", Season: 2, Episode: 3, GroupKey: "s|سقوط"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.Decide(ctx, it.ID, true); err != nil {
		t.Fatal(err)
	}
	e.steps(3)
	as, _, _ := e.st.Catalog(ctx, 0, 10)
	if len(as) != 1 || as[0].Title != "سقوط" || as[0].Season != 2 || as[0].Episode != 3 {
		t.Fatalf("%+v", as)
	}
}

func TestTheSameFileTwiceIsPublishedOnceAndEveryQualityOfAFilmIsKept(t *testing.T) {
	e := newEnv(t)
	e.ag.On("read_messages", readsFrom("@src", []map[string]any{
		fileMsg(30, "Dune.2021.720p.mkv", 777, ""),   // same file as 20
		fileMsg(25, "Dune.2021.1080p.mkv", 1500, ""), // another quality: kept
		fileMsg(20, "Dune.2021.720p.mkv", 777, ""),   // first seen
		fileMsg(10, "Dune.2021.480p.mkv", 300, ""),   // another quality: kept
	})).On("forward_messages", forwards())
	e.steps(14)
	as, _, _ := e.st.Catalog(context.Background(), 0, 50)
	got := map[string]int{}
	for _, a := range as {
		if a.State != "published" {
			t.Fatalf("withdrawn: %+v", a)
		}
		got[a.Quality]++
	}
	if len(as) != 3 || got["480"] != 1 || got["720"] != 1 || got["1080"] != 1 {
		t.Fatalf("catalog %v", got)
	}
	if as[0].GroupKey == "" || as[0].GroupKey != as[1].GroupKey || as[1].GroupKey != as[2].GroupKey {
		t.Fatalf("the qualities are not one group: %q %q %q", as[0].GroupKey, as[1].GroupKey, as[2].GroupKey)
	}
	dup := e.item(20, 0)
	if dup.State != store.StateDuplicate || !strings.HasPrefix(dup.Reason, "same_file") {
		t.Fatalf("%+v", dup)
	}
}

func TestAnAssetWithdrawnByAnOperatorStaysInTheCatalogAsWithdrawnWithANewCursor(t *testing.T) {
	e := newEnv(t)
	e.ag.On("read_messages", readsFrom("@src", []map[string]any{fileMsg(10, "Heat.1995.1080p.mkv", 100, "")})).
		On("forward_messages", forwards())
	e.steps(5)
	ctx := context.Background()
	as, _, _ := e.st.Catalog(ctx, 0, 10)
	if len(as) != 1 {
		t.Fatal(as)
	}
	changed, err := e.st.Withdraw(ctx, as[0].Asset, "owner asked")
	if err != nil || !changed {
		t.Fatalf("%v %v", changed, err)
	}
	if again, _ := e.st.Withdraw(ctx, as[0].Asset, "again"); again {
		t.Fatal("a repeat changed something")
	}
	after, _, _ := e.st.Catalog(ctx, as[0].Cursor, 10)
	if len(after) != 1 || after[0].State != archivev1.StateWithdrawn || after[0].Cursor <= as[0].Cursor {
		t.Fatalf("%+v", after)
	}
}

var _ = tg.CodeTimeout
var _ = time.Second
