package bot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

func (r *rig) folderID(t *testing.T, title string) string {
	t.Helper()
	v, err := r.st.FolderTree(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range v.Folders {
		if f.Title == title {
			return f.ID
		}
	}
	t.Fatalf("no folder %q", title)
	return ""
}

func (r *rig) buttons() []string {
	var out []string
	if l := r.tg.last(); l.kb != nil {
		for _, row := range l.kb.InlineKeyboard {
			for _, b := range row {
				out = append(out, b.Text+"|"+b.CallbackData)
			}
		}
	}
	return out
}

func hasButton(btns []string, sub string) bool {
	for _, b := range btns {
		if strings.Contains(b, sub) {
			return true
		}
	}
	return false
}

func TestFolderCommandsCreateRenameMoveOrderAndDelete(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.build(t, "abc")
	r.build(t, "def")

	r.say(owner, "/folder new root Movies")
	r.say(owner, "/folder new root Music")
	r.say(owner, "/folder new Movies Action")
	movies, action := r.folderID(t, "Movies"), r.folderID(t, "Action")
	c, _ := r.st.Folder(ctx, action)
	if c.ParentID != movies {
		t.Fatalf("subfolder under %q: %+v", movies, c)
	}

	r.say(owner, "/folder rename Music Tunes")
	r.folderID(t, "Tunes")

	r.say(owner, "/folder move abc def Movies/Action")
	if got := r.code(t, "abc").Folder; got != action {
		t.Fatalf("abc in %q", got)
	}
	r.say(owner, "/folder ls Movies/Action")
	if txt := r.tg.last().text; !strings.Contains(txt, "abc") || !strings.Contains(txt, "def") {
		t.Fatalf("ls: %q", txt)
	}
	r.say(owner, "/folder ls")
	if txt := r.tg.last().text; !strings.Contains(txt, "Movies") || !strings.Contains(txt, "Tunes") {
		t.Fatalf("tree: %q", txt)
	}

	r.say(owner, "/folder order Tunes 1")
	tunes, _ := r.st.Folder(ctx, r.folderID(t, "Tunes"))
	mv, _ := r.st.Folder(ctx, movies)
	if tunes.SortOrder >= mv.SortOrder {
		t.Fatalf("order: tunes %d movies %d", tunes.SortOrder, mv.SortOrder)
	}

	// cycle is refused with a sentence
	r.say(owner, "/folder mv Movies Action")
	if txt := r.tg.last().text; !strings.Contains(txt, "زیرپوشه") {
		t.Fatalf("cycle: %q", txt)
	}

	// delete asks first, refuses a non-empty folder, and never deletes a code
	r.say(owner, "/folder rm Movies")
	if txt := r.tg.last().text; !strings.Contains(txt, "خالی نیست") || r.tg.last().kb != nil {
		t.Fatalf("non-empty must be refused with options: %q", txt)
	}
	r.say(owner, "/folder rm Movies cascade")
	btns := r.buttons()
	if len(btns) != 2 {
		t.Fatalf("confirm buttons: %v", btns)
	}
	r.press(owner, strings.SplitN(btns[1], "|", 2)[1]) // no
	if _, err := r.st.Folder(ctx, movies); err != nil {
		t.Fatal("cancel deleted it")
	}
	r.press(owner, strings.SplitN(btns[0], "|", 2)[1]) // yes
	if _, err := r.st.Folder(ctx, movies); err == nil {
		t.Fatal("confirm did not delete")
	}
	if got := r.code(t, "abc").Folder; got != "" {
		t.Fatalf("the code should have moved up to the root, is in %q", got)
	}
}

func TestOnlyAnAdminWithCodeRightsSeesTheFolderCommand(t *testing.T) {
	r := setup(t)
	r.say(user, "/folder new root Sneaky")
	if r.tg.last().text != "این دستور را نمی‌شناسم." {
		t.Fatalf("got %q", r.tg.last().text)
	}
	if v, _ := r.st.FolderTree(context.Background()); len(v.Folders) != 0 {
		t.Fatal("a stranger created a folder")
	}
	// the delete confirmation button is not a back door either
	r.say(owner, "/folder new root Keep")
	id := r.folderID(t, "Keep")
	r.press(user, "fd:y:cascade:"+id)
	if _, err := r.st.Folder(context.Background(), id); err != nil {
		t.Fatal("a stranger deleted a folder through the button")
	}
}

func TestUsersBrowseOnlyWhatAsksNothingOfThem(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.build(t, "free")
	r.build(t, "secret")
	r.build(t, "hidden")
	r.say(owner, "/folder new root Open")
	r.say(owner, "/folder new root Vault")
	r.say(owner, "/folder move free Open")
	r.say(owner, "/folder move secret Open")
	r.say(owner, "/folder move hidden Vault")
	for _, slug := range []code.Slug{"secret", "hidden"} {
		c, _ := r.st.CodeBySlug(ctx, slug)
		c.Gates.RequireMembership = []int64{-1001}
		if err := r.st.SaveCode(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	open, vault := r.folderID(t, "Open"), r.folderID(t, "Vault")

	r.tg.reset()
	r.say(user, "/folders")
	btns := r.buttons()
	if !hasButton(btns, "Open") || hasButton(btns, "Vault") {
		t.Fatalf("top level must list only the folder with an ungated code: %v", btns)
	}
	if strings.Contains(r.allText(), "Vault") {
		t.Fatal("the name of a gated-only folder leaked")
	}

	r.press(user, "fo:o:"+open+":0")
	btns = r.buttons()
	if !hasButton(btns, "A file") || len(btns) != 3 { // the code, "back" and "home"
		t.Fatalf("inside: %v", btns)
	}
	if strings.Contains(r.allText(), "secret") {
		t.Fatal("a gated code was named")
	}

	// opening the gated-only folder by id looks like a missing one
	r.tg.reset()
	r.press(user, "fo:o:"+vault+":0")
	if txt := r.tg.last().text; !strings.Contains(txt, "فعلاً چیزی برای نمایش نیست.") || strings.Contains(txt, "Vault") {
		t.Fatalf("got %q", txt)
	}

	// pressing the free code delivers it
	free := r.code(t, "free")
	r.tg.reset()
	r.press(user, "fo:c:"+string(free.ID))
	if files := r.tg.files(); len(files) != 1 {
		t.Fatalf("delivered %v", files)
	}
	// pressing a forged button for a gated code still meets the gate
	r.tg.reset()
	sec := r.code(t, "secret")
	r.press(user, "fo:c:"+string(sec.ID))
	if len(r.tg.files()) != 0 {
		t.Fatal("a gated code was delivered through browsing")
	}
}

func TestBrowsingShowsNothingWhileAMandatoryLibraryLockGatesEveryCode(t *testing.T) {
	r, _ := setupLocks(t)
	r.build(t, "free")
	r.say(owner, "/folder new root Open")
	r.say(owner, "/folder move free Open")
	open := r.folderID(t, "Open")
	free := r.code(t, "free")

	r.tg.reset()
	r.say(user, "/folders")
	if !hasButton(r.buttons(), "Open") {
		t.Fatalf("no lock: the folder shows: %v", r.buttons())
	}
	r.say(owner, "/gl add @mychannel optional")
	r.tg.reset()
	r.say(user, "/folders")
	if !hasButton(r.buttons(), "Open") {
		t.Fatal("an optional lock gates nothing")
	}

	mandatory := forcejoin.Mandatory
	lib, _ := r.st.LockLibrary(context.Background())
	if _, err := r.st.PatchLock(context.Background(), lib[0].ID, store.LockPatch{Mode: &mandatory}); err != nil {
		t.Fatal(err)
	}
	r.tg.reset()
	r.say(user, "/folders")
	if l := r.tg.last(); l.kb != nil || !strings.Contains(l.text, "فعلاً چیزی برای نمایش نیست.") {
		t.Fatalf("with a mandatory library lock browsing lists nothing: %+v", l)
	}
	r.tg.reset()
	r.press(user, "fo:o:"+open+":0")
	if l := r.tg.last(); l.kb != nil || strings.Contains(l.text, "Open") {
		t.Fatalf("opening a folder by id must list nothing either: %+v", l)
	}
	r.press(user, "fo:c:"+string(free.ID))
	if len(r.tg.files()) != 0 {
		t.Fatal("delivered through browsing while a mandatory lock is on")
	}
}
