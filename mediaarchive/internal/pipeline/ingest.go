package pipeline

import (
	"context"
	"fmt"
	"time"

	"github.com/mrjvadi/mediaarchive/internal/store"
	"github.com/mrjvadi/mediaarchive/internal/tg"
)

// maxPages bounds how many pages one catch-up reads, so a source that was
// away for very long cannot hold the worker forever.
const maxPages = 200

// ingestNew takes in the posts newer than the cursor. On the very first read
// it takes the latest page and starts both cursors from it.
func (w *Worker) ingestNew(ctx context.Context, src store.Source, tgx Telegram) error {
	posts, err := w.readNewer(ctx, src, tgx)
	if err != nil || len(posts) == 0 {
		return err
	}
	posts = w.holdNewest(src.ID, posts)
	if len(posts) == 0 {
		return nil
	}
	page := store.Page{Cursor: newest(posts)}
	if src.Cursor == 0 && src.BackfillCursor == 0 {
		// The first read starts the walk back: an album cut by its old edge
		// is left for the walk back to read whole.
		if keep, held := splitEdge(posts, false); len(held) > 0 && len(keep) > 0 {
			posts = keep
		}
		page.BackfillCursor = oldest(posts)
	}
	page.Posts = ClassifyPage(src.Handle, posts)
	if err := w.st.IngestPage(ctx, src.ID, page); err != nil {
		return err
	}
	return w.st.RecordSuccess(ctx, src.ID)
}

// readNewer reads every post after the cursor, paging backwards from the
// newest so none between the cursor and the newest page is missed.
func (w *Worker) readNewer(ctx context.Context, src store.Source, tgx Telegram) ([]tg.Message, error) {
	var all []tg.Message
	offset := 0
	for i := 0; i < maxPages; i++ {
		page, err := tgx.ReadMessages(ctx, src.Handle, w.cfg.ReadPage, offset, int(src.Cursor))
		if err != nil {
			return nil, err
		}
		all = append(all, page...)
		if len(page) < w.cfg.ReadPage || src.Cursor == 0 {
			return all, nil
		}
		offset = int(oldest(page))
	}
	return nil, fmt.Errorf("pipeline: %d pages of new posts, more than one catch-up reads", maxPages)
}

// backfill walks one page older than the backfill cursor.
func (w *Worker) backfill(ctx context.Context, src store.Source, tgx Telegram, now time.Time) time.Duration {
	if !src.BackfillOn || src.BackfillDone || src.BackfillCursor == 0 {
		return idleWait
	}
	if wait := w.pace.Take(src.ID, src.RatePerMin, now); wait > 0 {
		return wait
	}
	page, err := tgx.ReadMessages(ctx, src.Handle, w.cfg.ReadPage, int(src.BackfillCursor), 0)
	if err != nil {
		w.sourceError(ctx, src, "read older posts", err)
		return idleWait
	}
	out := store.Page{}
	wanted, cursorFrom, reachedLimit := backfillWindow(src, page)
	out.BackfillDone = reachedLimit
	out.Posts = ClassifyPage(src.Handle, wanted)
	if len(page) < w.cfg.ReadPage {
		out.BackfillDone = true
	}
	if len(page) > 0 {
		out.BackfillCursor = oldest(cursorFrom)
	}
	if err := w.st.IngestPage(ctx, src.ID, out); err != nil {
		w.log.Error("ingest older posts", "source", src.ID, "err", err)
	}
	return time.Second
}

func newest(ms []tg.Message) int64 {
	var n int64
	for _, m := range ms {
		n = max(n, int64(m.ID))
	}
	return n
}

func oldest(ms []tg.Message) int64 {
	o := int64(0)
	for _, m := range ms {
		if o == 0 || int64(m.ID) < o {
			o = int64(m.ID)
		}
	}
	return o
}

// backfillWindow picks what of an older page is taken now: the posts above the
// operator's limit, minus an album cut by the page's old edge (it is read
// whole with the next page). cursorFrom are the messages the cursor moves to
// the oldest of; reachedLimit says the limit was crossed.
func backfillWindow(src store.Source, page []tg.Message) (wanted, cursorFrom []tg.Message, reachedLimit bool) {
	for _, m := range page {
		if src.BackfillUntil > 0 && int64(m.ID) < src.BackfillUntil {
			reachedLimit = true
			continue
		}
		wanted = append(wanted, m)
	}
	cursorFrom = page
	if keep, held := splitEdge(wanted, false); !reachedLimit && len(held) > 0 && len(keep) > 0 {
		return keep, keep, false
	}
	return wanted, cursorFrom, reachedLimit
}
