package archive

import (
	"context"
	"errors"
	"fmt"

	archivev1 "github.com/mrjvadi/platform-contracts/archive/v1"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// apply turns one catalog entry into a code, or hides it.
//
// A withdrawn asset disables its code and keeps it, so a later republish turns
// it back on; an asset the bot never had and is already withdrawn is not
// created at all.
func (s *Syncer) apply(ctx context.Context, tree *folderTree, it archivev1.Item, res *Result) error {
	if it.GroupChatID != s.cfg.Group {
		s.cfg.Log.Warn("shared archive: entry for another group ignored", "asset", it.Asset)
		res.Skipped++
		return nil
	}
	slug := code.ArchiveSlug(s.cfg.Group, it.Asset)
	existing, err := s.cfg.Store.CodeBySlug(ctx, slug)
	switch {
	case err == nil:
		return s.update(ctx, tree, existing, it, res)
	case errors.Is(err, store.ErrNotFound):
		if it.State == archivev1.StateWithdrawn {
			return nil
		}
		return s.create(ctx, tree, slug, it, res)
	}
	return fmt.Errorf("archive: read code: %w", err)
}

func (s *Syncer) create(ctx context.Context, tree *folderTree, slug code.Slug, it archivev1.Item, res *Result) error {
	p := place(it)
	folder, err := tree.Path(ctx, p.path)
	if err != nil {
		return err
	}
	c, err := code.New(code.ID(slug), slug, p.title, s.cfg.Owner, s.cfg.Now())
	if err != nil {
		return fmt.Errorf("archive: new code for %s: %w", it.Asset, err)
	}
	c.Folder = folder
	if s.cfg.Defaults != nil {
		c = s.cfg.Defaults(ctx, c)
	}
	c.Items = refItems(it)
	if err := s.cfg.Store.SaveCode(ctx, c); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return nil // another run created it first
		}
		return fmt.Errorf("archive: save %s: %w", it.Asset, err)
	}
	res.Added++
	return nil
}

// update refreshes the references and the state of a code the bot already
// has. The owner's own settings on it (protect, limits, gates) are kept.
func (s *Syncer) update(ctx context.Context, tree *folderTree, c code.Code, it archivev1.Item, res *Result) error {
	enabled := it.State == archivev1.StatePublished
	items := refItems(it)
	if c.Enabled == enabled && sameRefs(c.Items, items) {
		return nil
	}
	p := place(it)
	folder, err := tree.Path(ctx, p.path)
	if err != nil {
		return err
	}
	c.Enabled, c.Items, c.Title, c.Folder = enabled, items, p.title, folder
	c.UpdatedAt = s.cfg.Now()
	if err := s.cfg.Store.SaveCode(ctx, c); err != nil {
		return fmt.Errorf("archive: save %s: %w", it.Asset, err)
	}
	if enabled {
		res.Updated++
	} else {
		res.Hidden++
	}
	return nil
}

// refItems builds one ref item per group message; the caption rides on the
// first so the owner's search and the panel can show it.
func refItems(it archivev1.Item) []code.Item {
	out := make([]code.Item, len(it.MessageIDs))
	for i, id := range it.MessageIDs {
		out[i] = code.Item{
			Position: i, Kind: code.KindRef, TokenFingerprint: code.RefPlaceholderFingerprint,
			Ref: code.StorageRef{ChatID: it.GroupChatID, MessageID: int64(id)},
		}
	}
	if len(out) > 0 {
		out[0].Caption = it.Caption
	}
	return out
}

func sameRefs(a, b []code.Item) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Kind != b[i].Kind || a[i].Ref != b[i].Ref || a[i].Caption != b[i].Caption {
			return false
		}
	}
	return true
}
