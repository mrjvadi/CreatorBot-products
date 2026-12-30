package service

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"
	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/panelapi"

	"github.com/mrjvadi/platformbots/internal/store"
)

var errRefused = errors.New("platformbots: refused")

// PanelInstance is the instance name the hub signs for a bot's page. No
// customer instance can carry it.
func PanelInstance(bot string) string { return "platform-" + bot }

// TokensPage is the path and, with PanelInstance, the audience of the page of
// the bots' tokens.
const TokensPage = "tokens"

const (
	pageSize   = 50
	maxHistory = 1000
)

type operatorKey struct{}

// Handler serves /b/<bot>/... to operators the hub vouches for: the page's
// files and its API. The hub checks PLATFORM_ADMINS too.
func (s *Service) Handler(web fs.FS) http.Handler {
	root := http.NewServeMux()
	for bot := range s.tenants {
		prefix := "/b/" + bot
		root.Handle(prefix+"/", http.StripPrefix(prefix, s.operators(bot, s.pages(bot, web))))
	}
	// The tokens span the bots, so their page has an instance of its own.
	if s.c.Tokens != nil {
		root.Handle("/"+TokensPage+"/", http.StripPrefix("/"+TokensPage, s.operators(TokensPage, s.c.Tokens.Handler(operator))))
	}
	return root
}

func (s *Service) operators(bot string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, err := panelv1.Verify(s.c.PlatformKey, r.Header.Get(panelv1.HeaderIdentity), PanelInstance(bot), s.c.Now())
		if err != nil {
			panelapi.Fail(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if !slices.Contains(s.c.Admins, id.TelegramID) {
			panelapi.Fail(w, http.StatusForbidden, "forbidden")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), operatorKey{}, id.TelegramID)))
	})
}

func actorOf(ctx context.Context) int64 {
	id, _ := ctx.Value(operatorKey{}).(int64)
	return id
}

func operator(r *http.Request) int64 { return actorOf(r.Context()) }

func (s *Service) pages(bot string, web fs.FS) http.Handler {
	t := s.tenants[bot]
	m := http.NewServeMux()
	m.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
		title := s.c.Words.Printer("fa").T("bot." + bot)
		panelapi.Reply(w, http.StatusOK, map[string]any{"telegram_id": operator(r), "owner": true, "instance": title, "bot_username": "", "perms": map[string]bool{}, "bot": bot})
	})
	m.HandleFunc("GET /api/overview", s.overview(bot, t))
	m.HandleFunc("GET /api/users", s.users(bot, t))
	m.HandleFunc("POST /api/history", s.history(bot, t))
	s.joinRoutes(m, bot, t)
	s.broadcastRoutes(m, t)
	s.buttonRoutes(m, bot, t)
	features.Routes(m, features.HTTP{
		Service: t.features, Words: s.c.Words,
		Allow: func(r *http.Request) bool { return operator(r) != 0 },
		Audit: func(r *http.Request, key, value string) {
			s.audit(r.Context(), t, "feature.change", key+"="+strings.TrimSpace(value))
		},
	})
	files := http.FileServerFS(web)
	m.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
	return m
}

func (s *Service) fail(w http.ResponseWriter, bot, what string, err error) {
	s.c.Log.Warn(what, "bot", bot, "err", err)
	panelapi.Fail(w, http.StatusInternalServerError, "internal")
}

func (s *Service) overview(bot string, t tenant) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		counts, err := t.store.Counts(r.Context(), s.c.Now())
		if err != nil {
			s.fail(w, bot, "overview", err)
			return
		}
		set := t.features.Snapshot(r.Context())
		off := 0
		for _, key := range pbotv1.Keys(bot) {
			if pbotv1.Default(key) && !set.On(key) {
				off++
			}
		}
		panelapi.Reply(w, http.StatusOK, map[string]any{"bot": bot, "active": set.On(pbotv1.KeyActive), "switched_off": off, "counts": counts})
	}
}

func (s *Service) users(bot string, t tenant) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var id int64
		if v := q.Get("q"); v != "" {
			n, err := strconv.ParseInt(v, 10, 64)
			if err != nil || n <= 0 {
				panelapi.Fail(w, http.StatusBadRequest, "invalid")
				return
			}
			id = n
		}
		offset, _ := strconv.Atoi(q.Get("offset"))
		items, total, err := t.store.Users(r.Context(), q.Get("group") == "history", id, pageSize, min(max(offset, 0), 1_000_000))
		if err != nil {
			s.fail(w, bot, "users", err)
			return
		}
		panelapi.Reply(w, http.StatusOK, map[string]any{"items": items, "total": total})
	}
}

// history takes what the hub, which may read the platform's records as the
// operator, knows about people from before this service.
func (s *Service) history(bot string, t tenant) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Users []struct {
				ID    int64     `json:"id"`
				First time.Time `json:"first"`
				Last  time.Time `json:"last"`
			} `json:"users"`
		}
		if !panelapi.Decode(w, r, &body) {
			return
		}
		if len(body.Users) > maxHistory {
			panelapi.Fail(w, http.StatusBadRequest, "invalid")
			return
		}
		people := make([]store.Past, 0, len(body.Users))
		for _, u := range body.Users {
			if u.ID > 0 {
				people = append(people, store.Past{User: u.ID, First: u.First, Last: u.Last})
			}
		}
		added, err := t.store.ImportHistory(r.Context(), people)
		if err != nil {
			s.fail(w, bot, "history", err)
			return
		}
		if added > 0 {
			s.audit(r.Context(), t, "history.import", strconv.Itoa(added))
		}
		panelapi.Reply(w, http.StatusOK, map[string]any{"added": added})
	}
}

// audit records what the operator of ctx changed.
func (s *Service) audit(ctx context.Context, t tenant, action, detail string) {
	actor := actorOf(ctx)
	if err := t.store.Audit(ctx, actor, action, detail); err != nil {
		s.c.Log.Error("audit not written", "action", action, "detail", detail, "actor", actor, "err", err)
	}
}
