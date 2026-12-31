package app

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/mrjvadi/products/channel-post/internal/domain"
	"github.com/mrjvadi/products/channel-post/internal/telegram"
)

// Anonymous inbox: a feature inside this bot, not a separate product.
// Anyone with the public link (t.me/<bot>?start=inbox_<code>) can write to
// the channel owner without their identity ever being shown. The owner can
// read, reply anonymously, publish the message to a channel (after
// confirmation), or block the sender. Sender identity exists only as a
// salted hash plus an internal reply route.

// InboxLinkValid reports whether a start-code matches the current,
// non-rotated inbox code and the inbox is enabled.
func (s *Service) InboxLinkValid(instanceID, code string) bool {
	st, err := s.Store.Settings(instanceID)
	return err == nil && st.InboxEnabled && code != "" && code == st.InboxCode
}

// SubmitInbox stores one anonymous message. Rate-limited per sender;
// blocked senders are silently refused (no oracle for probing).
func (s *Service) SubmitInbox(instanceID, code string, senderTelegramID, senderChatID int64, text string, media []domain.MediaItem) (domain.InboxMessage, error) {
	if !s.InboxLinkValid(instanceID, code) {
		return domain.InboxMessage{}, ErrForbidden
	}
	if strings.TrimSpace(text) == "" && len(media) == 0 {
		return domain.InboxMessage{}, ErrInvalid
	}
	if utf8.RuneCountInString(text) > MaxTextLen {
		return domain.InboxMessage{}, ErrInvalid
	}
	hash := s.SenderHash(instanceID, senderTelegramID)
	if s.Store.SenderBlocked(instanceID, hash) {
		return domain.InboxMessage{}, ErrForbidden
	}
	if !s.limiter.allow(instanceID+":inbox:"+hash, 5, 1.0/60, s.now()) {
		return domain.InboxMessage{}, ErrRateLimit
	}
	msg := domain.InboxMessage{ID: s.Store.NextID(instanceID, "ib"), InstanceID: instanceID,
		SenderHash: hash, Text: text, Media: media, State: "new", CreatedAt: s.now()}
	if err := s.Store.PutInbox(msg); err != nil {
		return domain.InboxMessage{}, err
	}
	s.Store.SetInboxRoute(instanceID, hash, senderChatID)
	return msg, nil
}

// InboxList returns messages for the owner, newest first. SenderHash is
// stripped so it can never leak through bot or panel rendering.
func (s *Service) InboxList(instanceID string, actorID int64) ([]domain.InboxMessage, error) {
	if _, err := s.Actor(instanceID, actorID, domain.PermInbox); err != nil {
		return nil, err
	}
	msgs := s.Store.Inbox(instanceID)
	for i := range msgs {
		msgs[i].SenderHash = ""
	}
	return msgs, nil
}

// ReplyInbox sends an anonymous reply back to the sender.
func (s *Service) ReplyInbox(ctx context.Context, instanceID string, actorID int64, messageID, text string) error {
	if _, err := s.Actor(instanceID, actorID, domain.PermInbox); err != nil {
		return err
	}
	if strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > MaxTextLen {
		return ErrInvalid
	}
	msg, err := s.Store.InboxMessage(instanceID, messageID)
	if err != nil {
		return err
	}
	chatID, ok := s.Store.InboxRoute(instanceID, msg.SenderHash)
	if !ok {
		return ErrNotFound
	}
	if _, err := s.TG.Send(ctx, telegram.Outgoing{ChatID: chatID, Text: text}); err != nil {
		return err
	}
	now := s.now()
	msg.State, msg.ReplyText, msg.RepliedAt = "replied", text, &now
	if err := s.Store.PutInbox(msg); err != nil {
		return err
	}
	s.audit(instanceID, actorID, "inbox.reply", messageID)
	return nil
}

// PublishInbox turns an anonymous message into a channel post. The UI must
// confirm first; the sender stays anonymous in the published post.
func (s *Service) PublishInbox(ctx context.Context, instanceID string, actorID int64, messageID string, channelIDs []string) (domain.Publication, error) {
	if _, err := s.Actor(instanceID, actorID, domain.PermInbox); err != nil {
		return domain.Publication{}, err
	}
	msg, err := s.Store.InboxMessage(instanceID, messageID)
	if err != nil {
		return domain.Publication{}, err
	}
	content, err := s.CreateContent(ctx, instanceID, actorID, domain.Content{
		Text: msg.Text, Media: msg.Media})
	if err != nil {
		return domain.Publication{}, err
	}
	pub, err := s.Publish(ctx, instanceID, actorID, PublishRequest{
		ContentID: content.ID, ChannelIDs: channelIDs, Source: "inbox",
		IdempotencyKey: fmt.Sprintf("inbox:%s", messageID)})
	if err != nil {
		return domain.Publication{}, err
	}
	msg.State = "published"
	_ = s.Store.PutInbox(msg)
	s.audit(instanceID, actorID, "inbox.publish", messageID)
	return pub, nil
}

// BlockInboxSender blocks whoever sent a message, without revealing them.
func (s *Service) BlockInboxSender(instanceID string, actorID int64, messageID string) error {
	if _, err := s.Actor(instanceID, actorID, domain.PermInbox); err != nil {
		return err
	}
	msg, err := s.Store.InboxMessage(instanceID, messageID)
	if err != nil {
		return err
	}
	s.Store.BlockSender(instanceID, msg.SenderHash)
	msg.State = "blocked"
	if err := s.Store.PutInbox(msg); err != nil {
		return err
	}
	s.audit(instanceID, actorID, "inbox.block", messageID)
	return nil
}
