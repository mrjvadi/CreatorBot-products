// Package api answers mediaarchive's NATS subjects: the signed catalog for
// products and the operator's archive subjects for the panel.
package api

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log/slog"
	"time"

	archivev1 "github.com/mrjvadi/platform-contracts/archive/v1"
	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"

	"github.com/mrjvadi/mediaarchive/internal/store"
)

// answerTTL is how long a signed catalog page may be used.
const answerTTL = 5 * time.Minute

// Server holds what the handlers need.
type Server struct {
	st  *store.Store
	key ed25519.PrivateKey
	now func() time.Time
	log *slog.Logger
}

// New builds the server. key signs catalog pages.
func New(st *store.Store, key ed25519.PrivateKey, now func() time.Time, log *slog.Logger) *Server {
	return &Server{st: st, key: key, now: now, log: log}
}

// Handlers maps every subject of the contract to its handler.
func (s *Server) Handlers() map[string]natsx.Handler {
	return map[string]natsx.Handler{
		archivev1.SubjCatalog:             typed(s, s.catalog),
		archivev1.SubjAdminSources:        typed(s, s.sources),
		archivev1.SubjAdminSourceSave:     typed(s, s.sourceSave),
		archivev1.SubjAdminSourceState:    typed(s, s.sourceState),
		archivev1.SubjAdminBackfill:       typed(s, s.backfill),
		archivev1.SubjAdminItems:          typed(s, s.items),
		archivev1.SubjAdminItemRetry:      typed(s, s.itemRetry),
		archivev1.SubjAdminItemsReprocess: typed(s, s.itemsReprocess),
		archivev1.SubjAdminReviews:        typed(s, s.reviews),
		archivev1.SubjAdminReviewFix:      typed(s, s.reviewFix),
		archivev1.SubjAdminReviewApprove:  typed(s, s.reviewApprove),
		archivev1.SubjAdminReviewReject:   typed(s, s.reviewReject),
		archivev1.SubjAdminAssets:         typed(s, s.assets),
		archivev1.SubjAdminWithdraw:       typed(s, s.withdraw),
		archivev1.SubjAdminStats:          typed(s, s.stats),
		archivev1.SubjAdminReviewGroups:   typed(s, s.reviewGroups),
		archivev1.SubjAdminGroupFix:       typed(s, s.groupFix),
		archivev1.SubjAdminGroupApprove:   typed(s, s.groupApprove),
		archivev1.SubjAdminGroupReject:    typed(s, s.groupReject),
		archivev1.SubjAdminAssetGroups:    typed(s, s.assetGroups),
	}
}

// Register serves every subject in the archive queue group.
func (s *Server) Register(conn *natsx.Conn) error {
	for subj, h := range s.Handlers() {
		if err := conn.QueueRespond(subj, archivev1.SubjQueue, h); err != nil {
			return err
		}
	}
	return nil
}

type validator interface{ Validate() error }

// typed turns a handler over typed request and reply into a transport
// handler. Failures are answered as values, a panic as a generic error.
func typed[Req validator, Res any](s *Server, fn func(context.Context, Req) (Res, error)) natsx.Handler {
	return func(ctx context.Context, body []byte) (out any, _ error) {
		defer func() {
			if r := recover(); r != nil {
				s.log.Error("handler panic")
				out = errorsv1.Fail[Res](errorsv1.New(errorsv1.CodeInternal, "internal error"))
			}
		}()
		req, err := natsx.Decode[Req](body)
		if err != nil {
			return errorsv1.Fail[Res](errorsv1.New(errorsv1.CodeInvalidArgument, "malformed request")), nil
		}
		if err := req.Validate(); err != nil {
			return errorsv1.Fail[Res](errorsv1.New(errorsv1.CodeInvalidArgument, err.Error())), nil
		}
		res, err := fn(ctx, req)
		if err != nil {
			return errorsv1.Fail[Res](s.fail(err)), nil
		}
		return errorsv1.Ok(res), nil
	}
}

func (s *Server) fail(err error) *errorsv1.Error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return errorsv1.New(errorsv1.CodeNotFound, "not found")
	case errors.Is(err, store.ErrNoTitle):
		return errorsv1.New(errorsv1.CodeInvalidArgument, "the title does not name anything").WithReason("no_title")
	case errors.Is(err, store.ErrConflict):
		return errorsv1.New(errorsv1.CodeAlreadyExists, "already exists").WithReason("handle_exists")
	}
	s.log.Error("request failed", "err", err)
	return errorsv1.New(errorsv1.CodeInternal, "internal error")
}

// audit records an operator's command; a failure to record is logged, never
// hidden, and does not undo the command.
func (s *Server) audit(ctx context.Context, actor int64, action, subject, detail string) {
	if err := s.st.Audit(ctx, actor, action, subject, detail); err != nil {
		s.log.Error("audit", "action", action, "err", err)
	}
}
