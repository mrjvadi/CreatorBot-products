package publish

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
)

func makeLink(t *testing.T, h *Hub, req memberv1.LinkCreateRequest) string {
	t.Helper()
	rep, err := h.CreateLink(context.Background(), req)
	if err != nil {
		t.Error(err)
	}
	return rep.URL
}

func TestARepeatedLinkRequestMakesNoSecondLink(t *testing.T) {
	r := newRig(t)
	path := filepath.Join(t.TempDir(), "state.json")
	r.a = r.agent(path)
	h := &Hub{}
	h.Add(r.a)
	req := memberv1.LinkCreateRequest{Caller: "ads", ChatID: -2002, Name: "camp:1:1"}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); makeLink(t, h, req) }()
	}
	wg.Wait()
	// A restart keeps the answer.
	again := &Hub{}
	again.Add(r.agent(path))
	if url := makeLink(t, again, req); url != "https://t.me/+abc" || len(r.tg.links) != 1 {
		t.Fatalf("%q, %d made", url, len(r.tg.links))
	}
}

func TestARevokedOrDifferentRequestGetsANewLink(t *testing.T) {
	r := newRig(t)
	h := &Hub{}
	h.Add(r.a)
	req := memberv1.LinkCreateRequest{Caller: "ads", ChatID: -2002, Name: "pub:1:-5", ExpiresAt: time.Now().Add(time.Hour)}
	url := makeLink(t, h, req)
	later := req
	later.ExpiresAt = req.ExpiresAt.Add(time.Hour)
	makeLink(t, h, later)
	if _, err := h.RevokeLink(context.Background(), memberv1.LinkRevokeRequest{Caller: "ads", ChatID: -2002, URL: url}); err != nil {
		t.Fatal(err)
	}
	makeLink(t, h, req)
	if len(r.tg.links) != 3 {
		t.Fatalf("%d made", len(r.tg.links))
	}
}
