package upload

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/uploader/internal/botcopy"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// The service carries out a decision. The store decides atomically (who won,
// which code); this adds what surrounds it: the best-effort copy into the
// storage channel, the message to the uploader, the preview. The bot's buttons
// and the panel's routes both call it, so what an approval does cannot differ
// between them.

// Store is what the service needs. *store.Store implements it.
type Store interface {
	ApproveUpload(ctx context.Context, id int64, o ApproveOptions) (Request, code.Code, error)
	RejectUpload(ctx context.Context, id, by int64, reason string, now time.Time) (Request, error)
	UploadRequest(ctx context.Context, id int64) (Request, error)
	StorageChat(ctx context.Context) (int64, error)
	SetItemStorage(ctx context.Context, codeID string, position int, chat, message int64) error
	Setting(ctx context.Context, key string) (string, error)
}

// Messenger sends a text. Every Telegram value has it.
type Messenger interface {
	SendMessage(ctx context.Context, chatID int64, text string, kb *tg.InlineKeyboardMarkup) (tg.Message, error)
}

// FileSender sends a stored file by file_id (a preview). Optional.
type FileSender interface {
	SendFile(ctx context.Context, chatID int64, kind, fileID, caption string) (tg.Message, error)
}

// OptFileSender sends a file with its caption entities, as the storage channel
// copy does (internal/storagesync). Optional: without it the copy is skipped.
type OptFileSender interface {
	SendFileOpts(ctx context.Context, chatID int64, kind, fileID, caption string, o tg.SendOpts) (tg.Message, error)
}

// Config wires a Service.
type Config struct {
	Store       Store
	Messenger   Messenger // the bot's Telegram; also used for FileSender / OptFileSender when it has them
	Fingerprint string
	// Prefix reads the instance's code prefix; nil means none.
	Prefix func(ctx context.Context) string
	// Link makes the deep link for a slug; nil or "" means no link line.
	Link func(code.Slug) string
	// Texts are the bot's words; nil reads the owner's from Store.
	Texts *botcopy.Copy
	Now   func() time.Time
	Log   *slog.Logger
}

// Service is one instance's decisions.
type Service struct{ c Config }

// New builds it.
func New(c Config) *Service {
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Log == nil {
		c.Log = slog.Default()
	}
	if c.Texts == nil {
		c.Texts = botcopy.Must(c.Store, botcopy.Options{Log: c.Log})
	}
	return &Service{c: c}
}

// Outcome says what a decision did.
type Outcome struct {
	Request  Request
	Code     code.Code // set on approval
	Archived bool      // the file was copied into the storage channel
	// Archive tells "nothing to do" from "tried and failed": the page warns
	// only on ArchiveFailed, since a bot without a storage channel never archives.
	Archive  ArchiveState
	Notified bool // the uploader was told
}

// ArchiveState is what approval did about the storage channel.
type ArchiveState string

const (
	ArchiveOff    ArchiveState = "off"    // no storage channel is set: nothing to copy to
	ArchiveOK     ArchiveState = "ok"     // the copy was made and kept
	ArchiveFailed ArchiveState = "failed" // a channel is set but the copy could not be made
)

// Request reads one request, for a caller that wants to show it.
func (s *Service) Request(ctx context.Context, id int64) (Request, error) {
	return s.c.Store.UploadRequest(ctx, id)
}

// Approve decides a pending request: the code is created in the same
// transaction as the decision (the store), then the file is copied into the
// storage channel when that is on, then the uploader is told. The last two are
// best effort and outside the transaction: a failure is logged and never undoes
// the approval.
//
// When another admin decided first, the error is a *DecidedError (errors.Is
// ErrAlreadyDecided) carrying the request as it stands; the Outcome holds it.
func (s *Service) Approve(ctx context.Context, id, by int64) (Outcome, error) {
	prefix := ""
	if s.c.Prefix != nil {
		prefix = s.c.Prefix(ctx)
	}
	req, c, err := s.c.Store.ApproveUpload(ctx, id, ApproveOptions{By: by, Fingerprint: s.c.Fingerprint, Prefix: prefix, Now: s.c.Now()})
	if err != nil {
		var de *DecidedError
		if errors.As(err, &de) {
			return Outcome{Request: de.Request}, err
		}
		return Outcome{Request: req}, err
	}
	out := Outcome{Request: req, Code: c}
	out.Archive = s.archive(ctx, req, c)
	out.Archived = out.Archive == ArchiveOK
	link := ""
	if s.c.Link != nil {
		if l := s.c.Link(c.Slug); l != "" {
			link = "لینک: " + l
		}
	}
	out.Notified = s.tell(ctx, req.TelegramID, texts.KeyUploadApproved, bottext.Values{"code": string(c.Slug), "link": link})
	return out, nil
}

// Reject decides a pending request the other way: the file_id is cleared (final),
// the reason is stored, and the uploader is told.
func (s *Service) Reject(ctx context.Context, id, by int64, reason string) (Outcome, error) {
	req, err := s.c.Store.RejectUpload(ctx, id, by, reason, s.c.Now())
	if err != nil {
		var de *DecidedError
		if errors.As(err, &de) {
			return Outcome{Request: de.Request}, err
		}
		return Outcome{Request: req}, err
	}
	line := ""
	if l := ReasonLabel(req.RejectReason); l != "" {
		line = "دلیل: " + l
	}
	return Outcome{Request: req, Notified: s.tell(ctx, req.TelegramID, texts.KeyUploadRejected, bottext.Values{"reason": line})}, nil
}

// Preview sends the file to the admin who asked, in their own chat, as the
// admin's check before deciding. It is not a delivery. A rejected request has no
// file left (ErrGone); one from another token cannot be sent (ErrWrongToken).
func (s *Service) Preview(ctx context.Context, id, to int64) error {
	req, err := s.c.Store.UploadRequest(ctx, id)
	if err != nil {
		return err
	}
	if req.FileID == "" {
		return ErrGone
	}
	if req.TokenFingerprint != s.c.Fingerprint {
		return ErrWrongToken
	}
	fs, ok := s.c.Messenger.(FileSender)
	if !ok { // also true for no messenger at all
		return ErrUnavailable
	}
	_, err = fs.SendFile(ctx, to, string(req.Kind), req.FileID, req.Caption)
	return err
}

// archive copies the approved file into the storage channel, when there is one.
// There is no source message at approval time (the user's message is long
// gone), so it sends the file by its file_id, like /storage sync, and keeps the
// message the channel returns as the item's copy.
func (s *Service) archive(ctx context.Context, req Request, c code.Code) ArchiveState {
	chat, err := s.c.Store.StorageChat(ctx)
	if err != nil {
		s.c.Log.Warn("upload: read the storage channel", "request", req.ID, "err", err)
		return ArchiveFailed
	}
	if chat == 0 {
		return ArchiveOff
	}
	snd, ok := s.c.Messenger.(OptFileSender)
	if !ok {
		return ArchiveFailed
	}
	var ents []tg.MessageEntity
	for _, e := range req.CaptionEntities {
		ents = append(ents, tg.MessageEntity{Type: e.Type, Offset: e.Offset, Length: e.Length, URL: e.URL, Language: e.Language, CustomEmojiID: e.CustomEmojiID})
	}
	m, err := snd.SendFileOpts(ctx, chat, string(req.Kind), req.FileID, req.Caption, tg.SendOpts{CaptionEntities: ents})
	if err != nil {
		s.c.Log.Warn("upload: copy to the storage channel", "request", req.ID, "err", err)
		return ArchiveFailed
	}
	if err := s.c.Store.SetItemStorage(ctx, string(c.ID), 0, chat, m.MessageID); err != nil {
		s.c.Log.Warn("upload: keep the storage copy", "request", req.ID, "err", err)
		return ArchiveFailed
	}
	return ArchiveOK
}

func (s *Service) tell(ctx context.Context, user int64, key string, vals bottext.Values) bool {
	if s.c.Messenger == nil {
		return false
	}
	err := s.c.Texts.Say(ctx, user, key, vals, func(html string) error {
		_, err := s.c.Messenger.SendMessage(ctx, user, html, botcopy.Arranged(ctx, s.c.Texts, key, nil))
		return err
	})
	if err != nil {
		s.c.Log.Info("upload: tell the uploader", "user", user, "err", err)
		return false
	}
	return true
}
