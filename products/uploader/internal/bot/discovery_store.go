package bot

import (
	"context"
	"sync"
	"time"

	"github.com/mrjvadi/products/uploader/internal/bulk"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// Lane D: what the bot needs of the store beyond the core interface. A fake
// store without it just has none of these features (the bot degrades).
type discStore interface {
	SettingsByKeys(ctx context.Context, keys []string) (map[string]string, error)
	SetSettings(ctx context.Context, kv map[string]string) error
	DeleteSettings(ctx context.Context, keys []string) error
	Received(ctx context.Context, codeID code.ID, telegramID int64) (bool, error)
	DeliveryCount(ctx context.Context, codeID code.ID) (int, error)
	VoteCountsFor(ctx context.Context, codeID code.ID) (store.VoteCounts, error)
	Vote(ctx context.Context, codeID code.ID, telegramID int64, value int) (int, store.VoteCounts, error)
	AddReport(ctx context.Context, c code.Code, reporter int64) (store.Report, bool, error)
	Reports(ctx context.Context, openOnly bool, limit int) ([]store.Report, error)
	Report(ctx context.Context, id int64) (store.Report, error)
	HandleReport(ctx context.Context, id, by int64, action string) (store.Report, error)
	ListUngated(ctx context.Context, kind store.ListKind, limit int) ([]store.Listed, error)
	SearchUngated(ctx context.Context, text string, limit int) ([]store.Listed, error)
	ResetUserDownloads(ctx context.Context, actor, telegramID int64, slug string) (int, error)
	CountedDeliveries(ctx context.Context) (int, error)
	CountCodes(ctx context.Context) (int, error)
	RunBulk(ctx context.Context, actor int64, a bulk.Action, arg int, typed string) (int, error)
	AuditLog(ctx context.Context, limit int, before int64) ([]store.Audit, error)
}

func (b *Bot) disc() (discStore, bool) { return storeAs[discStore](b) }

// settingsMap reads several settings at once (one query when the store can).
func (b *Bot) settingsMap(ctx context.Context, keys []string) map[string]string {
	if d, ok := b.disc(); ok {
		if m, err := d.SettingsByKeys(ctx, keys); err == nil {
			return m
		}
	}
	out := map[string]string{}
	for _, k := range keys {
		if v, err := b.store.Setting(ctx, k); err == nil && v != "" {
			out[k] = v
		}
	}
	return out
}

// value is a setting's effective value: the renter's override, else the default.
func (b *Bot) value(ctx context.Context, key string) string {
	if v, err := b.store.Setting(ctx, key); err == nil && v != "" {
		return v
	}
	return texts.Default(key)
}

// flag reads an on/off setting.
func (b *Bot) flag(ctx context.Context, key string) bool { return b.value(ctx, key) == "1" }

// ── throttle ───────────────────────────────────────────────────────────────

// Throttle lets one thing through per key per ttl. RedisState implements it
// (production); without it the bot keeps the marks in memory.
type Throttle interface {
	Allow(ctx context.Context, key string, ttl time.Duration) (bool, error)
}

// Allow is SET-NX-with-expiry on Redis: the first caller in the window gets
// true, everyone else false until the key expires.
func (s *RedisState) Allow(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	n, err := s.r.Incr(ctx, key, 1, ttl)
	return n == 1, err
}

type memThrottle struct {
	mu sync.Mutex
	m  map[string]time.Time
}

var memThrottles sync.Map // *Bot -> *memThrottle

func (b *Bot) throttle() Throttle {
	if t, ok := b.state.(Throttle); ok {
		return t
	}
	v, _ := memThrottles.LoadOrStore(b, &memThrottle{m: map[string]time.Time{}})
	return botThrottle{b: b, t: v.(*memThrottle)}
}

type botThrottle struct {
	b *Bot
	t *memThrottle
}

func (bt botThrottle) Allow(_ context.Context, key string, ttl time.Duration) (bool, error) {
	bt.t.mu.Lock()
	defer bt.t.mu.Unlock()
	now := bt.b.now()
	if until, ok := bt.t.m[key]; ok && now.Before(until) {
		return false, nil
	}
	bt.t.m[key] = now.Add(ttl)
	return true, nil
}
