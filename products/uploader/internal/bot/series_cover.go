package bot

import (
	"context"
	"strconv"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// pendingSeriesCover waits for the photo that becomes a series' cover. The
// panel cannot receive a Telegram photo, so it asks the admin to send it to the
// bot (the same way it asks for a video cover).
var pendingSeriesCover = RegisterPending("series_cover_wait", seriesCoverPhoto)

// RequestSeriesCover puts an admin into «send me the cover photo» for a series.
func RequestSeriesCover(ctx context.Context, st State, admin, seriesID int64) error {
	s := pendingState{kind: pendingSeriesCover}.With("series", strconv.FormatInt(seriesID, 10))
	return st.Set(ctx, admin, s, pendingTTL)
}

type seriesCoverStore interface {
	SetSeriesCover(ctx context.Context, id int64, c code.Cover) error
}

func seriesCoverPhoto(ctx context.Context, b *Bot, m *tg.Message, st pendingState) bool {
	if len(m.Photo) == 0 {
		b.reply(ctx, m.Chat.ID, 0, "یک عکس بفرستید (یا /cancel).", nil)
		return true
	}
	// A conversation outlives the check that started it.
	if a, err := b.store.Admin(ctx, m.From.ID); err != nil || !a.Can(admin.ManageCodes) {
		b.clearPending(ctx, m.From.ID)
		b.reply(ctx, m.Chat.ID, 0, msgUnknownCommand, nil)
		return true
	}
	b.clearPending(ctx, m.From.ID)
	raw, _ := st.Get("series")
	id, err := strconv.ParseInt(raw, 10, 64)
	cs, ok := storeAs[seriesCoverStore](b)
	if err != nil || !ok {
		b.reply(ctx, m.Chat.ID, 0, msgTryLater, nil)
		return true
	}
	ref := m.Photo[len(m.Photo)-1]
	ctx = store.WithActor(ctx, m.From.ID, "series cover")
	if err := cs.SetSeriesCover(ctx, id, code.Cover{FileID: ref.FileID, FileUniqueID: ref.FileUniqueID, TokenFingerprint: b.fingerprint}); err != nil {
		b.log.Warn("series cover", "series", id, "err", err)
		b.reply(ctx, m.Chat.ID, 0, msgTryLater, nil)
		return true
	}
	b.reply(ctx, m.Chat.ID, 0, "کاور مجموعه ذخیره شد.", nil)
	return true
}
