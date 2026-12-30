// Package poster posts in customers' chats with the platform's helper bots,
// for customers whose own bot cannot send what they ask (SPEC-POSTER.md).
//
// It decides who may post where: the instance proves itself with a key, the
// owner comes from creator, and the chat's administrators come from Telegram.
// Nothing a product says about ownership is believed.
package poster

import (
	"context"
	"crypto/ed25519"
	"log/slog"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/memberbot/internal/store"
)

// Telegram is the part of the Bot API a helper uses; *tg.Client implements it.
type Telegram interface {
	GetChat(ctx context.Context, ref string) (tg.Chat, error)
	GetChatMember(ctx context.Context, chat, user int64) (tg.ChatMember, error)
	SendMessageOpts(ctx context.Context, chat int64, text string, o tg.SendOpts) (tg.Message, error)
	SendFileOpts(ctx context.Context, chat int64, kind, fileID, caption string, o tg.SendOpts) (tg.Message, error)
	SendUpload(ctx context.Context, chat int64, u tg.Upload) (tg.Message, error)
	EditMessageOpts(ctx context.Context, chat, message int64, text string, o tg.SendOpts) error
	EditCaptionOpts(ctx context.Context, chat, message int64, caption string, o tg.SendOpts) error
	DeleteMessage(ctx context.Context, chat, message int64) error
	PinChatMessage(ctx context.Context, chat, message int64, silent bool) error
}

// Bot is one healthy helper.
type Bot struct {
	ID       int64
	Username string
	TG       Telegram
}

// Fleet lists the healthy bots with the poster role.
type Fleet interface{ Posters() []Bot }

// Creator answers whose an instance is.
type Creator interface {
	// Owner is the owner's Telegram id and whether the instance runs.
	Owner(ctx context.Context, instance string) (owner int64, running bool, err error)
}

// Store is what the service keeps; *store.Store implements it.
type Store interface {
	PosterOn(ctx context.Context) (bool, error)
	SaveChat(ctx context.Context, c store.Chat) error
	ForgetChat(ctx context.Context, bot, chat int64) error
	ChatsAddedBy(ctx context.Context, user int64) ([]store.Chat, error)
	BotsIn(ctx context.Context, chat int64) ([]store.Chat, error)
	BotChats(ctx context.Context, bot int64) ([]store.Chat, error)
	Started(ctx context.Context, bot, user int64) error
	HasStarted(ctx context.Context, bot, user int64) (bool, error)
	SaveCap(ctx context.Context, bot int64, scope, value string, at time.Time) error
	Caps(ctx context.Context) (map[int64]map[string]store.Cap, error)
	SetInstanceKey(ctx context.Context, instance string, hash []byte) error
	InstanceKey(ctx context.Context, instance string) ([]byte, error)
	SavePost(ctx context.Context, p store.Post) error
	PostOf(ctx context.Context, instance string, chat, message int64) (store.Post, error)
	Deleted(ctx context.Context, chat, message int64) error
	PostsSince(ctx context.Context, since time.Time) (map[int64]int, error)
	Begin(ctx context.Context, instance, id string) (reply []byte, fresh bool, age time.Duration, err error)
	Finish(ctx context.Context, instance, id string, reply []byte) error
	Release(ctx context.Context, instance, id string) error
	SaveCode(ctx context.Context, hash []byte, c store.Code) error
	TakeCode(ctx context.Context, hash []byte, user, bot int64, now time.Time) (store.Code, error)
}

// Service serves the poster contract.
type Service struct {
	Store   Store
	Fleet   Fleet
	Creator Creator
	// Key is the platform's public key; without it nothing can enrol.
	Key ed25519.PublicKey
	Log *slog.Logger
	Now func() time.Time

	media  *mediaStore
	limits *limits
	files  *fileIDs
}

// New builds a service; Log and Now may be left zero.
func New(s Service) *Service {
	if s.Log == nil {
		s.Log = slog.Default()
	}
	if s.Now == nil {
		s.Now = time.Now
	}
	s.media = newMediaStore(s.Now)
	s.limits = newLimits(s.Now)
	s.files = &fileIDs{}
	return &s
}

// available is whether the feature exists at all right now.
func (s *Service) available(ctx context.Context) bool {
	if len(s.Key) != ed25519.PublicKeySize || len(s.Fleet.Posters()) == 0 {
		return false
	}
	on, err := s.Store.PosterOn(ctx)
	if err != nil {
		s.Log.Warn("reading the poster switch", "err", err)
		return false
	}
	return on
}

func refuse(code errorsv1.Code, reason, message string) *errorsv1.Error {
	return errorsv1.New(code, message).WithReason(reason)
}

var (
	errOff      = refuse(errorsv1.CodeFailedPrecondition, posterv1.ReasonOff, "posting through helpers is off")
	errBadKey   = refuse(errorsv1.CodePermissionDenied, posterv1.ReasonBadKey, "unknown instance or key")
	errNoHelper = refuse(errorsv1.CodeFailedPrecondition, posterv1.ReasonNoHelper, "no helper bot can do this")
)

// unavailable is an answer nobody could give now; retrying is right.
func unavailable(message string) *errorsv1.Error {
	return errorsv1.New(errorsv1.CodeUnavailable, message)
}

func invalid(err error) *errorsv1.Error {
	return errorsv1.New(errorsv1.CodeInvalidArgument, err.Error())
}
