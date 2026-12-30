package poster

import (
	"context"
	"strings"

	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/memberbot/internal/store"
)

// capScope names one stored fact: text entities and button icons are apart.
func capScope(t posterv1.Target, icon bool) string {
	name := "groups"
	if t == posterv1.Channel {
		name = "channels"
	}
	if icon {
		name += "_icon"
	}
	return name
}

func capOf(caps map[string]store.Cap, t posterv1.Target, icon bool) posterv1.Capability {
	if c, ok := caps[capScope(t, icon)]; ok {
		return posterv1.Capability(c.Value)
	}
	return posterv1.Unknown
}

// sent is what was asked of Telegram, to compare with what it kept.
type sent struct {
	text  bool // custom emoji entities in the text or caption
	icons bool // custom emoji icons on buttons
}

// outcome compares Telegram's returned message with what was sent. Telegram
// drops either kind without an error.
func outcome(asked sent, m tg.Message) (text, icon posterv1.Emoji) {
	text, icon = posterv1.EmojiNone, posterv1.EmojiNone
	if asked.text {
		text = keptOr(hasCustom(m.Entities) || hasCustom(m.CaptionEntities))
	}
	if asked.icons {
		icon = keptOr(hasIcon(m.ReplyMarkup))
	}
	return text, icon
}

func keptOr(ok bool) posterv1.Emoji {
	if ok {
		return posterv1.EmojiKept
	}
	return posterv1.EmojiDropped
}

func hasCustom(es []tg.MessageEntity) bool {
	for _, e := range es {
		if e.Type == posterv1.CustomEmojiType {
			return true
		}
	}
	return false
}

func hasIcon(kb *tg.InlineKeyboardMarkup) bool {
	if kb == nil {
		return false
	}
	for _, row := range kb.InlineKeyboard {
		for _, b := range row {
			if b.IconCustomEmojiID != "" {
				return true
			}
		}
	}
	return false
}

// learn records what a real answer proved about a bot.
func (s *Service) learn(ctx context.Context, bot int64, chatType string, text, icon posterv1.Emoji) {
	t := scope(chatType)
	for _, f := range []struct {
		got    posterv1.Emoji
		isIcon bool
	}{{text, false}, {icon, true}} {
		if f.got != posterv1.EmojiKept && f.got != posterv1.EmojiDropped {
			continue
		}
		value := posterv1.No
		if f.got == posterv1.EmojiKept {
			value = posterv1.Yes
		}
		if err := s.Store.SaveCap(ctx, bot, capScope(t, f.isIcon), string(value), s.Now()); err != nil {
			s.Log.Warn("saving a capability", "bot", bot, "err", err)
		}
	}
}

// iconRefused is an answer that the icons themselves were refused.
func iconRefused(err error) bool {
	d := strings.ToLower(err.Error())
	return strings.Contains(d, "custom_emoji") || strings.Contains(d, "custom emoji") || strings.Contains(d, "icon")
}
