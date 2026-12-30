package store

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// StepReclassify is the step of a skipped post that waits to be read again.
const StepReclassify = "reclassify"

// QueueReprocess puts the posts skipped for a reason (of one source, or of
// every source when sourceID is 0) back in the queue at the reclassify step.
// Only skipped items move: nothing that was forwarded, uncertain or failed is
// touched, so no write is ever repeated by it. It returns how many were queued.
func (s *Store) QueueReprocess(ctx context.Context, sourceID int64, reason string) (int, error) {
	tag, err := s.pool.Exec(ctx, `update items set state = 'queued', step = $3, reason = '', attempts = 0,
		next_at = now(), updated_at = now()
		where state = 'skipped' and reason = $1 and ($2::bigint = 0 or source_id = $2) and flight_step = ''`,
		reason, sourceID, StepReclassify)
	return int(tag.RowsAffected()), wrap("queue reprocess", err)
}

// Reclassify stores what a fresh read of a post says, on the item that waited
// for it: the item takes the post's first link (or file) and every further
// link becomes an item of its own. A post that is still nothing goes back to
// skipped with its reason. The item must still be waiting; otherwise nothing
// changes.
func (s *Store) Reclassify(ctx context.Context, it Item, p Post) error {
	return s.inTx(ctx, "reclassify", func(tx pgx.Tx) error {
		first := BotLink{}
		if len(p.Links) > 0 {
			first = p.Links[0]
		}
		f := p.File
		if f == nil {
			f = &PostFile{}
		}
		text := p.Text
		if len(text) > 4000 {
			text = strings.ToValidUTF8(text[:4000], "")
		}
		tag, err := tx.Exec(ctx, `update items set state = $2, step = $3, reason = $4, post_text = $5, file_chat = $6,
			file_msg_id = $7, file_name = $8, file_mime = $9, file_size = $10, fingerprint = $11, bot = $12, bot_start = $13,
			no_forwards = $14, album_ids = $15, hint = $16, updated_at = now()
			where id = $1 and state = 'queued' and step = $17`,
			it.ID, p.State, p.Step, p.Reason, text, f.Chat, f.MsgID, f.Name, f.Mime, f.Size, f.Fingerprint, first.Bot, first.Start,
			f.NoForwards, albumIDs(f.AlbumIDs), first.Meta, StepReclassify)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		for i := 1; i < len(p.Links); i++ {
			if err := insertItem(ctx, tx, it.SourceID, p, i*PartsPerLink, p.Links[i]); err != nil {
				return err
			}
		}
		return nil
	})
}
