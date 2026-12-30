package archive

import (
	"context"
	"fmt"
	"strings"

	archivev1 "github.com/mrjvadi/platform-contracts/archive/v1"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Folder names the shared archive files its codes under.
const (
	filmsFolder  = "فیلم‌ها"
	seriesFolder = "سریال‌ها"
)

// folderTree finds or creates the folders of one sync run. It reads the
// folder list once; every folder it creates is remembered, so a batch of
// hundreds of episodes costs one read.
type folderTree struct {
	store   FolderStore
	known   map[string]string // parent id + "/" + title -> folder id
	loaded  bool
	created int
}

func newFolderTree(s FolderStore) *folderTree {
	return &folderTree{store: s, known: map[string]string{}}
}

func (t *folderTree) load(ctx context.Context) error {
	if t.loaded {
		return nil
	}
	rows, err := t.store.Folders(ctx)
	if err != nil {
		return fmt.Errorf("archive: list folders: %w", err)
	}
	for _, f := range rows {
		t.known[f.ParentID+"/"+f.Title] = f.ID
	}
	t.loaded = true
	return nil
}

// Path returns the id of the last folder of path, creating what is missing.
func (t *folderTree) Path(ctx context.Context, path []string) (string, error) {
	if err := t.load(ctx); err != nil {
		return "", err
	}
	parent := ""
	for _, raw := range path {
		title, err := code.CleanFolderTitle(raw)
		if err != nil {
			return "", fmt.Errorf("archive: folder %q: %w", raw, err)
		}
		key := parent + "/" + title
		id, ok := t.known[key]
		if !ok {
			row, err := t.store.CreateFolder(ctx, title, parent)
			if err != nil {
				return "", fmt.Errorf("archive: create folder %q: %w", title, err)
			}
			id = row.ID
			t.known[key] = id
			t.created++
		}
		parent = id
	}
	return parent, nil
}

// placement says where an asset goes and what its code is called.
type placement struct {
	path  []string
	title string
}

// place maps catalog metadata to the folder path and code title: a film goes
// in «فیلم‌ها»; an episode in «سریال‌ها/<title>/فصل N», titled «قسمت E». A
// subtitled or dubbed version says so after the name («قسمت 1 · دوبله»), so the
// two versions of one episode are two codes of one folder.
func place(it archivev1.Item) placement {
	it.Title = cleanName(it.Title)
	switch it.Kind {
	case archivev1.KindSeries:
		path := []string{seriesFolder, it.Title}
		if it.Season > 0 {
			path = append(path, fmt.Sprintf("فصل %d", it.Season))
		}
		name := it.Title
		if it.Episode > 0 {
			name = fmt.Sprintf("قسمت %d", it.Episode)
		}
		return placement{path: path, title: withQuality(withVariant(name, it.Variant), it.Quality)}
	default:
		name := it.Title
		if it.Year > 0 {
			name = fmt.Sprintf("%s (%d)", name, it.Year)
		}
		return placement{path: []string{filmsFolder}, title: withQuality(withVariant(name, it.Variant), it.Quality)}
	}
}

// cleanName makes a catalog title safe as a folder name: one line, no slash,
// at most MaxFolderTitle characters. A catalog title must never stop a sync.
func cleanName(s string) string {
	s = strings.Join(strings.Fields(strings.NewReplacer("/", " ", "\\", " ").Replace(s)), " ")
	if r := []rune(s); len(r) > code.MaxFolderTitle {
		s = strings.TrimSpace(string(r[:code.MaxFolderTitle]))
	}
	if s == "" {
		return "بدون عنوان"
	}
	return s
}

// withVariant adds the version's label; a variant this bot does not know adds
// nothing, so a newer catalog never breaks a sync.
func withVariant(name, variant string) string {
	switch variant {
	case archivev1.VariantSub:
		return name + " · زیرنویس"
	case archivev1.VariantDub:
		return name + " · دوبله"
	}
	return name
}

func withQuality(name, quality string) string {
	if quality == "" {
		return name
	}
	return name + " · " + quality
}

// FolderStore is the folder part of the store the sync needs.
type FolderStore interface {
	Folders(context.Context) ([]store.FolderRow, error)
	CreateFolder(ctx context.Context, title, parent string) (store.FolderRow, error)
}
