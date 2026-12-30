package code

import "testing"

func chain(n int) []Folder {
	var out []Folder
	parent := ""
	for i := 1; i <= n; i++ {
		id := string(rune('a' + i - 1))
		out = append(out, Folder{ID: id, Title: "L" + id, ParentID: parent})
		parent = id
	}
	return out
}

func TestTreeDepthHeightAndPath(t *testing.T) {
	tr := NewTree(chain(5))
	if tr.Depth("e") != 5 || tr.Height("a") != 5 || tr.Height("e") != 1 {
		t.Fatalf("%d %d %d", tr.Depth("e"), tr.Height("a"), tr.Height("e"))
	}
	if p := tr.Path("c"); len(p) != 3 || p[0].ID != "a" || p[2].ID != "c" {
		t.Fatalf("%+v", p)
	}
	if tr.Path("zz") != nil || tr.Depth("zz") != 0 {
		t.Fatal("unknown folder")
	}
}

func TestChecksRefuseCyclesDepthAndBadOrders(t *testing.T) {
	tr := NewTree(append(chain(5), Folder{ID: "x", Title: "X"}, Folder{ID: "y", Title: "Y", ParentID: "x"}))
	for name, err := range map[string]error{
		"create below the floor": tr.CheckCreate("e"),
		"self":                   tr.CheckMove("a", "a"),
		"own subtree":            tr.CheckMove("a", "c"),
		"too deep":               tr.CheckMove("a", "y"),
		"missing folder":         tr.CheckMove("nope", ""),
		"missing parent":         tr.CheckMove("x", "nope"),
		"short order":            tr.CheckOrder("", []string{"a"}),
		"repeated order":         tr.CheckOrder("", []string{"a", "a"}),
		"foreign order":          tr.CheckOrder("", []string{"a", "b"}),
	} {
		if err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	for name, err := range map[string]error{
		"create":     tr.CheckCreate("d"),
		"to root":    tr.CheckMove("c", ""),
		"shallow":    tr.CheckMove("y", "c"),
		"good order": tr.CheckOrder("", []string{"x", "a"}),
	} {
		if err != nil {
			t.Errorf("%s refused: %v", name, err)
		}
	}
}

func TestResolveByIDPathAndUniqueTitle(t *testing.T) {
	tr := NewTree([]Folder{
		{ID: "f1", Title: "Movies"}, {ID: "f2", Title: "Action", ParentID: "f1"},
		{ID: "f3", Title: "Music"}, {ID: "f4", Title: "Action", ParentID: "f3"},
	})
	if id, ok, _ := tr.Resolve("f3"); !ok || id != "f3" {
		t.Fatal("id")
	}
	if id, ok, _ := tr.Resolve("movies/action"); !ok || id != "f2" {
		t.Fatalf("path %q", id)
	}
	if _, ok, amb := tr.Resolve("Action"); ok || !amb {
		t.Fatal("a shared title is ambiguous")
	}
	if id, ok, _ := tr.Resolve("music"); !ok || id != "f3" {
		t.Fatal("unique title")
	}
	if _, ok, _ := tr.Resolve("nope"); ok {
		t.Fatal("unknown")
	}
}

func TestTitlesAndDeleteModes(t *testing.T) {
	if s, err := CleanFolderTitle("  Hi "); err != nil || s != "Hi" {
		t.Fatal(s, err)
	}
	for _, bad := range []string{"", "  ", "a/b", "a\nb", string(make([]rune, 65))} {
		if _, err := CleanFolderTitle(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if m, err := ParseDeleteMode(""); err != nil || m != DeleteForbid {
		t.Fatal(m, err)
	}
	if _, err := ParseDeleteMode("all"); err == nil {
		t.Fatal("unknown mode accepted")
	}
}
