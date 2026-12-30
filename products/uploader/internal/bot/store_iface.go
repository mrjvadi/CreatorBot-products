package bot

import (
	"context"
	"time"

	"github.com/mrjvadi/products/kit/broadcast"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Store is what the bot needs from the store, composed of one small interface
// per area. A lane that needs more declares its own interface in its own file
// and asserts it on b.store where it is used (see b.storeAs); the composed
// Store below changes only if the CORE bot needs something new, which the
// lanes do not.

// CodeStore is codes and items.
type CodeStore interface {
	CodeBySlug(ctx context.Context, slug code.Slug) (code.Code, error)
	Code(ctx context.Context, id code.ID) (code.Code, error)
	SaveCode(ctx context.Context, c code.Code) error
	DeleteCode(ctx context.Context, id code.ID) error
	Search(ctx context.Context, text string, limit int) ([]code.Code, error)
}

// PasswordStore is the atomic password gate (UP-03).
type PasswordStore interface {
	VerifyPassword(ctx context.Context, codeID code.ID, telegramID int64, attempt string, now time.Time) (store.PasswordOutcome, error)
	LockedUntil(ctx context.Context, codeID code.ID, telegramID int64) (time.Time, error)
}

// DeliveryStore is who received what, and what to delete later.
type DeliveryStore interface {
	Deliveries(ctx context.Context, codeID code.ID, telegramID int64) (int, error)
	RecordDelivery(ctx context.Context, codeID code.ID, telegramID int64, messageIDs []int64) (int64, error)
	PendingDelete(ctx context.Context, limit int) ([]store.PendingDelete, error)
	RecordDeliveryRecord(ctx context.Context, codeID code.ID, telegramID int64, r store.DeliveryRecord) (int64, error)
	KeepMessages(ctx context.Context, deliveryID int64, remaining []int64) error
	ClaimResendNotice(ctx context.Context, deliveryID int64) (bool, error)
}

// AdminStore is who may do what.
type AdminStore interface {
	Admin(ctx context.Context, telegramID int64) (admin.Admin, error)
	SaveAdmin(ctx context.Context, a admin.Admin, addedBy int64) error
	RemoveAdmin(ctx context.Context, telegramID int64) error
	Admins(ctx context.Context) ([]admin.Admin, error)
}

// SettingStore is the key/value settings.
type SettingStore interface {
	Setting(ctx context.Context, key string) (string, error)
	SetSetting(ctx context.Context, key, value string) error
}

// UserStore is the people who use the bot (migration 0002/0003/0004).
type UserStore interface {
	TouchUser(ctx context.Context, telegramID int64) (store.User, error)
	RecordMembership(ctx context.Context, chatID, telegramID int64, member bool, at time.Time) error
	MarkBlocked(ctx context.Context, telegramID int64) error
	User(ctx context.Context, telegramID int64) (store.User, error)
	BanUser(ctx context.Context, telegramID, by int64, reason string) error
	UnbanUser(ctx context.Context, telegramID int64) error
	UserStats(ctx context.Context) (store.UserStats, error)
	DeliveryStats(ctx context.Context) (store.DeliveryStats, error)
	CodeStats(ctx context.Context) (store.CodeStats, error)
}

// BroadcastStore is the broadcast queue (kit/broadcast's Feed).
type BroadcastStore interface {
	CreateBroadcast(ctx context.Context, b store.Broadcast) (store.Broadcast, error)
	Queue() broadcast.Queue
	LimitBroadcast(ctx context.Context, id int64, until time.Time) error
	RecordBroadcastMessage(ctx context.Context, broadcastID, telegramID, messageID int64, deleteAfter time.Duration) error
	PendingBroadcastDeletes(ctx context.Context, limit int) ([]store.PendingBroadcastDelete, error)
	MarkBroadcastMessageDeleted(ctx context.Context, broadcastID, telegramID, messageID int64) error
}

// Store is the whole of it.
type Store interface {
	CodeStore
	PasswordStore
	DeliveryStore
	AdminStore
	SettingStore
	UserStore
	BroadcastStore
}

// storeAs asserts that the wired store also implements a lane's narrow
// interface. ok is false for a fake that does not, and the lane then degrades
// (replies "not available") instead of panicking.
func storeAs[T any](b *Bot) (T, bool) {
	t, ok := b.store.(T)
	return t, ok
}
