package api_test

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	archivev1 "github.com/mrjvadi/platform-contracts/archive/v1"
	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	"github.com/mrjvadi/products/kit/pgstore/testdb"

	"github.com/mrjvadi/mediaarchive/internal/api"
	"github.com/mrjvadi/mediaarchive/internal/store"
	"github.com/mrjvadi/mediaarchive/migrations"
)

type rig struct {
	t   *testing.T
	st  *store.Store
	srv *api.Server
	pub ed25519.PublicKey
	now time.Time
}

func newRig(t *testing.T) *rig {
	t.Helper()
	db := testdb.New(t, testdb.Spec{Product: "mediaarchive", EnvOwner: "MEDIAARCHIVE_TEST_OWNER_DSN",
		AppRole: "mediaarchive_app", FS: migrations.FS, ProbeTable: "sources"})
	st, err := store.Open(context.Background(), db.AppDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	pub, priv, _ := ed25519.GenerateKey(nil)
	r := &rig{t: t, st: st, pub: pub, now: time.Now()}
	r.srv = api.New(st, priv, func() time.Time { return r.now }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return r
}

// call sends a request body to a subject's handler and decodes the envelope.
func call[Res any](r *rig, subject string, req any) (Res, *errorsv1.Error) {
	r.t.Helper()
	body, _ := json.Marshal(req)
	out, err := r.srv.Handlers()[subject](context.Background(), body)
	if err != nil {
		r.t.Fatal(err)
	}
	raw, _ := json.Marshal(out)
	var env errorsv1.Reply[Res]
	if err := json.Unmarshal(raw, &env); err != nil {
		r.t.Fatal(err)
	}
	res, uerr := env.Unpack()
	if uerr != nil {
		var e *errorsv1.Error
		_ = asError(uerr, &e)
		return res, e
	}
	return res, nil
}

func asError(err error, t **errorsv1.Error) bool { return errors.As(err, t) }

// publishN fills the catalog with n assets through the store.
func (r *rig) publishN(n int) {
	r.t.Helper()
	ctx := context.Background()
	src, err := r.st.SaveSource(ctx, 0, "@s", "acc", 10)
	if err != nil {
		r.t.Fatal(err)
	}
	var posts []store.Post
	for i := 1; i <= n; i++ {
		posts = append(posts, store.Post{ID: int64(i), State: store.StateReady, Step: "publish", File: &store.PostFile{Chat: "@s", MsgID: int64(i)}})
	}
	if err := r.st.IngestPage(ctx, src.ID, store.Page{Posts: posts, Cursor: int64(n)}); err != nil {
		r.t.Fatal(err)
	}
	items, _, _ := r.st.Items(ctx, store.ItemFilter{SourceID: src.ID, Limit: 200})
	for _, it := range items {
		it.Kind, it.Title, it.Year = "film", "Film", 2000
		if _, err := r.st.Publish(ctx, store.PublishArgs{Item: it, DedupeKey: "k", GroupChat: -100, NewIDs: []int{int(it.PostID) + 1000}, Caption: "c"}); err != nil {
			r.t.Fatal(err)
		}
	}
}

func TestTheCatalogIsPagedByCursorAndEveryPageVerifies(t *testing.T) {
	r := newRig(t)
	r.publishN(5)
	var seen []string
	var since int64
	for pages := 0; pages < 10; pages++ {
		rep, e := call[archivev1.PageReply](r, archivev1.SubjCatalog, archivev1.CatalogRequest{Instance: "bot_1", Since: since, Limit: 2})
		if e != nil {
			t.Fatal(e)
		}
		page, err := archivev1.Verify(r.pub, rep, "bot_1", since, r.now)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range page.Items {
			seen = append(seen, it.Asset)
			if it.GroupChatID != -100 || len(it.MessageIDs) != 1 || it.Cursor <= since {
				t.Fatalf("%+v", it)
			}
		}
		since = page.Next
		if !page.More {
			break
		}
	}
	if len(seen) != 5 {
		t.Fatalf("saw %v", seen)
	}
	rep, _ := call[archivev1.PageReply](r, archivev1.SubjCatalog, archivev1.CatalogRequest{Instance: "bot_1", Since: since})
	page, err := archivev1.Verify(r.pub, rep, "bot_1", since, r.now)
	if err != nil || len(page.Items) != 0 || page.Next != since || page.More {
		t.Fatalf("%+v %v", page, err)
	}
}

func TestAForgedOrReplayedCatalogReplyIsRefusedByTheProduct(t *testing.T) {
	r := newRig(t)
	r.publishN(2)
	rep, _ := call[archivev1.PageReply](r, archivev1.SubjCatalog, archivev1.CatalogRequest{Instance: "bot_1"})
	forged := rep
	forged.Page.Items = append([]archivev1.Item(nil), rep.Page.Items...)
	forged.Page.Items[0].MessageIDs = []int{424242}
	if _, err := archivev1.Verify(r.pub, forged, "bot_1", 0, r.now); err == nil {
		t.Fatal("a tampered page verified")
	}
	if _, err := archivev1.Verify(r.pub, rep, "bot_2", 0, r.now); err == nil {
		t.Fatal("a page for another instance verified")
	}
	if _, err := archivev1.Verify(r.pub, rep, "bot_1", 0, r.now.Add(time.Hour)); err == nil {
		t.Fatal("an expired page verified")
	}
	otherPub, _, _ := ed25519.GenerateKey(nil)
	if _, err := archivev1.Verify(otherPub, rep, "bot_1", 0, r.now); err == nil {
		t.Fatal("a page signed by another key verified")
	}
}

func TestAWithdrawnAssetReachesProductsAsWithdrawn(t *testing.T) {
	r := newRig(t)
	r.publishN(1)
	first, _ := call[archivev1.PageReply](r, archivev1.SubjCatalog, archivev1.CatalogRequest{Instance: "i"})
	asset := first.Page.Items[0].Asset
	if _, e := call[archivev1.WithdrawReply](r, archivev1.SubjAdminWithdraw, archivev1.WithdrawRequest{Admin: archivev1.Admin{Actor: 7}, Asset: asset, Reason: "dmca"}); e != nil {
		t.Fatal(e)
	}
	next, _ := call[archivev1.PageReply](r, archivev1.SubjCatalog, archivev1.CatalogRequest{Instance: "i", Since: first.Page.Next})
	if len(next.Page.Items) != 1 || next.Page.Items[0].State != archivev1.StateWithdrawn {
		t.Fatalf("%+v", next.Page.Items)
	}
}

func TestEveryAdminCommandNeedsAnOperatorAndIsAudited(t *testing.T) {
	r := newRig(t)
	if _, e := call[archivev1.SourceReply](r, archivev1.SubjAdminSourceSave, archivev1.SourceSaveRequest{Handle: "@chan", Account: "a", RatePerMin: 5}); e == nil || e.Code != errorsv1.CodeInvalidArgument {
		t.Fatalf("no actor accepted: %v", e)
	}
	saved, e := call[archivev1.SourceReply](r, archivev1.SubjAdminSourceSave, archivev1.SourceSaveRequest{Admin: archivev1.Admin{Actor: 9}, Handle: "@chan", Account: "a", RatePerMin: 5})
	if e != nil {
		t.Fatal(e)
	}
	if _, e := call[archivev1.SourceReply](r, archivev1.SubjAdminSourceSave, archivev1.SourceSaveRequest{Admin: archivev1.Admin{Actor: 9}, Handle: "@chan", Account: "a", RatePerMin: 5}); e == nil || e.Code != errorsv1.CodeAlreadyExists {
		t.Fatalf("duplicate handle: %v", e)
	}
	if _, e := call[archivev1.SourceReply](r, archivev1.SubjAdminSourceState, archivev1.SourceStateRequest{Admin: archivev1.Admin{Actor: 9}, ID: saved.Source.ID, State: archivev1.SourcePaused}); e != nil {
		t.Fatal(e)
	}
	list, _ := call[archivev1.SourcesReply](r, archivev1.SubjAdminSources, archivev1.SourcesRequest{Admin: archivev1.Admin{Actor: 9}})
	if len(list.Sources) != 1 || list.Sources[0].State != archivev1.SourcePaused {
		t.Fatalf("%+v", list)
	}
	for action, want := range map[string]int{"source.save": 1, "source.paused": 1} {
		if n, _ := r.st.AuditCount(context.Background(), action); n != want {
			t.Errorf("audit %s = %d", action, n)
		}
	}
	if _, e := call[archivev1.ItemReply](r, archivev1.SubjAdminReviewApprove, archivev1.ItemRequest{Admin: archivev1.Admin{Actor: 9}, ItemID: 999}); e == nil || e.Code != errorsv1.CodeNotFound {
		t.Fatalf("unknown item: %v", e)
	}
}

func TestStatsCountsTheFunnel(t *testing.T) {
	r := newRig(t)
	r.publishN(3)
	st, e := call[archivev1.StatsReply](r, archivev1.SubjAdminStats, archivev1.StatsRequest{Admin: archivev1.Admin{Actor: 1}})
	if e != nil || st.Published != 3 || st.ByState["published"] != 3 || st.LatestCursor == 0 {
		t.Fatalf("%+v %v", st, e)
	}
}

func TestAnOperatorFixesAGroupOnceAndApprovesChosenEpisodes(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	src, _ := r.st.SaveSource(ctx, 0, "@s", "acc", 10)
	var posts []store.Post
	for i := 1; i <= 3; i++ {
		posts = append(posts, store.Post{ID: int64(i), State: store.StateReady, Step: "publish", File: &store.PostFile{Chat: "@s", MsgID: int64(i), Name: "v.mkv", Size: int64(i)}})
	}
	if err := r.st.IngestPage(ctx, src.ID, store.Page{Posts: posts, Cursor: 3}); err != nil {
		t.Fatal(err)
	}
	items, _, _ := r.st.Items(ctx, store.ItemFilter{SourceID: src.ID, Limit: 10})
	for i, it := range items {
		it.State, it.Step, it.Kind, it.Title, it.Season, it.Episode, it.GroupKey = store.StateReview, "metadata", "series", "ناشناخته", 1, i+1, store.UntitledKey(src.ID, 1)
		if err := r.st.Save(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	admin := archivev1.Admin{Actor: 7}
	list, e := call[archivev1.ReviewGroupsReply](r, archivev1.SubjAdminReviewGroups, archivev1.ReviewGroupsRequest{Admin: admin})
	if e != nil || list.Total != 1 || list.Files != 3 || len(list.Groups[0].Items) != 3 {
		t.Fatalf("%v %+v", e, list)
	}
	fix, e := call[archivev1.GroupFixReply](r, archivev1.SubjAdminGroupFix,
		archivev1.GroupFixRequest{Admin: admin, GroupKey: list.Groups[0].GroupKey, Title: "Dark", Year: 2017})
	if e != nil || fix.Group.GroupKey != "s|dark" || fix.Group.Title != "Dark" || len(fix.Group.Items) != 3 {
		t.Fatalf("%v %+v", e, fix)
	}
	ids := []int64{fix.Group.Items[0].ID, fix.Group.Items[2].ID}
	ok, e := call[archivev1.GroupDecideReply](r, archivev1.SubjAdminGroupApprove, archivev1.GroupDecideRequest{Admin: admin, GroupKey: "s|dark", ItemIDs: ids})
	if e != nil || ok.Changed != 2 {
		t.Fatalf("%v %+v", e, ok)
	}
	if _, e := call[archivev1.GroupDecideReply](r, archivev1.SubjAdminGroupApprove, archivev1.GroupDecideRequest{Admin: admin, GroupKey: "s|dark"}); e == nil {
		t.Fatal("a decision naming nothing was accepted")
	}
	if n, _ := r.st.AuditCount(ctx, "review.group.fix"); n != 1 {
		t.Fatalf("audit %d", n)
	}
	if _, e := call[archivev1.GroupFixReply](r, archivev1.SubjAdminGroupFix, archivev1.GroupFixRequest{Admin: admin, GroupKey: "s|dark", Title: "1080p"}); e == nil || e.Details["reason"] != "no_title" {
		t.Fatalf("%v", e)
	}
}
