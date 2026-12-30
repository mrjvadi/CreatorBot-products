package tokens

import (
	"errors"
	"net/http"
	"slices"

	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"

	"github.com/mrjvadi/products/kit/panelapi"
)

type body struct {
	Token    string `json:"token"`
	Confirm  string `json:"confirm"`
	Revision int64  `json:"revision"`
}

// Handler is the page's API. The caller lets only platform admins in and says
// who is asking.
func (s *Service) Handler(actor func(*http.Request) int64) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /api/bots", func(w http.ResponseWriter, r *http.Request) {
		v, err := s.View(r.Context())
		s.reply(w, v, err)
	})
	m.HandleFunc("POST /api/bots/{bot}/check", s.write(func(r *http.Request, bot string, b body) (any, error) {
		return s.Check(r.Context(), bot, b.Token)
	}))
	m.HandleFunc("POST /api/bots/{bot}", s.write(func(r *http.Request, bot string, b body) (any, error) {
		return s.after(r, s.Save(r.Context(), actor(r), bot, b.Token, b.Confirm, b.Revision))
	}))
	m.HandleFunc("POST /api/bots/{bot}/back", s.write(func(r *http.Request, bot string, b body) (any, error) {
		return s.after(r, s.Back(r.Context(), actor(r), bot, b.Confirm, b.Revision))
	}))
	return m
}

// after answers a change with the page as it is now.
func (s *Service) after(r *http.Request, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return s.View(r.Context())
}

func (s *Service) write(fn func(*http.Request, string, body) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		bot := r.PathValue("bot")
		if !slices.Contains(pbotv1.TokenBots(), bot) {
			panelapi.Fail(w, http.StatusNotFound, "no such platform bot")
			return
		}
		var b body
		if !panelapi.Decode(w, r, &b) {
			return
		}
		v, err := fn(r, bot, b)
		s.reply(w, v, err)
	}
}

func (s *Service) reply(w http.ResponseWriter, v any, err error) {
	var no *Refusal
	switch {
	case err == nil:
		panelapi.Reply(w, http.StatusOK, v)
	case errors.As(err, &no):
		panelapi.Reply(w, no.Status, map[string]string{"error": no.Reason, "reason": no.Reason})
	default:
		s.c.Log.Warn("token page", "err", err) // no error here carries a token
		panelapi.Fail(w, http.StatusInternalServerError, "internal")
	}
}
