package api

import (
	"context"
	"fmt"

	archivev1 "github.com/mrjvadi/platform-contracts/archive/v1"

	"github.com/mrjvadi/mediaarchive/internal/store"
)

func sourceOf(x store.Source) archivev1.Source {
	return archivev1.Source{ID: x.ID, Handle: x.Handle, Account: x.Account, State: x.State, RatePerMin: x.RatePerMin,
		Cursor: x.Cursor, BackfillCursor: x.BackfillCursor, BackfillUntilID: x.BackfillUntil,
		BackfillActive: x.BackfillOn && !x.BackfillDone, LastError: x.LastError}
}

func (s *Server) sources(ctx context.Context, _ archivev1.SourcesRequest) (archivev1.SourcesReply, error) {
	all, err := s.st.Sources(ctx)
	out := archivev1.SourcesReply{Sources: make([]archivev1.Source, 0, len(all))}
	for _, x := range all {
		out.Sources = append(out.Sources, sourceOf(x))
	}
	return out, err
}

func (s *Server) sourceSave(ctx context.Context, r archivev1.SourceSaveRequest) (archivev1.SourceReply, error) {
	x, err := s.st.SaveSource(ctx, r.ID, r.Handle, r.Account, r.RatePerMin)
	if err != nil {
		return archivev1.SourceReply{}, err
	}
	s.audit(ctx, r.Actor, "source.save", x.Handle, fmt.Sprintf("account=%s rate=%d", x.Account, x.RatePerMin))
	return archivev1.SourceReply{Source: sourceOf(x)}, nil
}

func (s *Server) sourceState(ctx context.Context, r archivev1.SourceStateRequest) (archivev1.SourceReply, error) {
	x, err := s.st.SetSourceState(ctx, r.ID, r.State)
	if err != nil {
		return archivev1.SourceReply{}, err
	}
	s.audit(ctx, r.Actor, "source."+r.State, x.Handle, "")
	return archivev1.SourceReply{Source: sourceOf(x)}, nil
}

func (s *Server) backfill(ctx context.Context, r archivev1.BackfillRequest) (archivev1.SourceReply, error) {
	x, err := s.st.SetBackfill(ctx, r.ID, r.UntilID, r.Off)
	if err != nil {
		return archivev1.SourceReply{}, err
	}
	s.audit(ctx, r.Actor, "source.backfill", x.Handle, fmt.Sprintf("until=%d off=%v", r.UntilID, r.Off))
	return archivev1.SourceReply{Source: sourceOf(x)}, nil
}
