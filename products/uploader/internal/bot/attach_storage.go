package bot

import (
	"context"
	"fmt"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The storage channel, upload side (Lane G, P-163). When the renter has set a
// storage channel, every file an admin attaches is also copied into it, and the
// copy's (chat, message) is saved on the item. copyMessage addresses a message,
// not a file_id, so the copy outlives a token change (PARITY.md section 6).

// storageStore is what the storage channel needs of the store.
type storageStore interface {
	StorageChat(ctx context.Context) (int64, error)
	SetStorageChat(ctx context.Context, chat int64) error
	StorageStats(ctx context.Context, fingerprint string, chat int64) (store.StorageStats, error)
	ClearItemStorage(ctx context.Context, chat, message int64) (int, error)
	ForgetMissingCopies(ctx context.Context) (int, error)
	NoteStorageCopy(ctx context.Context, codeID string, position int, ok bool) error
	UnarchivedItems(ctx context.Context, fingerprint string, limit int) ([]store.UnarchivedItem, error)
	SetItemStorage(ctx context.Context, codeID string, position int, chat, message int64) error
}

func init() {
	// Order 20: after Lane B's entities (10), so the item is final.
	RegisterAttachStep(AttachStep{Name: "storage", Order: 20, Run: archiveToStorage})
}

// storageChat returns the configured storage channel, 0 when off or unreadable.
func (b *Bot) storageChat(ctx context.Context) int64 {
	ss, ok := storeAs[storageStore](b)
	if !ok {
		return 0
	}
	chat, err := ss.StorageChat(ctx)
	if err != nil {
		b.log.Warn("storage chat", "err", err)
		return 0
	}
	return chat
}

// archiveToStorage copies the admin's message into the storage channel. An
// error is logged by the caller and the upload still succeeds: the file is
// usable by file_id either way.
func archiveToStorage(ctx context.Context, b *Bot, m *tg.Message, it *code.Item) error {
	chat := b.storageChat(ctx)
	if chat == 0 {
		return nil
	}
	if m.Chat.ID == chat { // an imported post is read by forwarding it here
		it.Storage = code.StorageRef{ChatID: chat, MessageID: m.MessageID}
		return nil
	}
	cp, ok := b.copier()
	if !ok {
		return nil
	}
	res, err := cp.CopyMessage(ctx, chat, m.Chat.ID, m.MessageID, tg.CopyOpts{})
	if err != nil {
		return fmt.Errorf("copy to the storage channel: %w", err)
	}
	it.Storage = code.StorageRef{ChatID: chat, MessageID: res.MessageID}
	return nil
}
