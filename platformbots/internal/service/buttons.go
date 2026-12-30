package service

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"unicode/utf8"

	pbotv1 "github.com/mrjvadi/platform-contracts/pbot/v1"

	"github.com/mrjvadi/products/kit/botbuttons"
	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/panelapi"
)

// maxDeclaration is more than any bot's screens; the database holds the same
// limit.
const maxDeclaration = 256 << 10

// buttons is the operator's editor of one bot's keyboards: products/kit/bottext
// over what the bot declared.
type buttons struct {
	texts *bottext.PGStore

	mu   sync.Mutex
	kept string // the declaration as stored, "" when not yet read
	// book and routes are of the declaration built.
	built  string
	routes *http.ServeMux
}

// declare keeps what a bot says it has. A declaration the editor could not
// serve is refused, so the page keeps the last good one.
func (s *Service) declare(ctx context.Context, bot string, t tenant, raw []byte) {
	if len(raw) == 0 || len(raw) > maxDeclaration || !utf8.Valid(raw) {
		return
	}
	b := t.buttons
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.kept == string(raw) {
		return
	}
	set, err := botbuttons.Parse(raw)
	if err == nil {
		err = set.Registry().Check()
	}
	if err != nil {
		s.c.Log.Warn("a bot declared buttons that cannot be edited", "bot", bot, "err", err)
		b.kept = string(raw) // said once
		return
	}
	if err := t.store.Declare(ctx, string(raw)); err != nil {
		s.c.Log.Warn("keeping a bot's declaration", "bot", bot, "err", err)
		return
	}
	b.kept = string(raw)
}

// arrangement is what goes back to the bot; nil when nothing was ever changed.
func (b *buttons) arrangement(ctx context.Context) (*pbotv1.Arrangement, error) {
	snap, err := b.texts.Load(ctx)
	if err != nil || snap.Version == 0 {
		return nil, err
	}
	out := &pbotv1.Arrangement{Version: snap.Version, Overrides: make(map[string]pbotv1.ButtonOverride, len(snap.Overrides))}
	for k, o := range snap.Overrides {
		out.Overrides[k] = pbotv1.ButtonOverride{Value: o.Value, Hidden: o.Hidden}
	}
	return out, nil
}

// api is the editor's routes over the declaration in force, nil before a bot
// has declared one.
func (s *Service) api(ctx context.Context, t tenant) (*http.ServeMux, error) {
	raw, err := t.store.Declaration(ctx)
	if err != nil || raw == "" {
		return nil, err
	}
	b := t.buttons
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.built == raw {
		return b.routes, nil
	}
	set, err := botbuttons.Parse([]byte(raw))
	if err != nil {
		return nil, err
	}
	book, err := bottext.New(set.Registry(), b.texts, bottext.Options{Log: slog.Default(),
		Shown:      shown(set, t.features),
		OwnButtons: func(ctx context.Context) bool { return t.features.Snapshot(ctx).On(pbotv1.KeyOwnButtons) }})
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	err = book.Routes(mux, bottext.Access{
		Can:   func(r *http.Request) bool { return operator(r) != 0 },
		Actor: operator,
		Audit: func(ctx context.Context, _ int64, entries []bottext.AuditEntry) {
			for _, e := range entries {
				s.audit(ctx, t, "buttons.change", e.Key)
			}
		},
	})
	if err != nil {
		return nil, err
	}
	b.built, b.routes = raw, mux
	return mux, nil
}

// shown says whether the bot sends a button now, so the editor dims one a
// switch closes.
func shown(set botbuttons.Set, f *features.Service) func(context.Context, string) bool {
	closed := map[string]string{}
	for _, sc := range set.Screens {
		for _, row := range sc.Rows {
			for _, b := range row {
				if b.Switch != "" {
					closed[b.Key] = b.Switch
				}
			}
		}
	}
	return func(ctx context.Context, button string) bool {
		key, ok := closed[button]
		return !ok || f.Snapshot(ctx).On(key)
	}
}

// buttonRoutes serves /api/texts, the shape products/webkit's editor reads.
func (s *Service) buttonRoutes(m *http.ServeMux, bot string, t tenant) {
	h := func(w http.ResponseWriter, r *http.Request) {
		mux, err := s.api(r.Context(), t)
		if err != nil {
			s.fail(w, bot, "buttons", err)
			return
		}
		if mux == nil {
			panelapi.Fail(w, http.StatusServiceUnavailable, "not_declared")
			return
		}
		mux.ServeHTTP(w, r)
	}
	// Named methods: a bare path would clash with the page's "GET /".
	for _, method := range []string{"GET", "PUT", "DELETE", "POST"} {
		m.HandleFunc(method+" /api/texts", h)
		m.HandleFunc(method+" /api/texts/", h)
	}
}
