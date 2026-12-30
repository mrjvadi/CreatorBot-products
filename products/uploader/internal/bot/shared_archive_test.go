package bot_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	archivev1 "github.com/mrjvadi/platform-contracts/archive/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/archive"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/code"
)

const archiveGroup = int64(-777000)

// archiveTG is the storage fake plus a counter of inline answers.
type archiveTG struct {
	*storageDeliverTG
	inline int
}

func (a *archiveTG) AnswerInlineQuery(_ context.Context, _ string, r []tg.InlineResult) error {
	a.inline = len(r)
	return nil
}

// catalogSource serves a fixed catalog two items per page, like a real page cut.
type catalogSource struct {
	mu    sync.Mutex
	items []archivev1.Item
	err   error
}

func (c *catalogSource) Catalog(_ context.Context, since int64, _ int) (archivev1.Page, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return archivev1.Page{}, c.err
	}
	p := archivev1.Page{Since: since, Next: since}
	for _, it := range c.items {
		if it.Cursor <= since {
			continue
		}
		if len(p.Items) == 2 {
			p.More = true
			break
		}
		p.Items = append(p.Items, it)
		p.Next = it.Cursor
	}
	return p, nil
}

func (c *catalogSource) set(items ...archivev1.Item) {
	c.mu.Lock()
	c.items = items
	c.mu.Unlock()
}

type noticeLog struct {
	mu   sync.Mutex
	text []string
}

func (n *noticeLog) Notify(_ context.Context, t string) error {
	n.mu.Lock()
	n.text = append(n.text, t)
	n.mu.Unlock()
	return nil
}

type archiveRig struct {
	*rig
	tg     *archiveTG
	src    *catalogSource
	notice *noticeLog
	sync   *archive.Syncer
}

func setupArchive(t *testing.T) *archiveRig {
	t.Helper()
	r, d := setupDeliverStorage(t)
	a := &archiveTG{storageDeliverTG: d}
	b, err := bot.New(a, r.st, r.sp, r.mem, bot.Config{
		BotID: botSelf, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot",
		SharedArchive: bot.SharedArchive{Group: archiveGroup, Owner: owner},
	}, func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	src, notice := &catalogSource{}, &noticeLog{}
	s := archive.New(archive.Config{Source: src, Store: r.st, Notifier: notice, Group: archiveGroup, Owner: owner,
		Now: func() time.Time { return *r.nowRef }, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	return &archiveRig{rig: r, tg: a, src: src, notice: notice, sync: s}
}

// CopyMessages fails like Telegram does when one source message is gone.
func (a *archiveTG) CopyMessages(ctx context.Context, to, from int64, ids []int64, protect bool) ([]tg.MessageID, error) {
	for _, id := range ids {
		if err, bad := a.copyErr[id]; bad {
			return nil, err
		}
	}
	return a.storageDeliverTG.CopyMessages(ctx, to, from, ids, protect)
}

func film(asset string, cursor int64, ids ...int) archivev1.Item {
	return archivev1.Item{Asset: asset, State: archivev1.StatePublished, Kind: archivev1.KindFilm, Title: "Film " + asset,
		Year: 2020, GroupChatID: archiveGroup, MessageIDs: ids, Cursor: cursor}
}

func (a *archiveRig) enable(t *testing.T, on bool) {
	t.Helper()
	v := "0"
	if on {
		v = "1"
	}
	if err := a.st.SetSetting(context.Background(), code.SharedArchiveSetting, v); err != nil {
		t.Fatal(err)
	}
}

func (a *archiveRig) slug(asset string) string { return string(code.ArchiveSlug(archiveGroup, asset)) }

func (a *archiveRig) syncNow(t *testing.T) archive.Result {
	t.Helper()
	res, err := a.sync.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestARefItemIsDeliveredByCopyingFromTheGroup(t *testing.T) {
	a := setupArchive(t)
	a.src.set(film("a1", 1, 10, 11))
	a.enable(t, true)
	a.syncNow(t)
	c, err := a.st.CodeBySlug(context.Background(), code.Slug(a.slug("a1")))
	if err != nil {
		t.Fatal(err)
	}
	c.ProtectContent = true
	if err := a.st.SaveCode(context.Background(), c); err != nil {
		t.Fatal(err)
	}

	a.say(user, a.slug("a1"))
	if len(a.tg.copies) != 2 || a.tg.copies[0] != (copyCall{user, archiveGroup, 10}) || a.tg.copies[1].msg != 11 {
		t.Fatalf("an album of refs is one group of copies from the archive group: %+v", a.tg.copies)
	}
	if len(a.tg.protects) != 1 || !a.tg.protects[0] {
		t.Fatalf("the code's protect setting must reach the copy: %+v", a.tg.protects)
	}
}

func TestACopyThatFailsTellsTheUserHonestlyAndDeletesNothing(t *testing.T) {
	a := setupArchive(t)
	a.src.set(film("a1", 1, 10))
	a.enable(t, true)
	a.syncNow(t)
	a.tg.copyErr[10] = &tg.APIError{Code: 400, Description: "Bad Request: message to copy not found"}

	a.say(user, a.slug("a1"))
	if !strings.Contains(a.rig.tg.last().text, "در دسترس نیست") {
		t.Fatalf("the user must be told the file is unavailable: %q", a.rig.tg.last().text)
	}
	c, err := a.st.CodeBySlug(context.Background(), code.Slug(a.slug("a1")))
	if err != nil || len(c.Items) != 1 || !c.Enabled {
		t.Fatalf("a failed copy must delete nothing: %v %+v", err, c)
	}
}

func TestALateOptInGetsTheWholeCatalog(t *testing.T) {
	a := setupArchive(t)
	a.src.set(film("a1", 1, 10), film("a2", 2, 11), film("a3", 3, 12), film("a4", 4, 13), film("a5", 5, 14))
	a.enable(t, true)
	if res := a.syncNow(t); res.Added != 5 {
		t.Fatalf("every page of the catalog is pulled, not just the first: %+v", res)
	}
	for _, id := range []string{"a1", "a5"} {
		if _, err := a.st.CodeBySlug(context.Background(), code.Slug(a.slug(id))); err != nil {
			t.Fatalf("%s missing: %v", id, err)
		}
	}
	if again := a.syncNow(t); again.Added != 0 {
		t.Fatalf("a second sync adds nothing: %+v", again)
	}
}

func TestAWithdrawnAssetIsHiddenAndComesBackWhenRepublished(t *testing.T) {
	a := setupArchive(t)
	ctx := context.Background()
	a.src.set(film("a1", 1, 10))
	a.enable(t, true)
	a.syncNow(t)
	w := film("a1", 2, 10)
	w.State = archivev1.StateWithdrawn
	a.src.set(film("a1", 1, 10), w)
	a.syncNow(t)
	c, _ := a.st.CodeBySlug(ctx, code.Slug(a.slug("a1")))
	if c.Enabled {
		t.Fatal("a withdrawn asset's code must be disabled")
	}
	found, _ := a.st.Search(ctx, "Film a1", 10)
	if len(found) != 0 {
		t.Fatal("a withdrawn asset must not be searchable")
	}
	back := film("a1", 3, 10)
	a.src.set(film("a1", 1, 10), w, back)
	a.syncNow(t)
	if c, _ = a.st.CodeBySlug(ctx, code.Slug(a.slug("a1"))); !c.Enabled {
		t.Fatal("a republished asset comes back")
	}
}

func TestAForgedCatalogIsRefusedAndChangesNothing(t *testing.T) {
	a := setupArchive(t)
	a.enable(t, true)
	a.src.err = archive.ErrUnverified
	if _, err := a.sync.Sync(context.Background()); !errors.Is(err, archive.ErrUnverified) {
		t.Fatalf("a reply that fails verification is an error: %v", err)
	}
	if n, _ := a.st.CountCodes(context.Background()); n != 0 {
		t.Fatalf("a refused catalog creates nothing: %d", n)
	}
	if st := a.sync.Status(context.Background()); st.Error == "" || st.LastSync != "" {
		t.Fatalf("the card must say the answer was refused: %+v", st)
	}
}

func TestTheSignatureOfACatalogPageIsChecked(t *testing.T) {
	_, forger, _ := newKeys(t)
	pub, _, _ := newKeys(t)
	now := time.Now()
	page := archivev1.Page{Instance: "inst_bot", Since: 0, Next: 0, ExpiresAt: now.Add(time.Minute)}
	reply, err := archivev1.Sign(forger, page)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := archive.Verified(pub, reply, "inst_bot", 0, now); !errors.Is(err, archive.ErrUnverified) {
		t.Fatalf("a page signed by someone else is not the platform's: %v", err)
	}
}

func TestTheOwnerIsToldOncePerBatchNotPerFile(t *testing.T) {
	a := setupArchive(t)
	a.src.set(film("a1", 1, 10), film("a2", 2, 11), film("a3", 3, 12))
	a.enable(t, true)
	a.syncNow(t)
	if len(a.notice.text) != 1 || !strings.Contains(a.notice.text[0], "3") {
		t.Fatalf("one notice for the whole batch: %q", a.notice.text)
	}
	a.syncNow(t)
	if len(a.notice.text) != 1 {
		t.Fatalf("a sync with nothing new says nothing: %q", a.notice.text)
	}
}

func TestCodesImportedByTheOldPathAreLeftAlone(t *testing.T) {
	a := setupArchive(t)
	ctx := context.Background()
	old, _ := code.New("archive_old", "archive_old", "Old import", owner, time.Now())
	old.Items = []code.Item{{Kind: code.KindDocument, FileID: "F", FileUniqueID: "U", TokenFingerprint: fp, Caption: "keep"}}
	if err := a.st.SaveCode(ctx, old); err != nil {
		t.Fatal(err)
	}
	a.src.set(film("a1", 1, 10))
	a.enable(t, true)
	a.syncNow(t)
	got, err := a.st.CodeBySlug(ctx, "archive_old")
	if err != nil || !got.Enabled || len(got.Items) != 1 || got.Items[0].FileID != "F" {
		t.Fatalf("an old imported code must be untouched: %v %+v", err, got)
	}
	a.say(user, "archive_old")
	if len(a.rig.tg.out) == 0 || a.rig.tg.out[0].file != "document:F" {
		t.Fatalf("an old imported code is still delivered as a normal file: %+v", a.rig.tg.out)
	}
}

// Opt-out closes every path (audit defect 2). Each subtest proves one path is
// open while the archive is on and closed while it is off.
func TestOptingOutClosesEveryPath(t *testing.T) {
	a := setupArchive(t)
	ctx := context.Background()
	a.src.set(film("a1", 1, 10))
	a.enable(t, true)
	a.syncNow(t)
	slug := a.slug("a1")
	if err := a.st.AddPreviewChat(ctx, -5, "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.st.RecordDelivery(ctx, code.ID(slug), 9, nil); err != nil { // popular lists need a delivery
		t.Fatal(err)
	}
	c, _ := a.st.CodeBySlug(ctx, code.Slug(slug))
	folder := c.Folder

	paths := map[string]func() bool{
		"search":          func() bool { r, _ := a.st.Search(ctx, "Film a1", 5); return len(r) > 0 },
		"text search":     func() bool { r, _ := a.st.SearchUngated(ctx, "Film a1", 5); return len(r) > 0 },
		"latest list":     func() bool { r, _ := a.st.ListUngated(ctx, "newest", 10); return len(r) > 0 },
		"popular list":    func() bool { r, _ := a.st.ListUngated(ctx, "popular", 10); return len(r) > 0 },
		"top list":        func() bool { r, _ := a.st.ListUngated(ctx, "top", 10); return len(r) > 0 },
		"folder browsing": func() bool { v, _ := a.st.BrowseFolder(ctx, folder, 0, 10); return len(v.Codes) > 0 },
		"inline": func() bool {
			a.tg.inline = 0
			a.bot.Handle(ctx, tg.Update{InlineQuery: &tg.InlineQuery{ID: "q", From: tg.User{ID: user}, Query: "Film a1"}})
			return a.tg.inline > 0
		},
		"delivery": func() bool {
			before := len(a.tg.copies)
			a.say(user, slug)
			return len(a.tg.copies) > before
		},
		"broadcast": func() bool {
			cd, _ := a.st.CodeBySlug(ctx, code.Slug(slug))
			return cd.BroadcastBlocker(fp, time.Now(), a.bot.ArchiveEnabled(ctx)) == ""
		},
		"preview": func() bool {
			a.say(owner, "/preview send "+slug)
			return !strings.Contains(a.rig.tg.last().text, "خاموش")
		},
	}
	for name, open := range paths {
		a.enable(t, true)
		if name != "preview" && name != "broadcast" && !open() {
			t.Fatalf("%s: must work while the archive is on", name)
		}
		a.enable(t, false)
		if open() {
			t.Errorf("%s: still open after the owner switched the archive off", name)
		}
		a.enable(t, true)
		if name != "preview" && name != "broadcast" && !open() {
			t.Errorf("%s: re-enabling must restore it", name)
		}
	}
}

func newKeys(t *testing.T) (pub ed25519.PublicKey, priv ed25519.PrivateKey, err error) {
	t.Helper()
	return ed25519.GenerateKey(rand.Reader)
}

func TestSubAndDubOfOneEpisodeAreTwoCodesInOneSeasonFolder(t *testing.T) {
	a := setupArchive(t)
	ep := func(asset, variant string, cursor int64, id int) archivev1.Item {
		return archivev1.Item{Asset: asset, State: archivev1.StatePublished, Kind: archivev1.KindSeries, Title: "Originals",
			Season: 5, Episode: 1, Variant: variant, GroupChatID: archiveGroup, MessageIDs: []int{id}, Cursor: cursor}
	}
	a.src.set(ep("e1s", archivev1.VariantSub, 1, 10), ep("e1d", archivev1.VariantDub, 2, 11))
	a.enable(t, true)
	if res := a.syncNow(t); res.Added != 2 {
		t.Fatalf("%+v", res)
	}
	ctx := context.Background()
	sub, err := a.st.CodeBySlug(ctx, code.Slug(a.slug("e1s")))
	if err != nil {
		t.Fatal(err)
	}
	dub, err := a.st.CodeBySlug(ctx, code.Slug(a.slug("e1d")))
	if err != nil {
		t.Fatal(err)
	}
	if sub.Title != "قسمت 1 · زیرنویس" || dub.Title != "قسمت 1 · دوبله" || sub.Folder == "" || sub.Folder != dub.Folder {
		t.Fatalf("%q in %q, %q in %q", sub.Title, sub.Folder, dub.Title, dub.Folder)
	}
}
