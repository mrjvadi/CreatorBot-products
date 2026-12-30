package pipeline

import (
	"context"

	"github.com/mrjvadi/mediaarchive/internal/parse"
	"github.com/mrjvadi/mediaarchive/internal/store"
	"github.com/mrjvadi/mediaarchive/internal/tg"
)

// member is one file of a forward: its item, its identity and the source
// messages it sends.
type member struct {
	it  store.Item
	key string
	ids []int
}

// publish forwards the file into the central group and adds it to the
// catalog, together with the other files of its post that are ready: one
// forward call carries up to ten messages, so a post's episodes arrive in the
// group as one album. A file already in the catalog (the same file, or the
// same episode in the same quality) is not forwarded again.
func (w *Worker) publish(ctx context.Context, src store.Source, tgx Telegram, it store.Item) {
	siblings, err := w.st.ReadySiblings(ctx, it, w.now())
	if err != nil {
		w.log.Error("siblings", "item", it.ID, "err", err)
	}
	batch := w.admit(ctx, src, append([]store.Item{it}, siblings...))
	if len(batch) == 0 {
		return
	}
	w.forward(ctx, src, tgx, batch)
}

// admit keeps the files that may be forwarded now, at most ten messages in all:
// duplicates are parked, and every file kept has its in-flight mark set.
func (w *Worker) admit(ctx context.Context, src store.Source, items []store.Item) []member {
	var batch []member
	seen := map[string]bool{}
	total := 0
	for _, it := range items {
		m := member{it: it, ids: forwardIDs(it)}
		m.key = dedupeKey(it)
		if total+len(m.ids) > maxAlbum && total > 0 {
			continue
		}
		if why := w.duplicateOf(ctx, it, m.key, seen); why != "" {
			w.park(ctx, it, store.StateDuplicate, why)
			continue
		}
		if !w.begin(ctx, src, it, "forward") {
			continue
		}
		seen[m.key], total = true, total+len(m.ids)
		batch = append(batch, m)
	}
	return batch
}

// forward sends the batch in one call and records every file in the catalog.
func (w *Worker) forward(ctx context.Context, src store.Source, tgx Telegram, batch []member) {
	var sent []int
	for _, m := range batch {
		sent = append(sent, m.ids...)
	}
	ids, err := tgx.Forward(ctx, batch[0].it.FileChat, tg.ChatPeer(w.cfg.GroupChat), sent)
	switch {
	case err != nil && tg.IsProtected(err) && len(batch) > 1:
		// One file of the batch is protected: send them one by one, so the
		// others still go.
		w.alone(ctx, src, tgx, batch)
	case err != nil && tg.IsProtected(err):
		w.clearFlight(ctx, batch[0].it)
		w.park(ctx, batch[0].it, store.StateProtected, ReasonProtected)
	case err != nil:
		for _, m := range batch {
			w.writeFail(ctx, src, m.it, "forward", err, "")
		}
	case len(ids) != len(sent):
		// Forwarded, but the new ids cannot be matched to the files: they are in
		// the group and nothing points at them. Never forward again.
		for _, m := range batch {
			w.uncertain(ctx, src, m.it, "forward")
		}
	default:
		w.record(ctx, src, batch, ids)
	}
}

// alone forwards each file of a batch on its own.
func (w *Worker) alone(ctx context.Context, src store.Source, tgx Telegram, batch []member) {
	for _, m := range batch {
		w.clearFlight(ctx, m.it)
	}
	for _, m := range batch {
		if w.begin(ctx, src, m.it, "forward") {
			w.forward(ctx, src, tgx, []member{m})
		}
	}
}

// record stores each forwarded file: the new ids come back in the order sent.
func (w *Worker) record(ctx context.Context, src store.Source, batch []member, ids []int) {
	at := 0
	for _, m := range batch {
		mine := ids[at : at+len(m.ids)]
		at += len(m.ids)
		_, err := w.st.Publish(ctx, store.PublishArgs{Item: m.it, DedupeKey: m.key, GroupChat: w.cfg.GroupChat, NewIDs: mine,
			Caption: parse.CleanCaption(m.it.PostText, 1024)})
		if err != nil {
			// The file is in the group but the catalog row is not stored; the
			// flight mark stays, so the next look parks it as uncertain.
			w.log.Error("publish: forwarded but not recorded", "item", m.it.ID, "err", err)
		}
	}
	if err := w.st.RecordSuccess(ctx, src.ID); err != nil {
		w.log.Error("record success", "err", err)
	}
}

// duplicateOf says why a file is not archived again: the same file, or the
// same episode in the same quality, is in the catalog or earlier in this batch.
func (w *Worker) duplicateOf(ctx context.Context, it store.Item, key string, inBatch map[string]bool) string {
	if key != "" && inBatch[key] {
		return ReasonSameEpisode
	}
	a, found, err := w.st.FindPublished(ctx, key, it.Fingerprint)
	switch {
	case err != nil:
		w.log.Error("duplicate lookup", "item", it.ID, "err", err)
		return ""
	case !found:
		return ""
	case it.Fingerprint != "" && a.Fingerprint == it.Fingerprint:
		return ReasonSameFile + ":" + a.Asset
	}
	return ReasonSameEpisode + ":" + a.Asset
}

// forwardIDs are the messages one forward call carries for a file: the whole
// album, or the single file.
func forwardIDs(it store.Item) []int {
	if len(it.AlbumIDs) == 0 {
		return []int{int(it.FileMsgID)}
	}
	ids := make([]int, len(it.AlbumIDs))
	for i, id := range it.AlbumIDs {
		ids[i] = int(id)
	}
	return ids
}
