// Package storagesync copies items that were uploaded before the storage
// channel was switched on into it, one request per item. The bot's
// `/storage sync` and the panel's button both call Run, so they cannot differ.
//
// An item is sent into the channel by its file_id, which works only for items
// the running token uploaded; Run asks the store for exactly those. The message
// the channel returns is the item's copy from then on.
package storagesync

import (
	"context"
	"errors"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// MaxPerRun bounds one run, so a click cannot tie the bot up for an hour. The
// result says how many are left.
const MaxPerRun = 150

// Store is what a run needs.
type Store interface {
	UnarchivedItems(ctx context.Context, fingerprint string, limit int) ([]store.UnarchivedItem, error)
	SetItemStorage(ctx context.Context, codeID string, position int, chat, message int64) error
}

// Sender sends a stored file into a chat. *tg.Client has it.
type Sender interface {
	SendFileOpts(ctx context.Context, chatID int64, kind, fileID, caption string, o tg.SendOpts) (tg.Message, error)
}

// Result says what a run did.
type Result struct {
	Copied    int
	Failed    int
	Remaining bool          // more items are waiting: run again
	RetryAt   time.Duration // Telegram asked to slow down; 0 when it did not
}

// Run copies up to MaxPerRun unarchived items into chat.
func Run(ctx context.Context, st Store, snd Sender, chat int64, fingerprint string, pause time.Duration) (Result, error) {
	var res Result
	items, err := st.UnarchivedItems(ctx, fingerprint, MaxPerRun+1)
	if err != nil {
		return res, err
	}
	if len(items) > MaxPerRun {
		items, res.Remaining = items[:MaxPerRun], true
	}
	for _, it := range items {
		if ctx.Err() != nil {
			res.Remaining = true
			return res, ctx.Err()
		}
		m, err := snd.SendFileOpts(ctx, chat, it.Kind, it.FileID, it.Caption, tg.SendOpts{CaptionEntities: entities(it.Entities)})
		if err != nil {
			var ae *tg.APIError
			if errors.As(err, &ae) && ae.IsTooManyRequests() {
				res.RetryAt = ae.RetryAfter
				res.Remaining = true
				return res, nil
			}
			res.Failed++
			continue
		}
		if err := st.SetItemStorage(ctx, it.CodeID, it.Position, chat, m.MessageID); err != nil {
			res.Failed++
			continue
		}
		res.Copied++
		if pause > 0 {
			time.Sleep(pause)
		}
	}
	// Items that failed stay unarchived and will be listed again; do not claim
	// "nothing remains" if some did not go.
	if res.Failed > 0 {
		res.Remaining = true
	}
	return res, nil
}

func entities(in []code.Entity) []tg.MessageEntity {
	if len(in) == 0 {
		return nil
	}
	out := make([]tg.MessageEntity, len(in))
	for i, e := range in {
		out[i] = tg.MessageEntity{Type: e.Type, Offset: e.Offset, Length: e.Length, URL: e.URL, Language: e.Language, CustomEmojiID: e.CustomEmojiID}
	}
	return out
}
