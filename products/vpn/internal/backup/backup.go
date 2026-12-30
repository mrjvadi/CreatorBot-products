// Package backup makes the encrypted copy of one shop's data and sends it to
// the owner on a schedule.
//
// The file is gzip-compressed JSON sealed with the owner's passphrase in the
// age format (`age -d -o shop.json.gz shop.json.gz.age`). What it holds is the
// store's allow-list: no panel address or credential, no subscription link or
// page token, no stock config, no API token and not the passphrase. There is
// no restore.
package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/mrjvadi/products/kit/sealfile"
	"github.com/mrjvadi/products/vpn/internal/lang"
)

// Format names the layout of the JSON inside the file.
const Format = "vpn-backup/1"

// maxFile bounds the finished file, and with it the memory a backup needs: it
// is held once, and once more while it is uploaded (Telegram itself would take
// 50 MB). Compressed rows are small, so this is a very large shop.
const maxFile = 16 << 20

// ErrTooBig: the backup would be larger than maxFile.
var ErrTooBig = errors.New("backup: too large")

// retryAfter is how long a failed automatic backup waits.
const retryAfter = 15 * time.Minute

// Failure classes recorded for the owner.
const (
	FailBuild = "build"
	FailSize  = "too_big"
	FailSend  = "send"
)

// ErrNoPassphrase: the owner has not set one.
var ErrNoPassphrase = errors.New("backup: no passphrase")

// Store is what a backup needs; *store.Store implements it.
type Store interface {
	Export(ctx context.Context, w io.Writer) error
	BackupPassphrase(ctx context.Context) (string, error)
	ClaimBackup(ctx context.Context, now time.Time, retry time.Duration) (bool, error)
	FinishBackup(ctx context.Context, now time.Time, failure string) error
}

// Sender uploads a file to a chat.
type Sender interface {
	SendBackup(ctx context.Context, chat int64, name string, data []byte, caption string) error
}

// Service builds and sends backups.
type Service struct {
	Store  Store
	Sender Sender
	// Speak writes the caption in the owner's language; nil: Persian.
	Speak    func(ctx context.Context, user int64) context.Context
	Owner    int64
	Instance string
	Now      func() time.Time
	Log      *slog.Logger
}

// ErrBusy: another backup is being made or sent in this process.
var ErrBusy = errors.New("backup: already in progress")

// working lets one backup exist at a time, which bounds its memory.
var working = make(chan struct{}, 1) //nolint:gochecknoglobals // a process-wide limit on memory

func acquire() bool {
	select {
	case working <- struct{}{}:
		return true
	default:
		return false
	}
}

func release() { <-working }

// Running says whether a backup is being made or sent right now.
func Running() bool { return len(working) > 0 }

// Make returns today's file and its name.
func (s Service) Make(ctx context.Context) (name string, data []byte, err error) {
	if !acquire() {
		return "", nil, ErrBusy
	}
	defer release()
	return s.build(ctx)
}

// build streams rows → gzip → encryption, so only the finished file is held.
func (s Service) build(ctx context.Context) (name string, data []byte, err error) {
	pass, err := s.Store.BackupPassphrase(ctx)
	if err != nil {
		return "", nil, fmt.Errorf("backup: passphrase: %w", err)
	}
	if pass == "" {
		return "", nil, ErrNoPassphrase
	}
	now := s.Now().UTC()
	out := &limited{max: maxFile}
	if err := sealfile.SealTo(out, pass, func(w io.Writer) error { return s.write(ctx, w, now) }); err != nil {
		return "", nil, fmt.Errorf("backup: %w", err)
	}
	return "vpn-backup-" + now.Format("20060102-1504") + ".json.gz.age", out.buf.Bytes(), nil
}

func (s Service) write(ctx context.Context, w io.Writer, now time.Time) error {
	head, err := json.Marshal(map[string]any{"format": Format, "instance": s.Instance, "taken_at": now})
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(w)
	if _, err := zw.Write(append(head[:len(head)-1], `,"tables":`...)); err != nil {
		return err
	}
	if err := s.Store.Export(ctx, zw); err != nil {
		return err
	}
	if _, err := zw.Write([]byte("}\n")); err != nil {
		return err
	}
	return zw.Close()
}

// limited collects the file and refuses to grow past max.
type limited struct {
	buf bytes.Buffer
	max int
}

func (l *limited) Write(p []byte) (int, error) {
	if l.buf.Len()+len(p) > l.max {
		return 0, ErrTooBig
	}
	return l.buf.Write(p)
}

// SendDue sends the automatic backup when one is due. A failure is recorded,
// logged and tried again later; an attempt that kills the process stays
// counted (store.ClaimBackup).
func (s Service) SendDue(ctx context.Context) {
	if !acquire() {
		return // a manual one is being made; the next round looks again
	}
	defer release()
	now := s.Now()
	due, err := s.Store.ClaimBackup(ctx, now, retryAfter)
	if err != nil || !due {
		if err != nil {
			s.Log.Warn("backup: claim", "err", err)
		}
		return
	}
	failure := s.send(ctx)
	// recorded even while shutting down: a finished attempt is not a crash
	if err := s.Store.FinishBackup(context.WithoutCancel(ctx), s.Now(), failure); err != nil {
		s.Log.Warn("backup: record", "err", err)
	}
}

func (s Service) send(ctx context.Context) (failure string) {
	name, data, err := s.build(ctx)
	if errors.Is(err, ErrTooBig) {
		s.Log.Error("backup: larger than the limit", "max", maxFile)
		return FailSize
	}
	if err != nil {
		s.Log.Error("backup: not built", "err", err)
		return FailBuild
	}
	if s.Speak != nil {
		ctx = s.Speak(ctx, s.Owner)
	}
	caption := lang.T(ctx, "admin.backup_caption")
	if err := s.Sender.SendBackup(ctx, s.Owner, name, data, caption); err != nil {
		s.Log.Error("backup: not sent", "err", err)
		return FailSend
	}
	return ""
}
