package pipeline

import (
	"context"

	"github.com/mrjvadi/mediaarchive/internal/store"
)

// reclassify reads a skipped post again and classifies it as a new post is.
// It only reads: nothing is sent, joined, clicked or forwarded here, so a post
// that was already worked on is never worked on twice.
func (w *Worker) reclassify(ctx context.Context, src store.Source, tgx Telegram, it store.Item) {
	m, err := tgx.GetMessage(ctx, src.Handle, int(it.PostID))
	if err != nil {
		w.itemFail(ctx, src, it, err, "")
		return
	}
	if err := w.st.Reclassify(ctx, it, Classify(src.Handle, m)); err != nil {
		w.log.Error("reclassify", "item", it.ID, "err", err)
	}
}
