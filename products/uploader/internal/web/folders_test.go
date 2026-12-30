package web

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// storeWithFolders is the fake store plus an in-memory folder tree that
// applies the same rules as the real one (code.Tree), so the routes are
// tested for their wiring, status codes and permissions.
type storeWithFolders struct {
	*fakeStore
	rows []store.FolderRow
	seq  int
}

func newStoreWithFolders(f *fakeStore) *storeWithFolders { return &storeWithFolders{fakeStore: f} }

func (s *storeWithFolders) tree() code.Tree {
	fl := make([]code.Folder, len(s.rows))
	for i, r := range s.rows {
		fl[i] = r.Folder
	}
	return code.NewTree(fl)
}
func (s *storeWithFolders) idx(id string) int {
	for i, r := range s.rows {
		if r.ID == id {
			return i
		}
	}
	return -1
}
func (s *storeWithFolders) FolderTree(context.Context) (store.FolderTreeView, error) {
	v := store.FolderTreeView{Folders: append([]store.FolderRow(nil), s.rows...)}
	for i := range v.Folders {
		for _, c := range s.codes {
			if c.Folder == v.Folders[i].ID {
				v.Folders[i].Codes++
			}
		}
	}
	for _, c := range s.codes {
		if c.Folder == "" {
			v.RootCodes++
		}
	}
	return v, nil
}
func rule(err error) error { return fmt.Errorf("%s: %w", err.Error(), store.ErrInvalid) }
func (s *storeWithFolders) CreateFolder(_ context.Context, title, parent string) (store.FolderRow, error) {
	title, err := code.CleanFolderTitle(title)
	if err != nil {
		return store.FolderRow{}, rule(err)
	}
	if err := s.tree().CheckCreate(parent); err != nil {
		return store.FolderRow{}, rule(err)
	}
	s.seq++
	r := store.FolderRow{Folder: code.Folder{ID: fmt.Sprintf("f%d", s.seq), Title: title, ParentID: parent, SortOrder: s.seq}, CreatedAt: time.Now()}
	s.rows = append(s.rows, r)
	return r, nil
}
func (s *storeWithFolders) RenameFolder(_ context.Context, id, title string) (store.FolderRow, error) {
	i := s.idx(id)
	if i < 0 {
		return store.FolderRow{}, store.ErrNotFound
	}
	title, err := code.CleanFolderTitle(title)
	if err != nil {
		return store.FolderRow{}, rule(err)
	}
	s.rows[i].Title = title
	return s.rows[i], nil
}
func (s *storeWithFolders) MoveFolder(_ context.Context, id, parent string) (store.FolderRow, error) {
	i := s.idx(id)
	if i < 0 {
		return store.FolderRow{}, store.ErrNotFound
	}
	if err := s.tree().CheckMove(id, parent); err != nil {
		return store.FolderRow{}, rule(err)
	}
	s.rows[i].ParentID = parent
	return s.rows[i], nil
}
func (s *storeWithFolders) ReorderFolders(_ context.Context, parent string, order []string) error {
	if err := s.tree().CheckOrder(parent, order); err != nil {
		return rule(err)
	}
	for n, id := range order {
		s.rows[s.idx(id)].SortOrder = n
	}
	return nil
}
func (s *storeWithFolders) DeleteFolder(_ context.Context, id string, mode code.DeleteMode) (store.DeleteResult, error) {
	i := s.idx(id)
	if i < 0 {
		return store.DeleteResult{}, store.ErrNotFound
	}
	t := s.tree()
	own := 0
	for _, c := range s.codes {
		if c.Folder == id {
			own++
		}
	}
	if mode == code.DeleteForbid && (own > 0 || len(t.Children(id)) > 0) {
		return store.DeleteResult{}, store.ErrFolderNotEmpty
	}
	doomed := map[string]bool{id: true}
	if mode == code.DeleteCascade {
		for _, d := range t.Subtree(id) {
			doomed[d] = true
		}
	}
	parent := s.rows[i].ParentID
	var res store.DeleteResult
	for slug, c := range s.codes {
		if doomed[c.Folder] {
			c.Folder = parent
			s.codes[slug] = c
			res.MovedCodes++
		}
	}
	var keep []store.FolderRow
	for _, r := range s.rows {
		switch {
		case doomed[r.ID]:
			res.RemovedFolders++
		case mode == code.DeleteToParent && r.ParentID == id:
			r.ParentID = parent
			res.MovedFolders++
			keep = append(keep, r)
		default:
			keep = append(keep, r)
		}
	}
	s.rows = keep
	return res, nil
}
func (s *storeWithFolders) MoveCodes(_ context.Context, ids []code.ID, folder string) (int, error) {
	if folder != "" && s.idx(folder) < 0 {
		return 0, store.ErrNotFound
	}
	n := 0
	for slug, c := range s.codes {
		for _, id := range ids {
			if c.ID == id {
				c.Folder = folder
				s.codes[slug] = c
				n++
			}
		}
	}
	return n, nil
}
func (s *storeWithFolders) FolderCodes(_ context.Context, folder string) ([]store.FolderCode, error) {
	out := []store.FolderCode{}
	for _, c := range s.codes {
		if c.Folder == folder {
			out = append(out, store.FolderCode{ID: c.ID, Slug: c.Slug, Title: c.Title, Items: len(c.Items), Enabled: c.Enabled})
		}
	}
	return out, nil
}

func foldersHarness(t *testing.T) (*harness, *storeWithFolders) {
	t.Helper()
	h := newHarness(t)
	sf := newStoreWithFolders(h.st)
	h2, err := New(Options{Store: sf, Sponsor: h.sp, Key: h.h.key, Instance: instance, Now: h.h.now, Messenger: h.tg})
	if err != nil {
		t.Fatal(err)
	}
	h.h = h2
	h.st.admins[500] = admin.Admin{TelegramID: 500, Perms: admin.Perms{ViewStats: true}}
	h.st.admins[600] = admin.Admin{TelegramID: 600, Perms: admin.Perms{ManageUsers: true}}
	return h, sf
}

func mk(t *testing.T, h *harness, title, parent string) folderView {
	t.Helper()
	var f folderView
	expect(t, h.do(100, "POST", "/api/folders", map[string]string{"title": title, "parent_id": parent}, &f), http.StatusCreated)
	return f
}

func TestFolderRoutesExistOnlyWithAFolderStore(t *testing.T) {
	h := newHarness(t)
	expect(t, h.do(100, "GET", "/api/folders", nil, nil), http.StatusNotFound)
}

func TestCreateRenameMoveReorderListAndDelete(t *testing.T) {
	h, _ := foldersHarness(t)
	a := mk(t, h, " Movies ", "")
	b := mk(t, h, "Music", "")
	c := mk(t, h, "Jazz", b.ID)
	if a.Title != "Movies" || c.ParentID != b.ID {
		t.Fatalf("%+v %+v", a, c)
	}
	expect(t, h.do(100, "POST", "/api/folders", map[string]string{"title": ""}, nil), http.StatusBadRequest)
	expect(t, h.do(100, "POST", "/api/folders", map[string]string{"title": "x", "parent_id": "zzz"}, nil), http.StatusBadRequest)

	var tree folderTreeView
	expect(t, h.do(100, "GET", "/api/folders", nil, &tree), http.StatusOK)
	if len(tree.Folders) != 3 || tree.MaxDepth != 5 || tree.RootCodes != 1 {
		t.Fatalf("%+v", tree)
	}

	var got folderView
	expect(t, h.do(100, "PUT", "/api/folders/"+a.ID, map[string]string{"title": "Films"}, &got), http.StatusOK)
	if got.Title != "Films" {
		t.Fatalf("%+v", got)
	}
	expect(t, h.do(100, "PUT", "/api/folders/"+a.ID, map[string]string{}, nil), http.StatusBadRequest)
	expect(t, h.do(100, "PUT", "/api/folders/nope", map[string]string{"title": "x"}, nil), http.StatusNotFound)

	// a cycle is refused
	expect(t, h.do(100, "PUT", "/api/folders/"+b.ID, map[string]string{"parent_id": c.ID}, nil), http.StatusBadRequest)
	expect(t, h.do(100, "PUT", "/api/folders/"+c.ID, map[string]string{"parent_id": a.ID}, &got), http.StatusOK)

	// reorder needs a permutation of the level
	expect(t, h.do(100, "PUT", "/api/folders/order", map[string]any{"parent_id": "", "order": []string{b.ID, a.ID}}, nil), http.StatusOK)
	expect(t, h.do(100, "PUT", "/api/folders/order", map[string]any{"parent_id": "", "order": []string{b.ID}}, nil), http.StatusBadRequest)
	expect(t, h.do(100, "PUT", "/api/folders/order", map[string]any{"parent_id": "", "order": []string{b.ID, b.ID}}, nil), http.StatusBadRequest)

	expect(t, h.do(100, "DELETE", "/api/folders/"+b.ID+"?mode=sideways", nil, nil), http.StatusBadRequest)
	expect(t, h.do(100, "DELETE", "/api/folders/"+a.ID, nil, nil), http.StatusConflict) // has Jazz
	var res map[string]int
	expect(t, h.do(100, "DELETE", "/api/folders/"+a.ID+"?mode=parent", nil, &res), http.StatusOK)
	if res["removed_folders"] != 1 || res["moved_folders"] != 1 {
		t.Fatalf("%v", res)
	}
	expect(t, h.do(100, "DELETE", "/api/folders/"+a.ID, nil, nil), http.StatusNotFound)
}

func TestMovingCodesAndReadingACodesFolder(t *testing.T) {
	h, sf := foldersHarness(t)
	a := mk(t, h, "A", "")
	b := mk(t, h, "B", a.ID)

	var f struct {
		FolderID string     `json:"folder_id"`
		Path     []pathItem `json:"path"`
	}
	expect(t, h.do(100, "GET", "/api/codes/abc/folder", nil, &f), http.StatusOK)
	if f.FolderID != "" || len(f.Path) != 0 {
		t.Fatalf("%+v", f)
	}
	expect(t, h.do(100, "PUT", "/api/codes/abc/folder", map[string]string{"folder_id": b.ID}, nil), http.StatusOK)
	expect(t, h.do(100, "GET", "/api/codes/abc/folder", nil, &f), http.StatusOK)
	if f.FolderID != b.ID || len(f.Path) != 2 || f.Path[0].Title != "A" || f.Path[1].Title != "B" {
		t.Fatalf("%+v", f)
	}
	expect(t, h.do(100, "PUT", "/api/codes/abc/folder", map[string]string{"folder_id": "nope"}, nil), http.StatusNotFound)
	expect(t, h.do(100, "PUT", "/api/codes/missing/folder", map[string]string{"folder_id": b.ID}, nil), http.StatusNotFound)

	var list []folderCodeView
	expect(t, h.do(100, "GET", "/api/folders/"+b.ID+"/codes", nil, &list), http.StatusOK)
	if len(list) != 1 || list[0].Slug != "abc" {
		t.Fatalf("%+v", list)
	}
	var moved map[string]int
	expect(t, h.do(100, "POST", "/api/folders/move-codes", map[string]any{"slugs": []string{"abc"}, "folder_id": ""}, &moved), http.StatusOK)
	if moved["moved"] != 1 || sf.codes["abc"].Folder != "" {
		t.Fatalf("%v", moved)
	}
	expect(t, h.do(100, "GET", "/api/folders/root/codes", nil, &list), http.StatusOK)
	if len(list) != 1 {
		t.Fatalf("%+v", list)
	}
	expect(t, h.do(100, "POST", "/api/folders/move-codes", map[string]any{"slugs": []string{}, "folder_id": ""}, nil), http.StatusBadRequest)
	expect(t, h.do(100, "POST", "/api/folders/move-codes", map[string]any{"slugs": []string{"missing"}, "folder_id": ""}, nil), http.StatusNotFound)
}

func TestFolderPermissions(t *testing.T) {
	h, _ := foldersHarness(t)
	a := mk(t, h, "A", "")

	// stats-only may look, not change
	expect(t, h.do(500, "GET", "/api/folders", nil, nil), http.StatusOK)
	expect(t, h.do(500, "GET", "/api/folders/"+a.ID+"/codes", nil, nil), http.StatusOK)
	expect(t, h.do(500, "POST", "/api/folders", map[string]string{"title": "x"}, nil), http.StatusForbidden)
	expect(t, h.do(500, "PUT", "/api/folders/"+a.ID, map[string]string{"title": "x"}, nil), http.StatusForbidden)
	expect(t, h.do(500, "PUT", "/api/folders/order", map[string]any{"parent_id": "", "order": []string{a.ID}}, nil), http.StatusForbidden)
	expect(t, h.do(500, "DELETE", "/api/folders/"+a.ID+"?mode=cascade", nil, nil), http.StatusForbidden)
	expect(t, h.do(500, "PUT", "/api/codes/abc/folder", map[string]string{"folder_id": a.ID}, nil), http.StatusForbidden)
	expect(t, h.do(500, "POST", "/api/folders/move-codes", map[string]any{"slugs": []string{"abc"}, "folder_id": a.ID}, nil), http.StatusForbidden)

	// users-only may not even look; nobody anonymous gets in
	expect(t, h.do(600, "GET", "/api/folders", nil, nil), http.StatusForbidden)
	expect(t, h.do(600, "GET", "/api/codes/abc/folder", nil, nil), http.StatusForbidden)
	if w := h.do(0, "GET", "/api/folders", nil, nil); w.Code < 400 {
		t.Fatalf("anonymous got %d", w.Code)
	}
	var tree folderTreeView
	expect(t, h.do(100, "GET", "/api/folders", nil, &tree), http.StatusOK)
	if len(tree.Folders) != 1 {
		t.Fatal("a forbidden call changed something")
	}
}

func (s *storeWithFolders) Folder(_ context.Context, id string) (store.FolderRow, error) {
	if i := s.idx(id); i >= 0 {
		return s.rows[i], nil
	}
	return store.FolderRow{}, fmt.Errorf("unknown folder %q", id)
}

func TestCreateEpisodeInSeason(t *testing.T) {
	h, sf := foldersHarness(t)
	series := mk(t, h, "Series", "")
	season := mk(t, h, "Season 1", series.ID)
	expect(t, h.do(100, "POST", "/api/codes", map[string]string{
		"slug": "episode-1", "title": "Episode 1", "folder_id": season.ID,
	}, nil), http.StatusCreated)
	if got := sf.codes["episode-1"].Folder; got != season.ID {
		t.Fatalf("episode folder = %q, want %q", got, season.ID)
	}
	expect(t, h.do(100, "POST", "/api/codes", map[string]string{
		"slug": "episode-2", "folder_id": "missing",
	}, nil), http.StatusBadRequest)
	if _, exists := sf.codes["episode-2"]; exists {
		t.Fatal("created a code for a missing folder")
	}
}
