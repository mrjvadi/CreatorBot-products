package api

import (
	"context"

	archivev1 "github.com/mrjvadi/platform-contracts/archive/v1"

	"github.com/mrjvadi/mediaarchive/internal/store"
)

// catalog answers a product's incremental question with a signed page.
func (s *Server) catalog(ctx context.Context, r archivev1.CatalogRequest) (archivev1.PageReply, error) {
	limit := r.Limit
	if limit == 0 {
		limit = archivev1.DefaultPage
	}
	assets, more, err := s.st.Catalog(ctx, r.Since, limit)
	if err != nil {
		return archivev1.PageReply{}, err
	}
	page := archivev1.Page{Instance: r.Instance, Since: r.Since, Next: r.Since, More: more,
		Items: make([]archivev1.Item, 0, len(assets)), ExpiresAt: s.now().Add(answerTTL)}
	for _, a := range assets {
		page.Items = append(page.Items, itemOf(a))
		page.Next = a.Cursor
	}
	return archivev1.Sign(s.key, page)
}

func itemOf(a store.Asset) archivev1.Item {
	ids := make([]int, len(a.MessageIDs))
	for i, v := range a.MessageIDs {
		ids[i] = int(v)
	}
	return archivev1.Item{Asset: a.Asset, State: a.State, Kind: a.Kind, Title: a.Title, Year: a.Year, Season: a.Season,
		Episode: a.Episode, Quality: a.Quality, Variant: a.Variant, GroupKey: a.GroupKey, GroupTitle: groupTitle(a), GroupChatID: a.GroupChat, MessageIDs: ids, Caption: a.Caption, Cursor: a.Cursor}
}

// groupTitle is the title a product names the group's folder with; only an
// asset that has a group has one.
func groupTitle(a store.Asset) string {
	if a.GroupKey == "" {
		return ""
	}
	return a.Title
}
