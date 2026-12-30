package poster

import (
	"context"
	"errors"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

// The custom emoji of the Bot API's own formatting example; every account may
// see it.
const (
	testEmojiID = "5368324170671202286"
	testEmoji   = "👍"
)

// testPost carries one custom emoji in the text and one on a button.
func testPost(text string) (string, tg.SendOpts) {
	out := testEmoji
	if text != "" {
		out += " " + text
	}
	return out, tg.SendOpts{
		CaptionEntities: []tg.MessageEntity{{Type: posterv1.CustomEmojiType, Offset: 0, Length: 2, CustomEmojiID: testEmojiID}},
		ReplyMarkup: &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{{{Text: "Telegram",
			URL: "https://telegram.org", IconCustomEmojiID: testEmojiID}}}},
	}
}

// welcome answers a plain Start and learns the group capability from the same
// message, so no extra one is sent.
func (s *Service) welcome(ctx context.Context, b Bot, user int64) {
	text, opts := testPost(phrase("welcome"))
	m, err := b.TG.SendMessageOpts(ctx, user, text, opts)
	var api *tg.APIError
	if errors.As(err, &api) && api.Code == 400 && iconRefused(err) {
		opts.ReplyMarkup = nil
		m, err = b.TG.SendMessageOpts(ctx, user, text, opts)
		s.learn(ctx, b.ID, "private", posterv1.EmojiNone, posterv1.EmojiDropped)
		if err == nil {
			text, _ := outcome(sent{text: true}, m)
			s.learn(ctx, b.ID, "private", text, posterv1.EmojiNone)
		}
		return
	}
	if err != nil {
		s.Log.Info("welcoming a person", "err", err)
		return
	}
	got, icon := outcome(sent{text: true, icons: true}, m)
	s.learn(ctx, b.ID, "private", got, icon)
}

// testIn posts the test message in chat, reads what survived and deletes it.
func (s *Service) testIn(ctx context.Context, b Bot, chat int64, chatType string) error {
	text, opts := testPost("")
	m, err := b.TG.SendMessageOpts(ctx, chat, text, opts)
	if err != nil {
		return err
	}
	got, icon := outcome(sent{text: true, icons: true}, m)
	s.learn(ctx, b.ID, chatType, got, icon)
	if err := b.TG.DeleteMessage(ctx, chat, m.MessageID); err != nil {
		s.Log.Warn("deleting a test message", "chat", chat, "err", err)
	}
	return nil
}

// Probe checks again what a helper may send, for the operator: in their own
// private chat, and in a channel they administer. It returns why a part could
// not be checked ("" when it was).
func (s *Service) Probe(ctx context.Context, b Bot, operator int64) (groups, channels string) {
	started, err := s.Store.HasStarted(ctx, b.ID, operator)
	switch {
	case err != nil || !started:
		groups = memberv1.ProbeNeedsStart
	case s.testIn(ctx, b, operator, "private") != nil:
		groups = memberv1.ProbeRefused
	}
	return groups, s.probeChannel(ctx, b, operator)
}

func (s *Service) probeChannel(ctx context.Context, b Bot, operator int64) string {
	chats, err := s.Store.BotChats(ctx, b.ID)
	if err != nil {
		return memberv1.ProbeRefused
	}
	for _, c := range chats {
		if c.Type != "channel" || !c.CanPost {
			continue
		}
		st, err := look(ctx, b, c.ID, operator)
		if err != nil || !st.ownerAdmin || !st.botCanPost {
			continue // only a channel the operator administers
		}
		if s.testIn(ctx, b, c.ID, "channel") != nil {
			return memberv1.ProbeRefused
		}
		return ""
	}
	return memberv1.ProbeNeedsChannel
}
