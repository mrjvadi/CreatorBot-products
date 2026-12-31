// Package store is the persistence boundary. Every method takes an
// instanceID and must never return another instance's rows — the same
// contract Postgres RLS enforces in production (migrations/001_init.sql).
// v1 ships an in-memory implementation with JSON snapshot durability for
// local runs; the pgx/RLS implementation is the production adapter.
package store

import (
	"errors"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/domain"
)

// ErrNotFound is returned when a row does not exist *for that instance*.
// A row belonging to another instance is indistinguishable from missing.
var ErrNotFound = errors.New("store: not found")

// Store is everything the service persists.
type Store interface {
	// Channels
	PutChannel(c domain.Channel) error
	Channel(instanceID, id string) (domain.Channel, error)
	ChannelByChat(instanceID string, chatID int64) (domain.Channel, error)
	Channels(instanceID string) []domain.Channel
	DeleteChannel(instanceID, id string) error

	// Contents & templates
	PutContent(c domain.Content) error
	Content(instanceID, id string) (domain.Content, error)
	PutTemplate(t domain.Template) error
	Template(instanceID, id string) (domain.Template, error)
	Templates(instanceID string) []domain.Template
	DeleteTemplate(instanceID, id string) error

	// Publications & deliveries
	PutPublication(p domain.Publication) error
	Publication(instanceID, id string) (domain.Publication, error)
	PublicationByIdempotency(instanceID, key string) (domain.Publication, error)
	Publications(instanceID string) []domain.Publication
	PutDelivery(d domain.Delivery) error
	Delivery(instanceID, id string) (domain.Delivery, error)
	DeliveriesOf(instanceID, publicationID string) []domain.Delivery
	AllDeliveries(instanceID string) []domain.Delivery
	// ClaimDelivery atomically moves pending -> claimed. False means
	// someone else claimed it first (no duplicate sends, ever).
	ClaimDelivery(instanceID, id string, now time.Time) bool

	// Recurrences
	PutRecurrence(r domain.Recurrence) error
	Recurrence(instanceID, id string) (domain.Recurrence, error)
	Recurrences(instanceID string) []domain.Recurrence
	DeleteRecurrence(instanceID, id string) error

	// Admins & settings
	PutAdmin(a domain.Admin) error
	Admin(instanceID string, telegramID int64) (domain.Admin, error)
	Admins(instanceID string) []domain.Admin
	DeleteAdmin(instanceID string, telegramID int64) error
	Settings(instanceID string) (domain.Settings, error)
	PutSettings(s domain.Settings) error

	// Ads, inbox, clicks, audit
	PutAdPlacement(a domain.AdPlacement) error
	AdPlacement(instanceID, id string) (domain.AdPlacement, error)
	AdPlacements(instanceID string) []domain.AdPlacement
	PutInbox(m domain.InboxMessage) error
	InboxMessage(instanceID, id string) (domain.InboxMessage, error)
	Inbox(instanceID string) []domain.InboxMessage
	// InboxSenderChat maps a sender hash back to a chat for replies. It is
	// internal routing data, never exposed to the owner.
	SetInboxRoute(instanceID, senderHash string, chatID int64)
	InboxRoute(instanceID, senderHash string) (int64, bool)
	BlockSender(instanceID, senderHash string)
	SenderBlocked(instanceID, senderHash string) bool
	AddClick(c domain.Click)
	Clicks(instanceID string, since time.Time) []domain.Click
	AddAudit(e domain.AuditEntry)
	Audit(instanceID string) []domain.AuditEntry

	// NextID returns a fresh, instance-scoped identifier.
	NextID(instanceID, prefix string) string
}
