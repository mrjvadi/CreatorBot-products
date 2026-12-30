package tokens

import (
	"context"
	"slices"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"

	"github.com/mrjvadi/platformbots/internal/store"
)

// Preview is what a token would change, before it is saved.
type Preview struct {
	BotID    int64  `json:"bot_id"`
	Username string `json:"username"`
	SameBot  bool   `json:"same_bot"`
}

// target is a token about to become current: nil sealed is the environment's.
type target struct {
	Who
	sealed []byte
}

// Check says whether token can be saved for bot, without saving it.
func (s *Service) Check(ctx context.Context, bot, token string) (Preview, error) {
	cur, who, running, err := s.acceptable(ctx, bot, token)
	if err != nil {
		return Preview{}, err
	}
	return Preview{who.ID, who.Username, current(cur, running).ID == who.ID}, nil
}

// acceptable is every check that needs no lock.
func (s *Service) acceptable(ctx context.Context, bot, token string) (store.Token, Who, []store.Running, error) {
	var none store.Token
	if !s.c.Box.Available() {
		return none, Who{}, nil, ErrNoKey
	}
	cur, err := s.c.Store.Token(ctx, bot)
	if err != nil {
		return none, Who{}, nil, err
	}
	if cur.Sealed != nil {
		if old, err := s.c.Box.Open(cur.Sealed, pbotv1.TokenAAD(bot)); err == nil && old == token {
			return none, Who{}, nil, ErrCurrent
		}
	}
	who, err := s.check(ctx, token)
	if err != nil {
		return none, Who{}, nil, err
	}
	running, err := s.free(ctx, bot, who.ID)
	return cur, who, running, err
}

// free refuses a bot the member pool or another platform bot holds.
func (s *Service) free(ctx context.Context, bot string, id int64) ([]store.Running, error) {
	pool, err := s.c.Pool(ctx)
	if err != nil {
		s.c.Log.Warn("member pool not listed", "err", err)
		return nil, ErrPoolDown
	}
	if slices.ContainsFunc(pool, func(b memberv1.PoolBot) bool { return b.ID == id }) {
		return nil, ErrInPool
	}
	others, err := s.c.Store.All(ctx)
	if err != nil {
		return nil, err
	}
	running, err := s.c.Store.Running(ctx)
	if err != nil {
		return nil, err
	}
	if takenBy(id, bot, others, running) {
		return nil, ErrPlatformBot
	}
	return running, nil
}

// Save checks token, seals it and makes it the bot's. revision is what the
// operator saw; confirm is needed when it is another bot.
func (s *Service) Save(ctx context.Context, actor int64, bot, token, confirm string, revision int64) error {
	_, who, running, err := s.acceptable(ctx, bot, token)
	if err != nil {
		return err
	}
	sealed, err := s.c.Box.Seal(token, pbotv1.TokenAAD(bot))
	if err != nil {
		return err
	}
	return s.apply(ctx, actor, bot, "save", revision, confirm, running, func(store.Token) (target, error) {
		return target{who, sealed}, nil
	})
}

// Back returns to the token that was current before the last change.
func (s *Service) Back(ctx context.Context, actor int64, bot, confirm string, revision int64) error {
	cur, err := s.c.Store.Token(ctx, bot)
	if err != nil {
		return err
	}
	if !cur.HasPrev {
		return ErrNoPrevious
	}
	to, running, err := s.previous(ctx, cur)
	if err != nil {
		return err
	}
	return s.apply(ctx, actor, bot, "back", revision, confirm, running, func(store.Token) (target, error) { return to, nil })
}

// previous is the target of Back, checked again: a revoked token is not
// returned to. The environment's token is not held here and cannot be.
func (s *Service) previous(ctx context.Context, cur store.Token) (target, []store.Running, error) {
	to := target{Who: Who{cur.PrevBotID, cur.PrevName}, sealed: cur.PrevSealed}
	if cur.PrevSealed != nil {
		token, err := s.c.Box.Open(cur.PrevSealed, pbotv1.TokenAAD(cur.Bot))
		if err != nil {
			return to, nil, ErrNoKey
		}
		if to.Who, err = s.check(ctx, token); err != nil {
			return to, nil, err
		}
	}
	running, err := s.free(ctx, cur.Bot, to.ID)
	if err == nil && cur.PrevSealed == nil && noEnv(cur.Bot, running) {
		err = ErrNoEnv // going back would leave the bot with no token at all
	}
	return to, running, err
}

// apply writes the change with the rows locked, so two operators cannot both
// win and one bot cannot take two places.
func (s *Service) apply(ctx context.Context, actor int64, bot, action string, revision int64, confirm string,
	running []store.Running, choose func(store.Token) (target, error)) error {
	return s.c.Store.Change(ctx, bot, actor, action, func(cur store.Token, others []store.Token) (store.Token, error) {
		if cur.Revision != revision {
			return cur, ErrChanged
		}
		to, err := choose(cur)
		if err != nil {
			return cur, err
		}
		if to.ID != 0 && takenBy(to.ID, bot, others, running) {
			return cur, ErrPlatformBot
		}
		was := current(cur, running)
		if (to.ID == 0 || was.ID != to.ID) && !confirmed(confirm, to.Username) {
			return cur, ErrConfirm
		}
		return store.Token{
			Bot: bot, Revision: cur.Revision + 1, Sealed: to.sealed, BotID: to.ID, Username: to.Username,
			SavedAt: s.c.Now(), SavedBy: actor,
			HasPrev: true, PrevSealed: cur.Sealed, PrevBotID: was.ID, PrevName: was.Username,
		}, nil
	})
}
