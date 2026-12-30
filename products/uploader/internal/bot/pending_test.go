package bot

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/redisx"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

func TestPendingDataIsCanonicalAndComparable(t *testing.T) {
	a := pendingState{kind: pendingAttach}.With("b", "2").With("a", "1")
	b := pendingState{kind: pendingAttach}.With("a", "1").With("b", "2")
	if a != b {
		t.Fatalf("the same data in a different order must compare equal: %q vs %q", a.data, b.data)
	}
	if v, ok := a.Get("a"); !ok || v != "1" {
		t.Fatal(v, ok)
	}
	if _, ok := a.Get("zz"); ok {
		t.Fatal("absent key")
	}
	if (pendingState{}).Map() != nil {
		t.Fatal("no data is a nil map")
	}
}

func TestARegisteredKindTravelsByNameAndSurvivesRedis(t *testing.T) {
	k := RegisterPending("pendingtest_kind", func(context.Context, *Bot, *tg.Message, pendingState) bool { return true })
	if k < pendingFirstRegistered {
		t.Fatalf("registered kinds start at %d, got %d", pendingFirstRegistered, k)
	}
	want := pendingState{kind: k, codeID: "c1", slug: "abc"}.With("note", "hi")

	// The wire carries the name, not the number.
	raw, _ := json.Marshal(want.toWire())
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	if m["name"] != "pendingtest_kind" || m["kind"] != float64(0) {
		t.Fatalf("wire: %s", raw)
	}

	r, err := redisx.Open(context.Background(), redisURL(t), "uploader:pendingtest")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for name, st := range map[string]State{"redis": NewRedisState(r), "memory": NewMemoryState(nil)} {
		if err := st.Set(context.Background(), 9, want, time.Minute); err != nil {
			t.Fatal(name, err)
		}
		got, ok, err := st.Get(context.Background(), 9)
		if err != nil || !ok || got != want {
			t.Fatalf("%s round trip: %+v %v %v", name, got, ok, err)
		}
	}

	// A kind this build does not know is no conversation, not an error.
	if _, ok := (wire{Name: "from-a-newer-build"}).state(); ok {
		t.Fatal("an unknown kind must read as not pending")
	}
}
