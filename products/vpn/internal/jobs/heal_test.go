package jobs_test

import (
	"context"
	"testing"
)

// A service sold without a link gets it once the panel gives one; a stored
// link is never replaced by a sync.
func TestSyncFillsAMissingLinkAndKeepsAStoredOne(t *testing.T) {
	ctx := context.Background()
	r := newRig(t)
	v := r.sell("vpn_heal01", 10, 30) // stored without a link
	if r.get(v.ID).SubURL != "" {
		t.Fatal("the rig stored a link")
	}
	r.drv.Forget("vpn_heal01")
	r.j.Sync(ctx)
	if got := r.get(v.ID).SubURL; got != "" {
		t.Fatal(got)
	}
	w := r.sell("vpn_heal02", 10, 30)
	r.j.Sync(ctx)
	if got := r.get(w.ID).SubURL; got != "https://fake.example/sub/vpn_heal02" {
		t.Fatal("not filled:", got)
	}
	r.drv.Forget("vpn_heal02")
	r.j.Sync(ctx)
	if got := r.get(w.ID).SubURL; got != "https://fake.example/sub/vpn_heal02" {
		t.Fatal("a stored link was lost:", got)
	}
}
