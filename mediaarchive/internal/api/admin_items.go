package api

import (
	"context"
	"fmt"

	archivev1 "github.com/mrjvadi/platform-contracts/archive/v1"

	"github.com/mrjvadi/mediaarchive/internal/parse"
	"github.com/mrjvadi/mediaarchive/internal/pipeline"
	"github.com/mrjvadi/mediaarchive/internal/store"
)

func pipelineItemOf(x store.Item) archivev1.PipelineItem {
	return archivev1.PipelineItem{ID: x.ID, SourceID: x.SourceID, PostID: x.PostID, State: x.State, Step: x.Step,
		Reason: x.Reason, Attempts: x.Attempts, Confidence: x.Confidence,
		Meta:       archivev1.Metadata{Kind: x.Kind, Title: x.Title, Year: x.Year, Season: x.Season, Episode: x.Episode, Quality: x.Quality, Variant: x.Variant},
		Transcript: x.Transcript, Asset: store.AssetID(x.SourceID, x.PostID, x.Part)}
}

func itemsOf(xs []store.Item) []archivev1.PipelineItem {
	out := make([]archivev1.PipelineItem, 0, len(xs))
	for _, x := range xs {
		out = append(out, pipelineItemOf(x))
	}
	return out
}

func (s *Server) items(ctx context.Context, r archivev1.ItemsRequest) (archivev1.ItemsReply, error) {
	xs, total, err := s.st.Items(ctx, store.ItemFilter{SourceID: r.SourceID, State: r.State, Reason: r.Reason, Limit: r.Limit, Offset: r.Offset})
	return archivev1.ItemsReply{Items: itemsOf(xs), Total: total}, err
}

func (s *Server) reviews(ctx context.Context, r archivev1.ReviewsRequest) (archivev1.ItemsReply, error) {
	xs, total, err := s.st.Items(ctx, store.ItemFilter{State: store.StateReview, Limit: r.Limit, Offset: r.Offset})
	return archivev1.ItemsReply{Items: itemsOf(xs), Total: total}, err
}

func (s *Server) itemRetry(ctx context.Context, r archivev1.ItemRequest) (archivev1.ItemReply, error) {
	x, err := s.st.Requeue(ctx, r.ItemID)
	if err != nil {
		return archivev1.ItemReply{}, err
	}
	s.audit(ctx, r.Actor, "item.retry", fmt.Sprint(r.ItemID), "")
	return archivev1.ItemReply{Item: pipelineItemOf(x)}, nil
}

// itemsReprocess puts the posts skipped for having no file or bot link back
// in the queue; the worker reads them again.
func (s *Server) itemsReprocess(ctx context.Context, r archivev1.ReprocessRequest) (archivev1.ReprocessReply, error) {
	n, err := s.st.QueueReprocess(ctx, r.SourceID, pipeline.ReasonNoFile)
	if err != nil {
		return archivev1.ReprocessReply{}, err
	}
	s.audit(ctx, r.Actor, "items.reprocess", fmt.Sprint(r.SourceID), fmt.Sprintf("queued=%d", n))
	return archivev1.ReprocessReply{Queued: n}, nil
}

func (s *Server) reviewFix(ctx context.Context, r archivev1.ReviewFixRequest) (archivev1.ItemReply, error) {
	m := r.Meta
	key := parse.GroupKey(m.Kind, m.Title, m.Year)
	if key == "" {
		return archivev1.ItemReply{}, store.ErrNoTitle
	}
	x, err := s.st.FixMeta(ctx, r.ItemID, store.Meta{Kind: m.Kind, Title: m.Title, Quality: parse.NormalizeQuality(m.Quality), Year: m.Year,
		Season: m.Season, Episode: m.Episode, GroupKey: key})
	if err != nil {
		return archivev1.ItemReply{}, err
	}
	s.audit(ctx, r.Actor, "review.fix", fmt.Sprint(r.ItemID), "")
	return archivev1.ItemReply{Item: pipelineItemOf(x)}, nil
}

func (s *Server) reviewApprove(ctx context.Context, r archivev1.ItemRequest) (archivev1.ItemReply, error) {
	return s.decide(ctx, r, true)
}

func (s *Server) reviewReject(ctx context.Context, r archivev1.ItemRequest) (archivev1.ItemReply, error) {
	return s.decide(ctx, r, false)
}

func (s *Server) decide(ctx context.Context, r archivev1.ItemRequest, approve bool) (archivev1.ItemReply, error) {
	x, err := s.st.Decide(ctx, r.ItemID, approve)
	if err != nil {
		return archivev1.ItemReply{}, err
	}
	action := "review.reject"
	if approve {
		action = "review.approve"
	}
	s.audit(ctx, r.Actor, action, fmt.Sprint(r.ItemID), "")
	return archivev1.ItemReply{Item: pipelineItemOf(x)}, nil
}

func (s *Server) assets(ctx context.Context, r archivev1.AssetsRequest) (archivev1.AssetsReply, error) {
	as, total, err := s.st.SearchAssets(ctx, r.Query, r.State, r.Limit, r.Offset)
	out := archivev1.AssetsReply{Items: make([]archivev1.Item, 0, len(as)), Total: total}
	for _, a := range as {
		out.Items = append(out.Items, itemOf(a))
	}
	return out, err
}

func (s *Server) withdraw(ctx context.Context, r archivev1.WithdrawRequest) (archivev1.WithdrawReply, error) {
	changed, err := s.st.Withdraw(ctx, r.Asset, "operator:"+r.Reason)
	if err != nil {
		return archivev1.WithdrawReply{}, err
	}
	s.audit(ctx, r.Actor, "asset.withdraw", r.Asset, r.Reason)
	return archivev1.WithdrawReply{Changed: changed}, nil
}

func (s *Server) stats(ctx context.Context, _ archivev1.StatsRequest) (archivev1.StatsReply, error) {
	counts, err := s.st.Counts(ctx)
	if err != nil {
		return archivev1.StatsReply{}, err
	}
	pub, wd, latest, err := s.st.AssetStats(ctx)
	return archivev1.StatsReply{ByState: counts, Published: pub, Withdrawn: wd, LatestCursor: latest}, err
}
