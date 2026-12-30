package main

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	creatorv1 "github.com/mrjvadi/platform-contracts/creator/v1"
	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	walletv1 "github.com/mrjvadi/platform-contracts/wallet/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/memberbot/internal/poster"
	"github.com/mrjvadi/memberbot/internal/store"
)

const (
	serviceID    = "memberbot"
	askCreator   = 3 * time.Second
	startsAtOnce = 8 // private messages to helpers handled at the same time
)

// posterEnabled: helpers need the database and their own updates.
func posterEnabled(cfg config, db *store.Store) bool { return db != nil && cfg.PollUpdates }

// newPoster builds the posting service, nil when this process cannot serve it.
// Without the keys it still serves the operator's probe and switch, and tells
// products the feature is off.
func newPoster(rn *runner, db *store.Store, conn *natsx.Conn, cfg config, log *slog.Logger) *poster.Service {
	if !posterEnabled(cfg, db) {
		return nil
	}
	return poster.New(poster.Service{Store: db, Fleet: helpers{rn}, Log: log, Key: cfg.PlatformKey,
		Creator: owners{conn: conn, caller: creatorv1.Caller{ServiceID: serviceID, ServiceKey: cfg.ServiceKey}}})
}

// helpers are the pool's healthy poster bots.
type helpers struct{ r *runner }

func (h helpers) Posters() []poster.Bot {
	var out []poster.Bot
	for _, b := range h.r.pool.Bots() {
		if !b.Poster() || !b.Healthy() {
			continue
		}
		if client, _ := h.r.entry(b); client != nil {
			out = append(out, poster.Bot{ID: b.ID(), Username: b.Username(), TG: client})
		}
	}
	return out
}

// owners asks creator whose an instance is.
type owners struct {
	conn   *natsx.Conn
	caller creatorv1.Caller
}

// Owner is 0 for an instance creator does not know.
func (o owners) Owner(ctx context.Context, instance string) (int64, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, askCreator)
	defer cancel()
	res, err := natsx.Request[creatorv1.InstanceRequest, creatorv1.Instance](ctx, o.conn, creatorv1.SubjInstance,
		creatorv1.InstanceRequest{Caller: o.caller, Instance: instance})
	if errorsv1.CodeOf(err) == errorsv1.CodeNotFound {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	id, ok := strings.CutPrefix(res.User, walletv1.PartyUser+":")
	if !ok {
		return 0, false, nil
	}
	owner, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return 0, false, nil //nolint:nilerr // not a person: nobody owns it
	}
	return owner, res.Desired == "running", nil
}

// helperUpdates feeds one poster bot's updates to the service without holding
// up the poller on Telegram.
type helperUpdates struct {
	ctx   context.Context
	s     *poster.Service
	id    int64
	tg    *tg.Client
	name  func() string
	slots chan struct{}
}

func (h *helperUpdates) message(m tg.Message) {
	if m.Chat.Type != "private" || !strings.HasPrefix(m.Text, "/start") {
		return
	}
	select {
	case h.slots <- struct{}{}:
	case <-h.ctx.Done():
		return
	}
	go func() {
		defer func() { <-h.slots }()
		h.s.OnStart(h.ctx, poster.Bot{ID: h.id, Username: h.name(), TG: h.tg}, m)
	}()
}

func posterRoutes(s *poster.Service, log *slog.Logger) map[string]natsx.Handler {
	return map[string]natsx.Handler{
		posterv1.SubjEnroll:   typed(log, "poster.enroll", s.Enroll),
		posterv1.SubjStatus:   typed(log, "poster.status", s.Status),
		posterv1.SubjSuggest:  typed(log, "poster.suggest", s.Suggest),
		posterv1.SubjChats:    typed(log, "poster.chats", s.Chats),
		posterv1.SubjStanding: typed(log, "poster.standing", s.Standing),
		posterv1.SubjMedia:    typed(log, "poster.media", s.Media),
		posterv1.SubjPost:     typed(log, "poster.post", s.Post),
		posterv1.SubjEdit:     typed(log, "poster.edit", s.Edit),
		posterv1.SubjDelete:   typed(log, "poster.delete", s.Delete),
		posterv1.SubjPin:      typed(log, "poster.pin", s.Pin),
		posterv1.SubjSend:     typed(log, "poster.send", s.Send),
	}
}
