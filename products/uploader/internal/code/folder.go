package code

import (
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

// Folders (Lane F): a tree that groups codes. Pure logic only; the database
// enforces the same rules (migration 0006) as a backstop.

// MaxFolderDepth is how many levels a tree may have. The root level is 1.
const MaxFolderDepth = 5

// MaxFolderTitle bounds a folder's name, in characters.
const MaxFolderTitle = 64

// Folder is one node. ParentID "" is the root level.
type Folder struct {
	ID        string
	Title     string
	ParentID  string
	SortOrder int
}

// CleanFolderTitle trims the title and refuses an empty or too long one.
func CleanFolderTitle(s string) (string, error) {
	s = strings.TrimSpace(s)
	switch {
	case s == "":
		return "", fmt.Errorf("the folder needs a name")
	case utf8.RuneCountInString(s) > MaxFolderTitle:
		return "", fmt.Errorf("the folder name is too long (at most %d characters)", MaxFolderTitle)
	case strings.ContainsAny(s, "\n\r\t"):
		return "", fmt.Errorf("the folder name must be on one line")
	case strings.Contains(s, "/"):
		return "", fmt.Errorf("the folder name cannot contain /")
	}
	return s, nil
}

// DeleteMode says what happens to what is inside a folder that is deleted.
// A code is never deleted with its folder: it moves out.
type DeleteMode string

const (
	// DeleteForbid refuses while the folder has subfolders or codes.
	DeleteForbid DeleteMode = "forbid"
	// DeleteToParent moves the subfolders and the codes up one level.
	DeleteToParent DeleteMode = "parent"
	// DeleteCascade deletes the folder and every subfolder under it; the codes
	// of all of them move to the deleted folder's parent.
	DeleteCascade DeleteMode = "cascade"
)

// ParseDeleteMode reads a mode; empty means DeleteForbid.
func ParseDeleteMode(s string) (DeleteMode, error) {
	switch m := DeleteMode(strings.ToLower(strings.TrimSpace(s))); m {
	case "", DeleteForbid:
		return DeleteForbid, nil
	case DeleteToParent, DeleteCascade:
		return m, nil
	}
	return "", fmt.Errorf("unknown delete mode %q (forbid, parent or cascade)", s)
}

// Tree is the whole set of folders, indexed.
type Tree struct {
	byID     map[string]Folder
	children map[string][]string // parent id ("" root) -> ids in display order
}

// NewTree indexes folders and orders every sibling list by SortOrder, then
// title, then id.
func NewTree(all []Folder) Tree {
	t := Tree{byID: make(map[string]Folder, len(all)), children: map[string][]string{}}
	for _, f := range all {
		t.byID[f.ID] = f
	}
	for _, f := range all {
		p := f.ParentID
		if _, ok := t.byID[p]; p != "" && !ok {
			p = "" // an orphan (cannot happen with the FK) is shown at the root
		}
		t.children[p] = append(t.children[p], f.ID)
	}
	for p := range t.children {
		ids := t.children[p]
		sort.SliceStable(ids, func(i, j int) bool {
			a, b := t.byID[ids[i]], t.byID[ids[j]]
			if a.SortOrder != b.SortOrder {
				return a.SortOrder < b.SortOrder
			}
			if a.Title != b.Title {
				return a.Title < b.Title
			}
			return a.ID < b.ID
		})
	}
	return t
}

// Get returns a folder.
func (t Tree) Get(id string) (Folder, bool) { f, ok := t.byID[id]; return f, ok }

// Children are the ids directly under parent ("" for the root), in order.
func (t Tree) Children(parent string) []string { return t.children[parent] }

// Depth is the level of a folder: a root folder is 1. 0 if unknown.
func (t Tree) Depth(id string) int {
	d := 0
	for seen := 0; id != "" && seen <= 64; seen++ {
		f, ok := t.byID[id]
		if !ok {
			return 0
		}
		d++
		id = f.ParentID
	}
	return d
}

// Height is how many levels the folder and everything under it span: a leaf
// is 1.
func (t Tree) Height(id string) int {
	h := 0
	for _, c := range t.children[id] {
		if x := t.Height(c); x > h {
			h = x
		}
	}
	return h + 1
}

// Path is the folders from the root down to id, inclusive. Nil if unknown.
func (t Tree) Path(id string) []Folder {
	var rev []Folder
	for seen := 0; id != "" && seen <= 64; seen++ {
		f, ok := t.byID[id]
		if !ok {
			return nil
		}
		rev = append(rev, f)
		id = f.ParentID
	}
	out := make([]Folder, len(rev))
	for i, f := range rev {
		out[len(rev)-1-i] = f
	}
	return out
}

// Subtree is id and every folder below it.
func (t Tree) Subtree(id string) []string {
	out := []string{id}
	for _, c := range t.children[id] {
		out = append(out, t.Subtree(c)...)
	}
	return out
}

// ErrFolderRule is a tree rule broken; the message is a sentence for a person.
type ErrFolderRule struct{ Msg string }

func (e *ErrFolderRule) Error() string { return e.Msg }

// CheckMove says whether folder id may become a child of parent ("" = root):
// not inside itself or its own subtree, and not deeper than MaxFolderDepth.
func (t Tree) CheckMove(id, parent string) error {
	if _, ok := t.byID[id]; !ok {
		return &ErrFolderRule{"there is no such folder"}
	}
	if parent == "" {
		return nil
	}
	if _, ok := t.byID[parent]; !ok {
		return &ErrFolderRule{"the destination folder does not exist"}
	}
	if parent == id {
		return &ErrFolderRule{"a folder cannot be inside itself"}
	}
	for _, s := range t.Subtree(id) {
		if s == parent {
			return &ErrFolderRule{"a folder cannot be moved inside its own subfolder"}
		}
	}
	if t.Depth(parent)+t.Height(id) > MaxFolderDepth {
		return &ErrFolderRule{fmt.Sprintf("folders can be at most %d levels deep", MaxFolderDepth)}
	}
	return nil
}

// CheckCreate says whether a new folder may be created under parent.
func (t Tree) CheckCreate(parent string) error {
	if parent == "" {
		return nil
	}
	if _, ok := t.byID[parent]; !ok {
		return &ErrFolderRule{"the parent folder does not exist"}
	}
	if t.Depth(parent)+1 > MaxFolderDepth {
		return &ErrFolderRule{fmt.Sprintf("folders can be at most %d levels deep", MaxFolderDepth)}
	}
	return nil
}

// CheckOrder says whether order is exactly the ids of parent's children, each
// once (a permutation), so a reorder can never drop or invent a folder.
func (t Tree) CheckOrder(parent string, order []string) error {
	have := t.children[parent]
	if len(order) != len(have) {
		return &ErrFolderRule{"the order must list every folder at this level exactly once"}
	}
	want := make(map[string]bool, len(have))
	for _, id := range have {
		want[id] = true
	}
	for _, id := range order {
		if !want[id] {
			return &ErrFolderRule{"the order must list every folder at this level exactly once"}
		}
		delete(want, id)
	}
	return nil
}

// Resolve finds a folder from what an admin typed in the bot: an id, a
// "Parent/Child" path of titles, or a title that is unique. ok is false when
// nothing matches; ambiguous reports a title shared by several folders.
func (t Tree) Resolve(ref string) (id string, ok bool, ambiguous bool) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", false, false
	}
	if _, found := t.byID[ref]; found {
		return ref, true, false
	}
	if strings.Contains(ref, "/") {
		parent := ""
		for _, part := range strings.Split(strings.Trim(ref, "/"), "/") {
			next := ""
			for _, c := range t.children[parent] {
				if strings.EqualFold(t.byID[c].Title, part) {
					next = c
					break
				}
			}
			if next == "" {
				return "", false, false
			}
			parent = next
		}
		return parent, parent != "", false
	}
	var hits []string
	for id, f := range t.byID {
		if strings.EqualFold(f.Title, ref) {
			hits = append(hits, id)
		}
	}
	switch len(hits) {
	case 0:
		return "", false, false
	case 1:
		return hits[0], true, false
	}
	return "", false, true
}

// Flatten lists the tree depth-first in display order, each with its level (1
// for the root level), for a text listing or an indented select.
func (t Tree) Flatten() []FlatFolder {
	var out []FlatFolder
	var walk func(parent string, depth int)
	walk = func(parent string, depth int) {
		for _, id := range t.children[parent] {
			out = append(out, FlatFolder{Folder: t.byID[id], Depth: depth})
			walk(id, depth+1)
		}
	}
	walk("", 1)
	return out
}

// FlatFolder is a folder with its level.
type FlatFolder struct {
	Folder
	Depth int
}
