package postimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// ErrStopped is what a Store answers when the job is no longer running: it was
// cancelled while a post was being read.
var ErrStopped = errors.New("postimport: the job is not running")

// Store keeps jobs. Every write applies only to a job still running.
type Store interface {
	// RecordPost stores a post and moves the job from p.ID to p.ID+1,
	// counting it, and sets when the job runs next. All or nothing.
	RecordPost(ctx context.Context, job int64, p Post, nextRun time.Time) error
	ImportPosts(ctx context.Context, job int64) ([]Post, error)
	SetImportSource(ctx context.Context, job, chatID int64, title string) error
	DelayImport(ctx context.Context, job int64, nextRun time.Time, attempts int) error
	SkipImportTo(ctx context.Context, job, next int64) error
	FinishImport(ctx context.Context, job int64, state State, reason Reason, codes int) error
}

// Telegram is what reading a post needs.
type Telegram interface {
	Chats
	ForwardSilently(ctx context.Context, chatID, fromChatID, messageID int64) (tg.Message, error)
	DeleteMessage(ctx context.Context, chatID, messageID int64) error
}

// Library makes items and codes the way an upload does.
type Library interface {
	// Item builds the item a message becomes.
	Item(ctx context.Context, m *tg.Message, kind string, ref tg.FileRef) code.Item
	// Make creates the code id with these items, unless it already exists.
	Make(ctx context.Context, user int64, id code.ID, items []code.Item) error
	// StorageChat is the storage channel, 0 when there is none.
	StorageChat(ctx context.Context) int64
}

// How fast posts are read. One message a second to a person; 20 a minute into
// a channel, the limit Telegram states for a group.
const (
	PrivatePace = time.Second
	StoragePace = 3 * time.Second
	maxTries    = 10
	maxBackoff  = time.Minute
)

// Engine advances jobs one post at a time. It is not safe for concurrent use.
type Engine struct {
	Store Store
	TG    Telegram
	Lib   Library
	BotID int64
	Now   func() time.Time
	Log   *slog.Logger

	checked int64 // the job whose rights were checked by this process
}

// Step does the next unit of j's work: check the rights, read one post, or make
// the codes. The rights are checked again after every restart.
func (e *Engine) Step(ctx context.Context, j Job) error {
	if j.State != Running || j.NextRun.After(e.Now()) {
		return nil
	}
	if e.checked != j.ID {
		return e.check(ctx, j)
	}
	if j.Next > j.Last {
		return e.finishRange(ctx, j)
	}
	return e.read(ctx, j)
}

func (e *Engine) check(ctx context.Context, j Job) error {
	chat, reason, err := Check(ctx, e.TG, e.BotID, j.UserID, j.Source)
	switch {
	case err != nil:
		return e.retry(ctx, j, err, func() error { return e.Store.FinishImport(ctx, j.ID, Failed, ReasonUnreachable, 0) })
	case reason != ReasonNone:
		return e.Store.FinishImport(ctx, j.ID, Failed, reason, 0)
	}
	if err := e.Store.SetImportSource(ctx, j.ID, chat.ID, chat.Title); err != nil {
		return fmt.Errorf("record the source: %w", err)
	}
	e.checked = j.ID
	return nil
}

// retry waits and tries the same step again; giveUp runs after maxTries.
func (e *Engine) retry(ctx context.Context, j Job, cause error, giveUp func() error) error {
	var ae *tg.APIError
	if errors.As(cause, &ae) && ae.IsTooManyRequests() {
		// Telegram said how long: waiting is not a failure.
		return e.Store.DelayImport(ctx, j.ID, e.Now().Add(max(ae.RetryAfter, time.Second)), j.Attempts)
	}
	e.Log.Warn("import step", "job", j.ID, "post", j.Next, "try", j.Attempts+1, "err", cause)
	if j.Attempts+1 >= maxTries {
		return giveUp()
	}
	wait := min(time.Second<<min(j.Attempts+1, 6), maxBackoff)
	return e.Store.DelayImport(ctx, j.ID, e.Now().Add(wait), j.Attempts+1)
}

// fetched is one forwarded post: what to record, and the message to remove.
type fetched struct {
	post   Post
	target int64
	sent   int64
}

// fetch forwards message j.Next to the storage channel (where the forward is
// the file's copy) or to the admin's own chat.
func (e *Engine) fetch(ctx context.Context, j Job) (fetched, error) {
	target := e.Lib.StorageChat(ctx)
	if target == 0 {
		target = j.UserID
	}
	m, err := e.TG.ForwardSilently(ctx, target, j.ChatID, j.Next)
	if err != nil {
		return fetched{target: target}, err
	}
	f := fetched{post: Post{ID: j.Next, Outcome: OutcomeSkipped}, target: target, sent: m.MessageID}
	kind, ref, has := tg.Extract(&m)
	if !has {
		return f, nil
	}
	item := e.Lib.Item(ctx, &m, kind, ref)
	f.post.Outcome, f.post.Item = OutcomeItem, &item
	f.post.Album, f.post.Class = m.MediaGroupID, class(kind)
	if m.ForwardOrigin != nil {
		f.post.Date = m.ForwardOrigin.Date
	}
	return f, nil
}

func class(kind string) string {
	switch kind {
	case "photo", "video":
		return "visual"
	case "document", "audio":
		return kind
	}
	return ""
}

// discard removes a forwarded message that is not kept as a storage copy.
func (e *Engine) discard(ctx context.Context, j Job, f fetched) {
	kept := f.target != j.UserID && f.post.Outcome == OutcomeItem
	if f.sent == 0 || kept {
		return
	}
	if err := e.TG.DeleteMessage(ctx, f.target, f.sent); err != nil {
		e.Log.Warn("import: remove a forwarded post", "job", j.ID, "err", err)
	}
}

func (e *Engine) pace(target, user int64) time.Time {
	if target != user {
		return e.Now().Add(StoragePace)
	}
	return e.Now().Add(PrivatePace)
}

func (e *Engine) read(ctx context.Context, j Job) error {
	f, err := e.fetch(ctx, j)
	if err != nil {
		return e.readFailed(ctx, j, f.target, err)
	}
	return e.keep(ctx, j, f)
}

// keep records a forwarded post and removes the message it came in.
func (e *Engine) keep(ctx context.Context, j Job, f fetched) error {
	err := e.Store.RecordPost(ctx, j.ID, f.post, e.pace(f.target, j.UserID))
	switch {
	case errors.Is(err, ErrStopped):
		f.post.Outcome = OutcomeSkipped // nothing keeps this copy
	case err != nil:
		return fmt.Errorf("record post %d: %w", j.Next, err)
	}
	e.discard(ctx, j, f)
	return nil
}

// readFailed sorts a refused forward into: this post has nothing to give, the
// whole job cannot go on, or try again.
func (e *Engine) readFailed(ctx context.Context, j Job, target int64, cause error) error {
	record := func(o Outcome) error {
		err := e.Store.RecordPost(ctx, j.ID, Post{ID: j.Next, Outcome: o}, e.pace(target, j.UserID))
		if errors.Is(err, ErrStopped) {
			return nil
		}
		return err
	}
	switch {
	case describes(cause, "to forward not found", "message_id_invalid", "message not found"):
		return record(OutcomeSkipped) // deleted
	case describes(cause, "can't be forwarded"):
		// A service message, or the channel was protected meanwhile.
		if _, reason, err := Check(ctx, e.TG, e.BotID, j.UserID, j.Source); err == nil && reason != ReasonNone {
			return e.Store.FinishImport(ctx, j.ID, Failed, reason, 0)
		}
		return record(OutcomeSkipped)
	case describes(cause, "chat not found", "not enough rights", "need administrator", "chat_admin_required", "channel_private", "bot was kicked", "blocked by the user"):
		return e.Store.FinishImport(ctx, j.ID, Failed, ReasonLostAccess, 0)
	case refused(cause):
		e.Log.Warn("import: a post was refused", "job", j.ID, "post", j.Next, "err", cause)
		return record(OutcomeFailed)
	}
	return e.retry(ctx, j, cause, func() error { return record(OutcomeFailed) })
}

// finishRange reads past the last id while the posts there belong to the last
// post's album (an album is never split, and its link names its first post),
// then makes the codes.
func (e *Engine) finishRange(ctx context.Context, j Job) error {
	posts, err := e.Store.ImportPosts(ctx, j.ID)
	if err != nil {
		return fmt.Errorf("read the posts: %w", err)
	}
	if n := len(posts); n > 0 && mayContinue(j, posts[n-1]) {
		return e.extendAlbum(ctx, j, posts)
	}
	return e.build(ctx, j, posts)
}

// mayContinue reports that the post after the range may belong to last's album.
func mayContinue(j Job, last Post) bool {
	return j.Next < j.Last+maxAlbum && last.ID == j.Next-1 && last.Class != ""
}

// extendAlbum reads one post past the range: it is recorded when it continues
// the last album, and otherwise the codes are made now.
func (e *Engine) extendAlbum(ctx context.Context, j Job, posts []Post) error {
	f, ferr := e.fetch(ctx, j)
	if ferr != nil && !refused(ferr) {
		return e.retry(ctx, j, ferr, func() error { return e.build(ctx, j, posts) })
	}
	if ferr == nil && f.post.Outcome == OutcomeItem && sameAlbum(posts[len(posts)-1], f.post) {
		return e.keep(ctx, j, f)
	}
	f.post.Outcome = OutcomeSkipped
	e.discard(ctx, j, f)
	if err := e.Store.SkipImportTo(ctx, j.ID, j.Last+maxAlbum); err != nil {
		return fmt.Errorf("close the range: %w", err)
	}
	return e.build(ctx, j, posts)
}

// build makes the codes. A code's id follows from the job and its first post,
// so a restart in the middle makes each code once.
func (e *Engine) build(ctx context.Context, j Job, posts []Post) error {
	groups := Albums(posts)
	if j.Mode == ModeOne && len(groups) > 1 {
		var all []Post
		for _, g := range groups {
			all = append(all, g...)
		}
		groups = [][]Post{all}
	}
	for _, g := range groups {
		items := make([]code.Item, 0, len(g))
		for _, p := range g {
			items = append(items, *p.Item)
		}
		if err := e.Lib.Make(ctx, j.UserID, CodeID(j, g[0].ID), items); err != nil {
			return e.retry(ctx, j, err, func() error { return e.Store.FinishImport(ctx, j.ID, Failed, ReasonUnreachable, 0) })
		}
	}
	return e.Store.FinishImport(ctx, j.ID, Done, ReasonNone, len(groups))
}

// CodeID is the id of the code a job makes for the post first.
func CodeID(j Job, first int64) code.ID {
	sum := sha256.Sum256([]byte(fmt.Sprintf("import/%d/%d/%d", j.ID, j.CreatedAt.UnixNano(), first)))
	return code.ID("c" + hex.EncodeToString(sum[:8]))
}
