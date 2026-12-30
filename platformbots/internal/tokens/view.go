package tokens

import (
	"context"
	"slices"
	"time"

	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"

	"github.com/mrjvadi/platformbots/internal/store"
)

// ServiceView is one service that uses a bot's token.
type ServiceView struct {
	Name     string     `json:"name"`
	Username string     `json:"username"`
	Running  bool       `json:"running"` // it asked within the last minute
	Applied  bool       `json:"applied"` // it runs what is saved
	Problem  string     `json:"problem"`
	SeenAt   *time.Time `json:"seen_at"`
}

// PreviousView is what one tap goes back to.
type PreviousView struct {
	Username string `json:"username"`
	Env      bool   `json:"env"`
	SameBot  bool   `json:"same_bot"`
}

// BotView is one platform bot on the page. It holds no token.
type BotView struct {
	Bot      string        `json:"bot"`
	Saved    bool          `json:"saved"`
	BotID    int64         `json:"bot_id"`
	Username string        `json:"username"`
	SavedAt  *time.Time    `json:"saved_at"`
	SavedBy  int64         `json:"saved_by"`
	Revision int64         `json:"revision"`
	Previous *PreviousView `json:"previous"`
	Services []ServiceView `json:"services"`
}

// PageView is the whole page.
type PageView struct {
	Ready bool      `json:"ready"` // false: no key, nothing can be saved
	Bots  []BotView `json:"bots"`
}

// View is every bot as it is.
func (s *Service) View(ctx context.Context) (PageView, error) {
	rows, running, err := s.state(ctx)
	if err != nil {
		return PageView{}, err
	}
	out := PageView{Ready: s.c.Box.Available(), Bots: []BotView{}}
	for _, row := range rows {
		out.Bots = append(out.Bots, s.botView(row, running))
	}
	return out, nil
}

// Names is each bot's @username as the services are meant to run it.
func (s *Service) Names(ctx context.Context) (pbotv1.NamesReply, error) {
	rows, running, err := s.state(ctx)
	if err != nil {
		return pbotv1.NamesReply{}, err
	}
	out := pbotv1.NamesReply{Names: map[string]string{}}
	for _, row := range rows {
		if name := current(row, running).Username; name != "" {
			out.Names[row.Bot] = name
		}
	}
	return out, nil
}

// state is one row for every bot and what the services last said.
func (s *Service) state(ctx context.Context) ([]store.Token, []store.Running, error) {
	saved, err := s.c.Store.All(ctx)
	if err != nil {
		return nil, nil, err
	}
	running, err := s.c.Store.Running(ctx)
	if err != nil {
		return nil, nil, err
	}
	var rows []store.Token
	for _, bot := range pbotv1.TokenBots() {
		row := store.Token{Bot: bot}
		if i := slices.IndexFunc(saved, func(r store.Token) bool { return r.Bot == bot }); i >= 0 {
			row = saved[i]
		}
		rows = append(rows, row)
	}
	return rows, running, nil
}

func (s *Service) botView(row store.Token, running []store.Running) BotView {
	now := current(row, running)
	v := BotView{Bot: row.Bot, Saved: row.Sealed != nil, BotID: now.ID, Username: now.Username,
		SavedBy: row.SavedBy, Revision: row.Revision, Services: []ServiceView{}}
	if !row.SavedAt.IsZero() && row.SavedAt.Year() > 1 {
		at := row.SavedAt
		v.SavedAt = &at
	}
	if row.HasPrev {
		v.Previous = &PreviousView{Username: row.PrevName, Env: row.PrevSealed == nil,
			SameBot: row.PrevBotID != 0 && row.PrevBotID == now.ID}
	}
	for _, name := range pbotv1.TokenServices(row.Bot) {
		v.Services = append(v.Services, s.serviceView(row, name, running))
	}
	return v
}

func (s *Service) serviceView(row store.Token, name string, running []store.Running) ServiceView {
	v := ServiceView{Name: name}
	i := slices.IndexFunc(running, func(r store.Running) bool { return r.Bot == row.Bot && r.Service == name })
	if i < 0 {
		return v
	}
	r := running[i]
	at := r.SeenAt
	v.Username, v.Problem, v.SeenAt = r.Username, r.Problem, &at
	v.Running = s.c.Now().Sub(r.SeenAt) < fresh
	v.Applied = v.Running && r.Problem == "" && r.Revision == row.Revision && r.Saved == (row.Sealed != nil)
	return v
}
