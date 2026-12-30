package tokens_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"
	"github.com/mrjvadi/products/kit/pgstore/testdb"
	"github.com/mrjvadi/products/kit/secretbox"

	"github.com/mrjvadi/platformbots/internal/store"
	"github.com/mrjvadi/platformbots/internal/tokens"
	"github.com/mrjvadi/platformbots/migrations"
)

// Ids above 2^31 on purpose.
const (
	walletID, newWalletID, creatorID, poolID = 8_000_000_001, 8_000_000_002, 8_000_000_003, 8_000_000_004
	admin, other                             = 9_000_000_001, 9_000_000_002
)

func tok(id int64, secret string) string {
	return strings.Join([]string{itoa(id), secret + strings.Repeat("x", 35-len(secret))}, ":")
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

// telegram is a fake Bot API.
type telegram struct {
	mu      sync.Mutex
	bots    map[string]tokens.Who // live tokens
	webhook map[int64]string
	down    bool
}

func (f *telegram) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := strings.TrimPrefix(r.URL.Path, "/bot")
	token, method, _ := strings.Cut(path, "/")
	who, ok := f.bots[token]
	switch {
	case f.down:
		w.WriteHeader(http.StatusBadGateway)
	case !ok:
		_, _ = io.WriteString(w, `{"ok":false,"error_code":401,"description":"Unauthorized"}`)
	case method == "getMe":
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{"id": who.ID, "username": who.Username, "is_bot": true}})
	default:
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{"url": f.webhook[who.ID]}})
	}
}

type rig struct {
	t        *testing.T
	s        *tokens.Service
	store    *store.Tokens
	tg       *telegram
	box      *secretbox.Box
	poolDown bool
	db       testdb.DB
}

func setup(t *testing.T) *rig {
	t.Helper()
	db := testdb.New(t, testdb.Spec{Product: "platformbots", EnvOwner: "PLATFORMBOTS_TEST_OWNER_DSN", AppRole: "platformbots_app", FS: migrations.FS})
	st, err := store.OpenTokens(context.Background(), db.AppDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	box, err := secretbox.New(strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{t: t, store: st, box: box, db: db, tg: &telegram{bots: map[string]tokens.Who{
		tok(walletID, "one"):    {ID: walletID, Username: "wallet_bot"},
		tok(walletID, "two"):    {ID: walletID, Username: "wallet_bot"},
		tok(newWalletID, "new"): {ID: newWalletID, Username: "fresh_bot"},
		tok(creatorID, "c"):     {ID: creatorID, Username: "creator_bot"},
		tok(poolID, "p"):        {ID: poolID, Username: "pool_bot"},
	}, webhook: map[int64]string{}}}
	srv := httptest.NewServer(r.tg)
	t.Cleanup(srv.Close)
	r.s = tokens.New(tokens.Config{Store: st, Box: box, Telegram: tokens.API{Base: srv.URL}, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Pool: func(context.Context) ([]memberv1.PoolBot, error) {
			if r.poolDown {
				return nil, errors.New("nobody is serving")
			}
			return []memberv1.PoolBot{{ID: poolID, Username: "pool_bot"}}, nil
		}})
	return r
}

// runs is what bot's front end reports while it runs the environment's token.
func (r *rig) runs(bot string, id int64, username string) {
	r.t.Helper()
	if _, err := r.s.Ask(context.Background(), bot, pbotv1.TokenRequest{Service: pbotv1.TokenServices(bot)[0], BotID: id, Username: username}); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) view(bot string) tokens.BotView {
	r.t.Helper()
	v, err := r.s.View(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	for _, b := range v.Bots {
		if b.Bot == bot {
			return b
		}
	}
	r.t.Fatal("no such bot")
	return tokens.BotView{}
}

func (r *rig) save(bot, token, confirm string) error {
	return r.s.Save(context.Background(), admin, bot, token, confirm, r.view(bot).Revision)
}

// handedOut opens what a service of bot would get. It asks as the last service
// of the bot, so the front end's report stays as runs left it.
func (r *rig) handedOut(bot string) string {
	r.t.Helper()
	services := pbotv1.TokenServices(bot)
	reply, err := r.s.Ask(context.Background(), bot, pbotv1.TokenRequest{Service: services[len(services)-1]})
	if err != nil {
		r.t.Fatal(err)
	}
	if len(reply.Sealed) == 0 {
		return ""
	}
	token, err := r.box.Open(reply.Sealed, pbotv1.TokenAAD(bot))
	if err != nil {
		r.t.Fatal(err)
	}
	return token
}
