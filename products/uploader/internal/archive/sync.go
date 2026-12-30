// Package archive keeps the bot's copy of the platform's shared archive
// catalog current.
//
// The catalog is a signed list of references (group chat id, message ids); the
// bot builds folders and codes whose items are references and delivers them
// with copyMessage. Nothing is downloaded or re-posted.
package archive

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"sync"
	"time"

	archivev1 "github.com/mrjvadi/platform-contracts/archive/v1"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Settings the sync keeps. None travels in a backup (see internal/backup).
const (
	SettingCursor = "archive.sync.cursor"
	SettingLast   = "archive.sync.last"
	SettingError  = "archive.sync.error"
	SettingItems  = "archive.sync.items"
)

// Interval is how often an enabled bot pulls the catalog.
const Interval = 10 * time.Minute

// maxPages bounds one run, so a runaway catalog cannot hold the loop forever.
const maxPages = 50

// pageSize is what one request asks for.
const pageSize = archivev1.MaxPage

// ErrUnverified is a catalog answer that did not verify; it is ignored.
var ErrUnverified = errors.New("archive: the catalog answer is not signed by the platform")

// Source returns one verified page of the catalog after a cursor. A page that
// fails verification must come back as an error wrapping ErrUnverified.
type Source interface {
	Catalog(ctx context.Context, since int64, limit int) (archivev1.Page, error)
}

// Store is what the sync reads and writes.
type Store interface {
	FolderStore
	Setting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
	CodeBySlug(ctx context.Context, slug code.Slug) (code.Code, error)
	SaveCode(ctx context.Context, c code.Code) error
}

// Notifier tells the owner something happened.
type Notifier interface {
	Notify(ctx context.Context, text string) error
}

// Config wires a Syncer.
type Config struct {
	Source   Source
	Store    Store
	Notifier Notifier
	// Group is the archive group this bot copies from; entries naming any
	// other chat are refused.
	Group int64
	Owner int64
	// Defaults applies the owner's delivery defaults to a new code; may be nil.
	Defaults func(context.Context, code.Code) code.Code
	// InGroup asks Telegram whether the bot is a member of Group; may be nil.
	InGroup func(context.Context) (bool, error)
	Now     func() time.Time
	Log     *slog.Logger
}

// Syncer pulls the catalog.
type Syncer struct {
	cfg  Config
	mu   sync.Mutex
	kick chan struct{}
}

// New builds a Syncer.
func New(cfg Config) *Syncer {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Syncer{cfg: cfg, kick: make(chan struct{}, 1)}
}

// Trigger asks the running loop to sync now (the owner just enabled the archive).
func (s *Syncer) Trigger() {
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

// Enabled reports whether the owner has the archive switched on.
func (s *Syncer) Enabled(ctx context.Context) bool {
	v, err := s.cfg.Store.Setting(ctx, code.SharedArchiveSetting)
	return err == nil && v == "1"
}

// Run syncs at start, every Interval and on Trigger, until ctx ends.
func (s *Syncer) Run(ctx context.Context) {
	tick := time.NewTicker(Interval)
	defer tick.Stop()
	for {
		if s.Enabled(ctx) {
			if _, err := s.Sync(ctx); err != nil {
				s.cfg.Log.Warn("shared archive sync", "err", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-s.kick:
		}
	}
}

// Result is what one run did.
type Result struct {
	Added, Updated, Hidden, Skipped int
}

// Sync pulls every page after the stored cursor and applies it. The cursor
// moves only after a page is applied, so an interrupted run repeats safely.
// The owner is told once at the end, not per file.
func (s *Syncer) Sync(ctx context.Context) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var res Result
	cursor, err := s.cursor(ctx)
	if err != nil {
		return res, err
	}
	tree := newFolderTree(s.cfg.Store)
	err = s.pull(ctx, cursor, tree, &res)
	s.record(ctx, err, res)
	if err != nil {
		return res, err
	}
	if res.Added > 0 {
		s.notify(ctx, fmt.Sprintf("%d فایل تازه از آرشیو مشترک اضافه شد.", res.Added))
	}
	return res, nil
}

func (s *Syncer) pull(ctx context.Context, cursor int64, tree *folderTree, res *Result) error {
	for range maxPages {
		page, err := s.cfg.Source.Catalog(ctx, cursor, pageSize)
		if err != nil {
			if errors.Is(err, ErrUnverified) {
				s.cfg.Log.Error("shared archive: catalog answer refused", "err", err)
			}
			return fmt.Errorf("archive: catalog: %w", err)
		}
		for _, it := range page.Items {
			if err := s.apply(ctx, tree, it, res); err != nil {
				return err
			}
		}
		if err := s.cfg.Store.SetSetting(ctx, SettingCursor, strconv.FormatInt(page.Next, 10)); err != nil {
			return fmt.Errorf("archive: save cursor: %w", err)
		}
		cursor = page.Next
		if !page.More {
			return nil
		}
	}
	return nil
}

func (s *Syncer) cursor(ctx context.Context) (int64, error) {
	v, err := s.cfg.Store.Setting(ctx, SettingCursor)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return 0, fmt.Errorf("archive: read cursor: %w", err)
	}
	n, _ := strconv.ParseInt(v, 10, 64)
	return max(n, 0), nil
}

// record stores what the panel shows: when, how many, and the last error in
// plain words (empty after a good run).
func (s *Syncer) record(ctx context.Context, err error, res Result) {
	msg := ""
	if err != nil {
		msg = reason(err)
	} else {
		total, _ := strconv.Atoi(s.read(ctx, SettingItems))
		_ = s.cfg.Store.SetSetting(ctx, SettingItems, strconv.Itoa(total+res.Added))
		_ = s.cfg.Store.SetSetting(ctx, SettingLast, s.cfg.Now().UTC().Format(time.RFC3339))
	}
	if serr := s.cfg.Store.SetSetting(ctx, SettingError, msg); serr != nil {
		s.cfg.Log.Warn("shared archive: save status", "err", serr)
	}
}

func (s *Syncer) read(ctx context.Context, key string) string {
	v, _ := s.cfg.Store.Setting(ctx, key)
	return v
}

func (s *Syncer) notify(ctx context.Context, text string) {
	if s.cfg.Notifier == nil {
		return
	}
	if err := s.cfg.Notifier.Notify(ctx, text); err != nil {
		s.cfg.Log.Warn("shared archive owner notice", "err", err)
	}
}

// reason is the sentence the panel shows for a failed run.
func reason(err error) string {
	if errors.Is(err, ErrUnverified) {
		return "پاسخ آرشیو امضای معتبر نداشت و نادیده گرفته شد."
	}
	return "ارتباط با آرشیو مشترک برقرار نشد؛ دفعهٔ بعد دوباره تلاش می‌شود."
}
