package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

func mustFolder(t *testing.T, s *store.Store, title, parent string) store.FolderRow {
	t.Helper()
	f, err := s.CreateFolder(context.Background(), title, parent)
	if err != nil {
		t.Fatalf("create %q: %v", title, err)
	}
	return f
}

func saveIn(t *testing.T, s *store.Store, id, slug, folder string, tweak func(*code.Code)) {
	t.Helper()
	c := newCode(t, id, slug, "Title "+slug)
	c.Folder = folder
	if tweak != nil {
		tweak(&c)
	}
	if err := s.SaveCode(context.Background(), c); err != nil {
		t.Fatalf("save %s: %v", slug, err)
	}
}

func ids(rows []store.FolderRow) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r.ID)
	}
	return out
}

func TestFolderCreateRenameOrderAndList(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()

	a := mustFolder(t, s, "  Movies ", "")
	b := mustFolder(t, s, "Music", "")
	c := mustFolder(t, s, "Jazz", b.ID)
	if a.Title != "Movies" || a.SortOrder != 0 || b.SortOrder != 1 || c.ParentID != b.ID {
		t.Fatalf("%+v %+v %+v", a, b, c)
	}
	if _, err := s.CreateFolder(ctx, "  ", ""); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("empty title: %v", err)
	}
	if _, err := s.CreateFolder(ctx, "a/b", ""); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("slash title: %v", err)
	}
	if _, err := s.CreateFolder(ctx, "x", "nope"); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("missing parent: %v", err)
	}

	r, err := s.RenameFolder(ctx, a.ID, "Films")
	if err != nil || r.Title != "Films" {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := s.RenameFolder(ctx, "nope", "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("rename missing: %v", err)
	}

	// reorder: a permutation only
	if err := s.ReorderFolders(ctx, "", []string{b.ID, a.ID}); err != nil {
		t.Fatal(err)
	}
	rows, _ := s.Folders(ctx)
	tree := code.NewTree(func() []code.Folder {
		var fs []code.Folder
		for _, r := range rows {
			fs = append(fs, r.Folder)
		}
		return fs
	}())
	if got := tree.Children(""); len(got) != 2 || got[0] != b.ID || got[1] != a.ID {
		t.Fatalf("order after reorder: %v", got)
	}
	for _, bad := range [][]string{{a.ID}, {a.ID, a.ID}, {a.ID, c.ID}, {a.ID, b.ID, c.ID}} {
		if err := s.ReorderFolders(ctx, "", bad); !errors.Is(err, store.ErrInvalid) {
			t.Fatalf("reorder %v accepted: %v", bad, err)
		}
	}
	// Place: put a first
	if err := s.PlaceFolder(ctx, a.ID, 1); err != nil {
		t.Fatal(err)
	}
	rows, _ = s.Folders(ctx)
	if rows[0].ID != a.ID {
		t.Fatalf("place: %v", ids(rows))
	}
	if err := s.PlaceFolder(ctx, a.ID, 3); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("place out of range: %v", err)
	}
}

func TestFolderDepthAndCyclesAreRefused(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()

	var chain []store.FolderRow
	parent := ""
	for i := 1; i <= code.MaxFolderDepth; i++ {
		f := mustFolder(t, s, fmt.Sprintf("L%d", i), parent)
		chain = append(chain, f)
		parent = f.ID
	}
	if _, err := s.CreateFolder(ctx, "L6", parent); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("a sixth level was accepted: %v", err)
	}
	// a folder cannot go inside itself or its own subtree
	if _, err := s.MoveFolder(ctx, chain[0].ID, chain[0].ID); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("self: %v", err)
	}
	if _, err := s.MoveFolder(ctx, chain[0].ID, chain[3].ID); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("cycle: %v", err)
	}
	// moving the deep branch under another deep folder is too deep
	other := mustFolder(t, s, "Other", "")
	sub := mustFolder(t, s, "Sub", other.ID)
	if _, err := s.MoveFolder(ctx, chain[1].ID, sub.ID); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("too deep move: %v", err)
	}
	// a shallow move works, and to the root
	m, err := s.MoveFolder(ctx, chain[4].ID, other.ID)
	if err != nil || m.ParentID != other.ID {
		t.Fatalf("%+v %v", m, err)
	}
	m, err = s.MoveFolder(ctx, chain[4].ID, "")
	if err != nil || m.ParentID != "" {
		t.Fatalf("%+v %v", m, err)
	}
	if _, err := s.MoveFolder(ctx, chain[4].ID, "nope"); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("missing destination: %v", err)
	}
	if _, err := s.MoveFolder(ctx, "nope", ""); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing folder: %v", err)
	}
}

func TestTwoAdminsCannotCreateACycleTogether(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	a := mustFolder(t, s, "A", "")
	b := mustFolder(t, s, "B", "")

	var wg sync.WaitGroup
	errs := make([]error, 2)
	wg.Add(2)
	go func() { defer wg.Done(); _, errs[0] = s.MoveFolder(ctx, a.ID, b.ID) }()
	go func() { defer wg.Done(); _, errs[1] = s.MoveFolder(ctx, b.ID, a.ID) }()
	wg.Wait()
	ok := 0
	for _, e := range errs {
		if e == nil {
			ok++
		} else if !errors.Is(e, store.ErrInvalid) {
			t.Fatalf("unexpected: %v", e)
		}
	}
	if ok != 1 {
		t.Fatalf("exactly one move should win, got %d (%v)", ok, errs)
	}
}

func TestDeleteFolderModes(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()

	build := func() (top, mid, leaf store.FolderRow) {
		top = mustFolder(t, s, "Top", "")
		mid = mustFolder(t, s, "Mid", top.ID)
		leaf = mustFolder(t, s, "Leaf", mid.ID)
		return
	}

	// forbid: refused while anything is inside, allowed when empty
	top, mid, leaf := build()
	saveIn(t, s, "k1", "in-mid", mid.ID, nil)
	if _, err := s.DeleteFolder(ctx, mid.ID, code.DeleteForbid); !errors.Is(err, store.ErrFolderNotEmpty) {
		t.Fatalf("forbid with content: %v", err)
	}
	if _, err := s.DeleteFolder(ctx, leaf.ID, code.DeleteForbid); err != nil {
		t.Fatalf("forbid on an empty leaf: %v", err)
	}

	// parent: the code and the subfolders move up one level; nothing is lost
	leaf2 := mustFolder(t, s, "Leaf2", mid.ID)
	res, err := s.DeleteFolder(ctx, mid.ID, code.DeleteToParent)
	if err != nil || res.RemovedFolders != 1 || res.MovedCodes != 1 || res.MovedFolders != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	got, _ := s.CodeBySlug(ctx, "in-mid")
	if got.Folder != top.ID {
		t.Fatalf("code should be in the parent, is in %q", got.Folder)
	}
	l2, err := s.Folder(ctx, leaf2.ID)
	if err != nil || l2.ParentID != top.ID {
		t.Fatalf("%+v %v", l2, err)
	}

	// cascade: the folder and its subfolders go; their codes move to the parent, none is deleted
	saveIn(t, s, "k2", "in-leaf2", leaf2.ID, nil)
	res, err = s.DeleteFolder(ctx, top.ID, code.DeleteCascade)
	if err != nil || res.RemovedFolders != 2 || res.MovedCodes != 2 {
		t.Fatalf("%+v %v", res, err)
	}
	for _, slug := range []code.Slug{"in-mid", "in-leaf2"} {
		c, err := s.CodeBySlug(ctx, slug)
		if err != nil || c.Folder != "" {
			t.Fatalf("%s should survive at the root: %+v %v", slug, c.Folder, err)
		}
	}
	if rows, _ := s.Folders(ctx); len(rows) != 0 {
		t.Fatalf("folders left: %v", ids(rows))
	}
	if _, err := s.DeleteFolder(ctx, "nope", code.DeleteCascade); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
}

func TestFolderCodesAndMoveCodes(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	f := mustFolder(t, s, "F", "")
	saveIn(t, s, "m1", "one", "", nil)
	saveIn(t, s, "m2", "two", f.ID, nil)

	n, err := s.MoveCodes(ctx, []code.ID{"m1"}, f.ID)
	if err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	list, _ := s.FolderCodes(ctx, f.ID)
	if len(list) != 2 {
		t.Fatalf("%+v", list)
	}
	n, _ = s.MoveCodes(ctx, []code.ID{"m1", "m2"}, "")
	if n != 2 {
		t.Fatalf("%d", n)
	}
	if root, _ := s.FolderCodes(ctx, ""); len(root) != 2 {
		t.Fatalf("root: %+v", root)
	}
	if _, err := s.MoveCodes(ctx, []code.ID{"m1"}, "nope"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("move into a missing folder: %v", err)
	}
	tree, err := s.FolderTree(ctx)
	if err != nil || tree.RootCodes != 2 || len(tree.Folders) != 1 || tree.Folders[0].Codes != 0 {
		t.Fatalf("%+v %v", tree, err)
	}
}

func TestInstancesDoNotShareFolders(t *testing.T) {
	a := open(t, "inst_A")
	b := openSecond(t, "inst_B")
	ctx := context.Background()
	fa := mustFolder(t, a, "Secret", "")
	saveIn(t, a, "x1", "a-code", fa.ID, nil)

	if rows, _ := b.Folders(ctx); len(rows) != 0 {
		t.Fatalf("B sees %v", ids(rows))
	}
	if _, err := b.CreateFolder(ctx, "under", fa.ID); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("B created a folder under A's: %v", err)
	}
	if _, err := b.RenameFolder(ctx, fa.ID, "x"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B renamed A's folder: %v", err)
	}
	if _, err := b.DeleteFolder(ctx, fa.ID, code.DeleteCascade); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B deleted A's folder: %v", err)
	}
	saveIn(t, b, "y1", "b-code", "", nil)
	if _, err := b.MoveCodes(ctx, []code.ID{"y1"}, fa.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B moved a code into A's folder: %v", err)
	}
	if n, _ := b.MoveCodes(ctx, []code.ID{"x1"}, ""); n != 0 {
		t.Fatalf("B moved A's code")
	}
	if _, err := b.BrowseFolder(ctx, fa.ID, 0, 10); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("B browsed A's folder: %v", err)
	}
	if list, _ := a.FolderCodes(ctx, fa.ID); len(list) != 1 {
		t.Fatalf("A lost its code: %+v", list)
	}
}

// UP-04: a user browsing has passed no gate, so a folder must not name a code
// behind one, nor reveal that a folder holds only such codes.
func TestBrowsingNeverShowsGatedContent(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	open_ := mustFolder(t, s, "Open", "")
	mixed := mustFolder(t, s, "Mixed", open_.ID)
	gatedOnly := mustFolder(t, s, "GatedOnly", open_.ID)
	deepGated := mustFolder(t, s, "DeepGated", gatedOnly.ID)

	hash := make([]byte, 32)
	saveIn(t, s, "p1", "free", mixed.ID, nil)
	saveIn(t, s, "p2", "locked", mixed.ID, func(c *code.Code) { c.Gates.RequireMembership = []int64{-1001} })
	saveIn(t, s, "p3", "pw", mixed.ID, func(c *code.Code) { c.Gates.PasswordHash = hash })
	saveIn(t, s, "p4", "paid", mixed.ID, func(c *code.Code) { c.Gates.Entitlement = "vip" })
	saveIn(t, s, "p5", "off", mixed.ID, func(c *code.Code) { c.Enabled = false })
	saveIn(t, s, "p6", "old", mixed.ID, func(c *code.Code) { c.Gates.ExpiresAt = time.Now().Add(-time.Hour) })
	saveIn(t, s, "p7", "g1", gatedOnly.ID, func(c *code.Code) { c.Gates.RequireMembership = []int64{-1001} })
	saveIn(t, s, "p8", "g2", deepGated.ID, func(c *code.Code) { c.Gates.PasswordHash = hash })

	top, err := s.BrowseFolder(ctx, "", 0, 10)
	if err != nil || len(top.Children) != 1 || top.Children[0].ID != open_.ID || top.Children[0].Codes != 1 {
		t.Fatalf("top: %+v %v", top, err)
	}
	mid, err := s.BrowseFolder(ctx, open_.ID, 0, 10)
	if err != nil || len(mid.Children) != 1 || mid.Children[0].ID != mixed.ID {
		t.Fatalf("a folder with only gated content must not be listed: %+v %v", mid.Children, err)
	}
	m, err := s.BrowseFolder(ctx, mixed.ID, 0, 10)
	if err != nil || len(m.Codes) != 1 || m.Codes[0].Slug != "free" || m.Total != 1 {
		t.Fatalf("mixed: %+v %v", m, err)
	}
	// opening a gated-only folder by id looks exactly like a missing one
	for _, id := range []string{gatedOnly.ID, deepGated.ID} {
		if _, err := s.BrowseFolder(ctx, id, 0, 10); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("folder %s with only gated content: %v", id, err)
		}
	}
	if _, err := s.BrowseFolder(ctx, "nope", 0, 10); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
	// a code with no files is not offered either
	empty, _ := code.New("p9", "empty", "Empty", 1001, at)
	empty.Folder = mixed.ID
	if err := s.SaveCode(ctx, empty); err != nil {
		t.Fatal(err)
	}
	m, _ = s.BrowseFolder(ctx, mixed.ID, 0, 10)
	if len(m.Codes) != 1 {
		t.Fatalf("an empty code was listed: %+v", m.Codes)
	}
}

func TestBrowsingPages(t *testing.T) {
	s := open(t, "inst_A")
	ctx := context.Background()
	f := mustFolder(t, s, "Many", "")
	for i := 0; i < 23; i++ {
		saveIn(t, s, fmt.Sprintf("q%d", i), fmt.Sprintf("many-%02d", i), f.ID, nil)
	}
	p0, _ := s.BrowseFolder(ctx, f.ID, 0, 10)
	p2, _ := s.BrowseFolder(ctx, f.ID, 2, 10)
	if p0.Total != 23 || len(p0.Codes) != 10 || len(p2.Codes) != 3 {
		t.Fatalf("%d %d %d", p0.Total, len(p0.Codes), len(p2.Codes))
	}
}
