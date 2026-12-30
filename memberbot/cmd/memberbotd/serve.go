package main

import (
	"context"
	"errors"
	"log/slog"
	"maps"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"

	"github.com/mrjvadi/memberbot/internal/checker"
	"github.com/mrjvadi/memberbot/internal/pool"
)

// answerer is what handle needs: the pool, or a single checker in a test.
type answerer interface {
	Check(context.Context, memberv1.CheckRequest) (checker.Result, error)
}

// serve registers the member subjects in the member-workers queue group, so
// every replica answers and each request is answered once.
func serve(conn *natsx.Conn, p *pool.Pool, m *manager, log *slog.Logger) error {
	routes := map[string]natsx.Handler{
		memberv1.SubjCheck:     handle(p, log),
		memberv1.SubjStanding:  typed(log, "standing", p.Standing),
		memberv1.SubjSuggest:   typed(log, "suggest", func(_ context.Context, r memberv1.SuggestRequest) (memberv1.SuggestReply, error) { return p.Suggest(r) }),
		memberv1.SubjAdminPool: typed(log, "pool", m.View),

		memberv1.SubjAdminPoolAdd:     typed(log, "pool.add", m.Add),
		memberv1.SubjAdminPoolTest:    typed(log, "pool.test", m.Test),
		memberv1.SubjAdminPoolPreview: typed(log, "pool.preview", m.Preview),
		memberv1.SubjAdminPoolRemove:  typed(log, "pool.remove", m.Remove),
		memberv1.SubjAdminPoolSuggest: typed(log, "pool.suggest", m.Suggest),
		memberv1.SubjAdminPoolRoles:   typed(log, "pool.roles", m.Roles),
		memberv1.SubjAdminPoolProbe:   typed(log, "pool.probe", m.Probe),
		memberv1.SubjAdminPoolPoster:  typed(log, "pool.poster", m.PosterSwitch),
	}
	if m.poster != nil {
		maps.Copy(routes, posterRoutes(m.poster, log))
	}
	for subject, h := range routes {
		if err := conn.QueueRespond(subject, memberv1.SubjQueue, h); err != nil {
			return err
		}
		log.Info("serving", "subject", subject, "queue", memberv1.SubjQueue)
	}
	return nil
}

// typed turns a pool query into a transport handler: decode, call, encode in
// the errors/v1 envelope. A request the contract refuses is answered with
// invalid_argument; nothing else a query can fail with is the caller's fault.
func typed[Req, Res any](log *slog.Logger, name string, fn func(context.Context, Req) (Res, error)) natsx.Handler {
	return func(ctx context.Context, body []byte) (any, error) {
		req, err := natsx.Decode[Req](body)
		if err != nil {
			log.Warn("query refused", "query", name, "reason", "malformed request")
			return errorsv1.Fail[Res](errorsv1.New(errorsv1.CodeInvalidArgument, "malformed request")), nil //nolint:nilerr // the refusal is the reply
		}
		res, err := fn(ctx, req)
		if err != nil {
			var we *errorsv1.Error
			if !errors.As(err, &we) {
				log.Error("query failed", "query", name, "err", err)
				we = errorsv1.New(errorsv1.CodeInternal, "internal error")
			}
			log.Warn("query refused", "query", name, "code", string(we.Code), "message", we.Message)
			return errorsv1.Fail[Res](we), nil
		}
		return errorsv1.Ok(res), nil
	}
}

// handle turns the checker into a transport handler: decode, call, encode in
// the errors/v1 envelope. A malformed request is answered, not dropped, so a
// caller does not sit until its timeout over a typo.
//
// Every refusal is logged at Warn with caller and chat (DESIGN §۶: the only
// trace of who is asking about what); each answer at Debug. User names are
// never logged, and ids only as the request carried them.
func handle(c answerer, log *slog.Logger) natsx.Handler {
	return func(ctx context.Context, body []byte) (any, error) {
		req, err := natsx.Decode[memberv1.CheckRequest](body)
		if err != nil {
			we := errorsv1.New(errorsv1.CodeInvalidArgument, "malformed request")
			log.Warn("check refused", "code", string(we.Code), "reason", "malformed request")
			return errorsv1.Fail[memberv1.CheckReply](we), nil
		}
		res, err := c.Check(ctx, req)
		if err != nil {
			var we *errorsv1.Error
			if !errors.As(err, &we) {
				log.Error("check failed", "err", err)
				we = errorsv1.New(errorsv1.CodeInternal, "internal error")
			}
			log.Warn("check refused", "caller", clip(req.Caller), "chat", req.ChatID, "code", string(we.Code), "message", we.Message)
			return errorsv1.Fail[memberv1.CheckReply](we), nil
		}
		log.Debug("check", "caller", clip(req.Caller), "chat", req.ChatID, "member", res.Reply.Member,
			"status", string(res.Reply.Status), "unverifiable", res.Reply.Unverifiable, "cached", res.Cached)
		return errorsv1.Ok(res.Reply), nil
	}
}

// clip bounds a caller-supplied string before it reaches a log line.
func clip(s string) string {
	if len(s) > 64 {
		return s[:64]
	}
	return s
}
