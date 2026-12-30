package tokens

import (
	"context"
	"slices"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"

	"github.com/mrjvadi/platformbots/internal/store"
)

// Serve answers the services. Which of them may ask about which bot is the
// bus's rule (platform-nats): a subject names one bot.
func (s *Service) Serve(conn *natsx.Conn, queue string) error {
	for _, bot := range pbotv1.TokenBots() {
		err := conn.QueueRespond(pbotv1.SubjToken(bot), queue, func(ctx context.Context, body []byte) (any, error) {
			req, err := natsx.Decode[pbotv1.TokenRequest](body)
			if err != nil {
				return nil, err
			}
			reply, err := s.Ask(ctx, bot, req)
			if err != nil {
				s.c.Log.Warn("token question", "bot", bot, "service", req.Service, "err", err)
				return nil, errorsv1.New(errorsv1.CodeUnavailable, "not available")
			}
			return errorsv1.Ok(reply), nil
		})
		if err != nil {
			return err
		}
	}
	return conn.QueueRespond(pbotv1.SubjNames, queue, func(ctx context.Context, _ []byte) (any, error) {
		reply, err := s.Names(ctx)
		if err != nil {
			s.c.Log.Warn("names question", "err", err)
			return nil, errorsv1.New(errorsv1.CodeUnavailable, "not available")
		}
		return errorsv1.Ok(reply), nil
	})
}

// Ask records what the service runs and hands it the sealed saved token.
func (s *Service) Ask(ctx context.Context, bot string, req pbotv1.TokenRequest) (pbotv1.TokenReply, error) {
	if !slices.Contains(pbotv1.TokenServices(bot), req.Service) {
		return pbotv1.TokenReply{}, errorsv1.New(errorsv1.CodePermissionDenied, "that service does not use this bot")
	}
	problem := req.Problem
	if problem != pbotv1.TokenCannotOpen && problem != pbotv1.TokenRejected && problem != pbotv1.TokenRevoked {
		problem = ""
	}
	err := s.c.Store.Report(ctx, store.Running{Bot: bot, Service: req.Service, BotID: max(req.BotID, 0),
		Username: clip(req.Username), Saved: req.Saved, Revision: req.Revision, Problem: problem, NoEnv: req.NoEnv, SeenAt: s.c.Now()})
	if err != nil {
		return pbotv1.TokenReply{}, err
	}
	row, err := s.c.Store.Token(ctx, bot)
	if err != nil {
		return pbotv1.TokenReply{}, err
	}
	return pbotv1.TokenReply{Revision: row.Revision, Sealed: row.Sealed}, nil
}

func clip(username string) string {
	if len(username) > 64 {
		return username[:64]
	}
	return username
}
