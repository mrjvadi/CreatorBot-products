package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/tgfiles"
)

// «تعویض ربات», the product's half: before the owner moves this bot to another
// Telegram token, the panel asks what would happen to this instance's files.
//
//	POST /api/botswap/preflight   OWNER only   {token} -> the answer below
//
// The candidate token is a secret that is NOT this bot's: it is used for three
// Bot API calls (getMe, getChat/getChatMember per channel) and kept nowhere. It
// is never stored, logged or echoed; every error here is a fixed word. Nothing
// is changed by this route.
//
// A file keeps working after the switch when the new bot can copy it from the
// storage channel (the storage channel is on, the file has a copy in it, and
// the new bot is an admin there that may post) — or when the new token is
// the same bot (a revoked-and-reissued token: its file_ids still work).
// Everything else is lost, and the answer says how many, before anyone confirms.

// ExtBotProbe is the Options.Ext key of the CandidateBot. Without it the route
// does not exist.
const ExtBotProbe = "botswap.probe"

// CandidateBot is what the host gives the route to look at a bot it does not
// run: the same Bot API client the product uses, built from the candidate
// token.
type CandidateBot interface {
	// Me is getMe. A token Telegram refuses is a *tg.APIError (401/404).
	Me(ctx context.Context, token string) (tgfiles.Me, error)
	// Rights is what getChat+getChatMember say about the candidate in a chat.
	Rights(ctx context.Context, token string, chat int64) (tgfiles.Rights, error)
}

type botswapStore interface {
	StorageChat(ctx context.Context) (int64, error)
	StorageStats(ctx context.Context, fingerprint string, chat int64) (store.StorageStats, error)
	ActiveLocks(ctx context.Context) ([]forcejoin.Lock, error)
}

var botTokenShape = regexp.MustCompile(`^[0-9]{5,}:[A-Za-z0-9_-]{30,}$`)

type preflightChannel struct {
	Chat   int64  `json:"chat"`
	Title  string `json:"title,omitempty"`
	OK     bool   `json:"ok"`
	Reason string `json:"reason,omitempty"` // tgfiles Reason* word
}

type preflightView struct {
	// Valid is false (with Reason "bad_token" or "unreachable") when nothing
	// else could be checked.
	Valid  bool   `json:"valid"`
	Reason string `json:"reason,omitempty"`

	Username        string `json:"username,omitempty"`
	CurrentUsername string `json:"current_username"`
	// SameBot is true when the token belongs to the bot that runs now (a new
	// token for the same bot): nothing is lost then.
	SameBot bool `json:"same_bot"`

	Storage struct {
		On      bool   `json:"on"`
		Chat    int64  `json:"chat,omitempty"`
		Title   string `json:"title,omitempty"`
		BotOK   bool   `json:"bot_ok"`
		Reason  string `json:"reason,omitempty"`
		Missing int    `json:"missing_copy"`
	} `json:"storage"`

	Files struct {
		Total int `json:"total"`
		// Kept is how many will still be sent after the switch; Lost how many
		// will not, with no way back but uploading them again.
		Kept int `json:"kept"`
		Lost int `json:"lost"`
		// WithCopy is how many files have a copy in the storage channel.
		WithCopy int `json:"with_copy"`
	} `json:"files"`

	// Locks are the force-join channels (not links) the new bot must be an
	// admin of, each with whether it already is.
	Locks []preflightChannel `json:"locks"`
}

// preflightLimiter bounds how fast tokens can be tried against this route: it
// would otherwise be a way to test stolen tokens with getMe.
type preflightLimiter struct {
	mu   sync.Mutex
	hits []time.Time
}

func (l *preflightLimiter) allow(now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cut := now.Add(-time.Minute)
	keep := l.hits[:0]
	for _, t := range l.hits {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	l.hits = keep
	if len(l.hits) >= 6 {
		return false
	}
	l.hits = append(l.hits, now)
	return true
}

func init() { registrars = append(registrars, registerBotswap) }

func registerBotswap(h *Handler, mux *http.ServeMux) {
	bs, ok := storeAs[botswapStore](h)
	probe, okp := ext[CandidateBot](h, ExtBotProbe)
	if !ok || !okp {
		return
	}
	lim := &preflightLimiter{}
	mux.HandleFunc("POST /api/botswap/preflight", func(w http.ResponseWriter, r *http.Request) {
		h.botswapPreflight(w, r, bs, probe, lim)
	})
}

func (h *Handler) botswapPreflight(w http.ResponseWriter, r *http.Request, bs botswapStore, probe CandidateBot, lim *preflightLimiter) {
	// Owner only: replacing the bot is the renter's decision, not a permission
	// an admin can be granted.
	if !adminOf(r).IsOwner {
		fail(w, http.StatusForbidden, "only the owner of the bot may do this")
		return
	}
	var in struct {
		Token string `json:"token"`
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4<<10))
	if err != nil || json.Unmarshal(raw, &in) != nil {
		fail(w, http.StatusBadRequest, "bad request body")
		return
	}
	token := strings.TrimSpace(in.Token)
	if !lim.allow(h.now()) {
		fail(w, http.StatusTooManyRequests, "too many checks; wait a minute")
		return
	}

	var v preflightView
	v.Locks = []preflightChannel{}
	v.CurrentUsername = h.username
	if !botTokenShape.MatchString(token) {
		v.Reason = "bad_token"
		reply(w, http.StatusOK, v)
		return
	}
	me, err := probe.Me(r.Context(), token)
	if err != nil {
		var ae *tg.APIError
		if errors.As(err, &ae) && (ae.Code == 401 || ae.Code == 404) {
			v.Reason = "bad_token"
		} else {
			v.Reason = "unreachable"
		}
		reply(w, http.StatusOK, v)
		return
	}
	v.Valid, v.Username = true, me.Username
	v.SameBot = strings.EqualFold(me.Username, h.username)

	chat, err := bs.StorageChat(r.Context())
	if err != nil {
		h.log.Error("botswap storage chat", "err", err)
		fail(w, http.StatusInternalServerError, "could not read")
		return
	}
	st, err := bs.StorageStats(r.Context(), h.fp, chat)
	if err != nil {
		h.log.Error("botswap storage stats", "err", err)
		fail(w, http.StatusInternalServerError, "could not read")
		return
	}
	v.Files.Total, v.Files.WithCopy = st.Items, st.WithCopy
	v.Storage.On, v.Storage.Chat, v.Storage.Missing = chat != 0, chat, st.MissingCopy

	usable := 0
	if chat != 0 {
		rights, rerr := probe.Rights(r.Context(), token, chat)
		switch {
		case rerr != nil:
			v.Storage.Reason = "unreachable"
		default:
			v.Storage.Title, v.Storage.BotOK, v.Storage.Reason = rights.Title, rights.OK(), rights.Reason
			if rights.OK() {
				usable = st.WithCopy - st.OtherChat // only copies in the configured channel are used
			}
		}
	}
	switch {
	case v.SameBot:
		v.Files.Kept = st.Items // the same bot: its file_ids still work
	default:
		v.Files.Kept = usable
	}
	v.Files.Lost = st.Items - v.Files.Kept

	if locks, err := bs.ActiveLocks(r.Context()); err == nil {
		for _, l := range locks {
			if l.Kind != forcejoin.KindChat || l.ChatID == 0 {
				continue
			}
			c := preflightChannel{Chat: l.ChatID, Title: l.Title}
			if v.SameBot {
				c.OK = true
			} else if rights, rerr := probe.Rights(r.Context(), token, l.ChatID); rerr != nil {
				c.Reason = "unreachable"
			} else {
				c.OK, c.Reason = rights.OK(), rights.Reason
				if c.Title == "" {
					c.Title = rights.Title
				}
			}
			v.Locks = append(v.Locks, c)
		}
	}
	reply(w, http.StatusOK, v)
}
