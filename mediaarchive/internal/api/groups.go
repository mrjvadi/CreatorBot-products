package api

import (
	"context"
	"fmt"

	archivev1 "github.com/mrjvadi/platform-contracts/archive/v1"

	"github.com/mrjvadi/mediaarchive/internal/store"
)

func reviewGroupOf(g store.ReviewGroup) archivev1.ReviewGroup {
	out := archivev1.ReviewGroup{GroupHead: archivev1.GroupHead{GroupKey: g.Key, Title: g.Title, Kind: g.Kind, Year: g.Year},
		Items: make([]archivev1.ReviewItem, 0, len(g.Items))}
	for _, x := range g.Items {
		out.Items = append(out.Items, archivev1.ReviewItem{ID: x.ID, PostID: x.PostID, Season: x.Season, Episode: x.Episode,
			Quality: x.Quality, Variant: x.Variant, Confidence: x.Confidence, Reason: x.Reason, FileName: x.FileName})
	}
	return out
}

func (s *Server) reviewGroups(ctx context.Context, r archivev1.ReviewGroupsRequest) (archivev1.ReviewGroupsReply, error) {
	gs, total, files, err := s.st.ReviewGroups(ctx, r.Limit, r.Offset)
	out := archivev1.ReviewGroupsReply{Groups: make([]archivev1.ReviewGroup, 0, len(gs)), Total: total, Files: files}
	for _, g := range gs {
		out.Groups = append(out.Groups, reviewGroupOf(g))
	}
	return out, err
}

func (s *Server) groupFix(ctx context.Context, r archivev1.GroupFixRequest) (archivev1.GroupFixReply, error) {
	key, merged, err := s.st.FixGroup(ctx, r.GroupKey, store.GroupPatch{Title: r.Title, Kind: r.Kind, Year: r.Year, ClearYear: r.ClearYear})
	if err != nil {
		return archivev1.GroupFixReply{}, err
	}
	g, err := s.st.ReviewGroup(ctx, key)
	if err != nil {
		return archivev1.GroupFixReply{}, err
	}
	s.audit(ctx, r.Actor, "review.group.fix", r.GroupKey, fmt.Sprintf("to=%s merged=%v", key, merged))
	return archivev1.GroupFixReply{Group: reviewGroupOf(g), Merged: merged}, nil
}

func (s *Server) groupApprove(ctx context.Context, r archivev1.GroupDecideRequest) (archivev1.GroupDecideReply, error) {
	return s.decideGroup(ctx, r, true)
}

func (s *Server) groupReject(ctx context.Context, r archivev1.GroupDecideRequest) (archivev1.GroupDecideReply, error) {
	return s.decideGroup(ctx, r, false)
}

func (s *Server) decideGroup(ctx context.Context, r archivev1.GroupDecideRequest, approve bool) (archivev1.GroupDecideReply, error) {
	n, err := s.st.DecideGroup(ctx, r.GroupKey, r.ItemIDs, r.All, approve)
	if err != nil {
		return archivev1.GroupDecideReply{}, err
	}
	action := "review.group.reject"
	if approve {
		action = "review.group.approve"
	}
	s.audit(ctx, r.Actor, action, r.GroupKey, fmt.Sprintf("changed=%d all=%v", n, r.All))
	return archivev1.GroupDecideReply{Changed: n}, nil
}

func (s *Server) assetGroups(ctx context.Context, r archivev1.AssetGroupsRequest) (archivev1.AssetGroupsReply, error) {
	gs, total, err := s.st.AssetGroups(ctx, r.Query, r.State, r.Limit, r.Offset)
	out := archivev1.AssetGroupsReply{Groups: make([]archivev1.AssetGroup, 0, len(gs)), Total: total}
	for _, g := range gs {
		ag := archivev1.AssetGroup{GroupHead: archivev1.GroupHead{GroupKey: g.Key, Title: g.Title, Kind: g.Kind, Year: g.Year},
			Items: make([]archivev1.Item, 0, len(g.Assets))}
		for _, a := range g.Assets {
			ag.Items = append(ag.Items, itemOf(a))
		}
		out.Groups = append(out.Groups, ag)
	}
	return out, err
}
