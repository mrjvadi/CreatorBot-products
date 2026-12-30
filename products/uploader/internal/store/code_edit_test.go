package store_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

func item(n int) code.Item {
	return code.Item{
		Kind: code.KindDocument, FileID: fmt.Sprintf("F%d", n), FileUniqueID: fmt.Sprintf("U%d", n),
		TokenFingerprint: fp, Caption: fmt.Sprintf("cap %d", n),
	}
}

// codeWith saves a code with n items (file ids F0..Fn-1).
func codeWith(t *testing.T, s *store.Store, id, slug string, n int) code.Code {
	t.Helper()
	c, err := code.New(code.ID(id), code.Slug(slug), "T "+slug, 1001, at)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < n; i++ {
		c, err = c.WithItem(item(i), at)
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SaveCode(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	return c
}

func fileIDs(t *testing.T, s *store.Store, id string) []string {
	t.Helper()
	c, err := s.Code(context.Background(), code.ID(id))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for i, it := range c.Items {
		if it.Position != i {
			t.Fatalf("positions are not 0..n-1: %+v", c.Items)
		}
		out = append(out, it.FileID)
	}
	return out
}

func TestAddItemAppendsAndTouchesTheCode(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	codeWith(t, s, "c1", "one", 2)
	before, _ := s.Code(ctx, "c1")

	pos, err := s.AddItem(ctx, "c1", item(9))
	if err != nil || pos != 2 {
		t.Fatalf("pos=%d err=%v", pos, err)
	}
	if got := fileIDs(t, s, "c1"); strings.Join(got, ",") != "F0,F1,F9" {
		t.Fatalf("got %v", got)
	}
	after, _ := s.Code(ctx, "c1")
	if !after.UpdatedAt.After(before.UpdatedAt) {
		t.Fatal("updated_at did not move")
	}
	if _, err := s.AddItem(ctx, "nope", item(1)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown code: %v", err)
	}
	bad := item(1)
	bad.FileID = ""
	if _, err := s.AddItem(ctx, "c1", bad); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("invalid item: %v", err)
	}
}

func TestAddItemIsSafeWhenAnAlbumArrivesAtOnce(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	codeWith(t, s, "c1", "one", 0)

	var wg sync.WaitGroup
	errs := make(chan error, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.AddItem(ctx, "c1", item(i))
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("a concurrent add failed: %v", err)
		}
	}
	got := fileIDs(t, s, "c1") // also asserts positions are 0..9
	if len(got) != 10 {
		t.Fatalf("got %d items", len(got))
	}
}

func TestRemoveItemClosesTheGap(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	codeWith(t, s, "c1", "one", 4)

	if err := s.RemoveItem(ctx, "c1", 1); err != nil {
		t.Fatal(err)
	}
	if got := fileIDs(t, s, "c1"); strings.Join(got, ",") != "F0,F2,F3" {
		t.Fatalf("got %v", got)
	}
	if err := s.RemoveItem(ctx, "c1", 7); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing position: %v", err)
	}
	// Removing the last one leaves an empty (legal) code.
	_ = s.RemoveItem(ctx, "c1", 0)
	_ = s.RemoveItem(ctx, "c1", 0)
	if err := s.RemoveItem(ctx, "c1", 0); err != nil {
		t.Fatal(err)
	}
	if got := fileIDs(t, s, "c1"); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

func TestReorderKeepsEveryFileIDAndFingerprint(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	c := codeWith(t, s, "c1", "one", 3)
	// Give item 1 the extras a reorder must not lose.
	c.Items[1].CaptionEntities = []code.Entity{{Type: "bold", Offset: 0, Length: 3}}
	c.Items[1].Cover = code.Cover{FileID: "CF", FileUniqueID: "CU", TokenFingerprint: fp}
	c.Items[1].Storage = code.StorageRef{ChatID: -1001, MessageID: 5}
	if err := s.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}

	if err := s.ReorderItems(ctx, "c1", []int{2, 0, 1}); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Code(ctx, "c1")
	var ids []string
	for _, it := range got.Items {
		ids = append(ids, it.FileID)
		if it.TokenFingerprint != fp || it.FileUniqueID != "U"+strings.TrimPrefix(it.FileID, "F") {
			t.Fatalf("fingerprint or unique id lost: %+v", it)
		}
	}
	if strings.Join(ids, ",") != "F2,F0,F1" {
		t.Fatalf("order %v", ids)
	}
	moved := got.Items[2] // was F1
	if moved.Cover.FileID != "CF" || moved.Storage.MessageID != 5 || len(moved.CaptionEntities) != 1 || moved.Caption != "cap 1" {
		t.Fatalf("an item's extras did not travel with it: %+v", moved)
	}
}

func TestReorderRefusesAnythingButAPermutation(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	codeWith(t, s, "c1", "one", 3)
	for _, bad := range [][]int{{0, 1}, {0, 1, 1}, {0, 1, 3}, {0, 1, -1}, {0, 1, 2, 3}, nil} {
		if err := s.ReorderItems(ctx, "c1", bad); !errors.Is(err, store.ErrInvalid) {
			t.Fatalf("%v accepted: %v", bad, err)
		}
	}
	if got := fileIDs(t, s, "c1"); strings.Join(got, ",") != "F0,F1,F2" {
		t.Fatalf("a refused reorder changed the code: %v", got)
	}
}

func TestMoveItem(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	codeWith(t, s, "c1", "one", 4)
	cases := []struct {
		from, to int
		want     string
	}{{0, 3, "F1,F2,F3,F0"}, {3, 0, "F0,F1,F2,F3"}, {1, 2, "F0,F2,F1,F3"}, {2, 2, "F0,F2,F1,F3"}}
	for _, tc := range cases {
		if err := s.MoveItem(ctx, "c1", tc.from, tc.to); err != nil {
			t.Fatalf("%d->%d: %v", tc.from, tc.to, err)
		}
		if got := strings.Join(fileIDs(t, s, "c1"), ","); got != tc.want {
			t.Fatalf("%d->%d: got %s want %s", tc.from, tc.to, got, tc.want)
		}
	}
	if err := s.MoveItem(ctx, "c1", 0, 9); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("out of range: %v", err)
	}
}

func TestSetItemCaption(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	c := codeWith(t, s, "c1", "one", 2)
	c.Items[0].CaptionEntities = []code.Entity{{Type: "bold", Offset: 0, Length: 3}}
	_ = s.SaveCode(ctx, c)

	if err := s.SetItemCaption(ctx, "c1", 0, "  new text  "); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Code(ctx, "c1")
	if got.Items[0].Caption != "new text" || len(got.Items[0].CaptionEntities) != 0 || got.Items[1].Caption != "cap 1" {
		t.Fatalf("got %+v", got.Items)
	}
	if err := s.SetItemCaption(ctx, "c1", 1, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Code(ctx, "c1"); got.Items[1].Caption != "" {
		t.Fatal("caption not cleared")
	}
	if err := s.SetItemCaption(ctx, "c1", 5, "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	if err := s.SetItemCaption(ctx, "c1", 0, strings.Repeat("ب", store.MaxCaption+1)); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("too long: %v", err)
	}
	if err := s.SetItemCaption(ctx, "c1", 0, strings.Repeat("ب", store.MaxCaption)); err != nil {
		t.Fatalf("exactly the limit: %v", err)
	}
}

func TestItemEditsNeverReachAnotherInstance(t *testing.T) {
	a := open(t, "inst_A")
	b := openSecond(t, "inst_B")
	ctx := context.Background()
	codeWith(t, a, "cA", "alpha", 2)

	if _, err := b.AddItem(ctx, "cA", item(7)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B added to A: %v", err)
	}
	if err := b.RemoveItem(ctx, "cA", 0); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B removed from A: %v", err)
	}
	if err := b.ReorderItems(ctx, "cA", []int{1, 0}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B reordered A: %v", err)
	}
	if err := b.SetItemCaption(ctx, "cA", 0, "hijack"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B captioned A: %v", err)
	}
	if err := b.MoveItem(ctx, "cA", 0, 1); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B moved in A: %v", err)
	}
	if got := strings.Join(fileIDs(t, a, "cA"), ","); got != "F0,F1" {
		t.Fatalf("A's code changed: %s", got)
	}
	if page, _ := b.CodesPage(ctx, "", "", 10); page.Total != 0 || len(page.Codes) != 0 {
		t.Fatalf("B's page shows A's codes: %+v", page)
	}
	if d, err := b.DeliveriesForCode(ctx, "cA", 7); err != nil || d.Total != 0 {
		t.Fatalf("B's numbers for A's code: %+v %v", d, err)
	}
}

func TestNextFreeSlug(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()

	slug, err := s.NextFreeSlug(ctx, "ux_")
	if err != nil || !strings.HasPrefix(string(slug), "ux_") || len(slug) != 3+store.SlugLength {
		t.Fatalf("got %q %v", slug, err)
	}
	if _, err := code.ParseSlug(string(slug)); err != nil {
		t.Fatalf("not a valid slug: %v", err)
	}
	if _, err := s.NextFreeSlug(ctx, "Bad Prefix"); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("bad prefix: %v", err)
	}
	if _, err := s.NextFreeSlug(ctx, strings.Repeat("a", 60)); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("long prefix: %v", err)
	}

	// A collision is skipped: the first two candidates are taken.
	codeWith(t, s, "c1", "ux_taken001", 0)
	codeWith(t, s, "c2", "ux_taken002", 0)
	calls := 0
	restore := store.SetRandomSlug(func(p string) string {
		calls++
		return []string{p + "taken001", p + "taken002", p + "fresh003"}[min(calls-1, 2)]
	})
	defer restore()
	slug, err = s.NextFreeSlug(ctx, "ux_")
	if err != nil || slug != "ux_fresh003" || calls != 3 {
		t.Fatalf("got %q after %d calls: %v", slug, calls, err)
	}

	// Always taken: gives up with a conflict instead of looping forever.
	restore2 := store.SetRandomSlug(func(p string) string { return p + "taken001" })
	defer restore2()
	if _, err := s.NextFreeSlug(ctx, "ux_"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("exhausted: %v", err)
	}
}

func TestCodesPageWalksEveryCodeAndSearchReachesOldOnes(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	for i := 0; i < 25; i++ {
		c, _ := code.New(code.ID(fmt.Sprintf("c%02d", i)), code.Slug(fmt.Sprintf("code-%02d", i)), fmt.Sprintf("Title %02d", i), 1001, at.Add(time.Duration(i)*time.Minute))
		if err := s.SaveCode(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	// Two codes created in the same instant must not be skipped or repeated.
	for _, n := range []string{"tie-a", "tie-b"} {
		c, _ := code.New(code.ID("c"+n), code.Slug(n), "Tie "+n, 1001, at.Add(time.Hour))
		_ = s.SaveCode(ctx, c)
	}

	seen := map[string]bool{}
	cursor, pages := "", 0
	for {
		page, err := s.CodesPage(ctx, "", cursor, 10)
		if err != nil {
			t.Fatal(err)
		}
		if page.Total != 27 {
			t.Fatalf("total %d", page.Total)
		}
		for _, c := range page.Codes {
			if seen[string(c.Slug)] {
				t.Fatalf("%s listed twice", c.Slug)
			}
			seen[string(c.Slug)] = true
		}
		pages++
		if page.Next == "" {
			break
		}
		cursor = page.Next
	}
	if len(seen) != 27 || pages != 3 {
		t.Fatalf("saw %d codes in %d pages", len(seen), pages)
	}

	// The oldest code is found by search however far down it is.
	hit, err := s.CodesPage(ctx, "CODE-00", "", 10)
	if err != nil || hit.Total != 1 || hit.Codes[0].Slug != "code-00" {
		t.Fatalf("search: %+v %v", hit, err)
	}
	if byTitle, _ := s.CodesPage(ctx, "title 07", "", 10); byTitle.Total != 1 {
		t.Fatalf("title search: %+v", byTitle)
	}
	// LIKE characters are data.
	if wild, _ := s.CodesPage(ctx, "%", "", 10); wild.Total != 0 {
		t.Fatalf("a percent sign matched %d codes", wild.Total)
	}
	if wild, _ := s.CodesPage(ctx, "code_0", "", 10); wild.Total != 0 {
		t.Fatalf("an underscore matched %d codes", wild.Total)
	}
	if _, err := s.CodesPage(ctx, "", "garbage!", 10); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("bad cursor: %v", err)
	}
	// Item counts in the listing are real.
	codeWith(t, s, "withfiles", "with-files", 3)
	got, _ := s.CodesPage(ctx, "with-files", "", 10)
	if len(got.Codes) != 1 || len(got.Codes[0].Items) != 3 {
		t.Fatalf("item count: %+v", got.Codes)
	}
}

func TestDeliveriesForCode(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	codeWith(t, s, "c1", "one", 1)
	codeWith(t, s, "c2", "two", 1)

	empty, err := s.DeliveriesForCode(ctx, "c1", 7)
	if err != nil || empty.Total != 0 || !empty.LastAt.IsZero() || len(empty.Daily) != 7 {
		t.Fatalf("empty: %+v %v", empty, err)
	}
	for _, u := range []int64{10, 10, 11, 12} {
		if _, err := s.RecordDelivery(ctx, "c1", u, nil); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = s.RecordDelivery(ctx, "c2", 10, nil) // another code: not counted

	d, err := s.DeliveriesForCode(ctx, "c1", 7)
	if err != nil {
		t.Fatal(err)
	}
	if d.Total != 4 || d.UniqueUsers != 3 || d.Last24h != 4 || d.Last7d != 4 || d.Last30d != 4 || d.LastAt.IsZero() || d.FirstAt.IsZero() {
		t.Fatalf("got %+v", d)
	}
	if len(d.Daily) != 7 || d.Daily[6].Count != 4 || d.Daily[0].Count != 0 {
		t.Fatalf("daily %+v", d.Daily)
	}
}

func TestRenameCode(t *testing.T) {
	a := open(t, "inst_A")
	b := openSecond(t, "inst_B")
	ctx := context.Background()
	codeWith(t, a, "c1", "old-name", 2)
	codeWith(t, a, "c2", "taken", 0)
	if _, err := a.RecordDelivery(ctx, "c1", 5, nil); err != nil {
		t.Fatal(err)
	}

	if err := a.RenameCode(ctx, "c1", "new-name"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.CodeBySlug(ctx, "old-name"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the old slug still resolves: %v", err)
	}
	got, err := a.CodeBySlug(ctx, "new-name")
	if err != nil || got.ID != "c1" || len(got.Items) != 2 {
		t.Fatalf("got %+v %v", got, err)
	}
	if n, _ := a.Deliveries(ctx, "c1", 5); n != 1 {
		t.Fatal("the code's history did not follow the rename")
	}
	if err := a.RenameCode(ctx, "c1", "taken"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("onto a taken slug: %v", err)
	}
	for _, bad := range []code.Slug{"Has Space", "UPPER", ""} {
		if err := a.RenameCode(ctx, "c1", bad); !errors.Is(err, store.ErrInvalid) {
			t.Fatalf("%q accepted: %v", bad, err)
		}
	}
	if err := a.RenameCode(ctx, "nope", "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown code: %v", err)
	}
	// Another instance may use the name, and cannot rename ours.
	codeWith(t, b, "cB", "mine", 0)
	if err := b.RenameCode(ctx, "cB", "new-name"); err != nil {
		t.Fatalf("the same slug in another instance is fine: %v", err)
	}
	if err := b.RenameCode(ctx, "c1", "stolen"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B renamed A's code: %v", err)
	}
}
