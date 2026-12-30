// Package sendplan carries a rendered delivery (code.Rendered) to Telegram.
//
// It is shared by the bot (a user redeems a code) and the panel (preview in a
// channel), so a file looks the same wherever it is sent: same albums, same
// caption entities, same protect_content, same cover.
package sendplan

import (
	"context"
	"errors"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// Telegram is the part of the Bot API a delivery needs. *tg.Client has it.
type Telegram interface {
	SendFileOpts(ctx context.Context, chatID int64, kind, fileID, caption string, o tg.SendOpts) (tg.Message, error)
	SendMessageOpts(ctx context.Context, chatID int64, text string, o tg.SendOpts) (tg.Message, error)
	SendMediaGroupExt(ctx context.Context, chatID int64, media []tg.InputMediaExt, protect bool) ([]tg.Message, error)
}

// Fallback is asked when one item could not be sent. It returns the message
// it delivered some other way (a copy from the storage channel), or false.
type Fallback func(ctx context.Context, it code.Item, err error) (tg.Message, bool)

// Result is what a send did. IDs are every message that reached the chat,
// including those sent before a failure. Err is nil when everything went out.
type Result struct {
	IDs []int64
	Err error
}

// Send delivers the plans in order, then the trailer.
//
// An album that Telegram refuses is retried one item at a time, so one dead
// file_id costs one item (and gets its fallback) rather than the whole album.
// A refusal that retrying cannot fix (the user blocked the bot, a rate limit)
// stops immediately.
func Send(ctx context.Context, t Telegram, chat int64, r code.Rendered, fb Fallback) Result {
	var res Result
	for _, p := range r.Plans {
		if p.Album {
			msgs, err := t.SendMediaGroupExt(ctx, chat, media(p), r.Protect)
			if err == nil {
				for _, m := range msgs {
					res.IDs = append(res.IDs, m.MessageID)
				}
				continue
			}
			if stops(err) {
				res.Err = err
				return res
			}
			// fall through: one by one
		}
		for _, it := range p.Items {
			if it.Kind == code.KindLink {
				m, err := sendLink(ctx, t, chat, it, r.Protect)
				if err != nil {
					res.Err = err
					return res
				}
				res.IDs = append(res.IDs, m.MessageID)
				continue
			}
			m, err := t.SendFileOpts(ctx, chat, string(it.Kind), it.FileID, it.Caption, opts(it, r.Protect))
			if err != nil && fb != nil && !stops(err) {
				if fm, ok := fb(ctx, it.Src, err); ok {
					m, err = fm, nil
				}
			}
			if err != nil {
				res.Err = err
				return res
			}
			res.IDs = append(res.IDs, m.MessageID)
		}
	}
	if r.Trailer != "" {
		m, err := t.SendMessageOpts(ctx, chat, r.Trailer, tg.SendOpts{ProtectContent: r.Protect})
		if err != nil {
			res.Err = err
			return res
		}
		res.IDs = append(res.IDs, m.MessageID)
	}
	return res
}

// LinkText is the message a link item sends when it has no caption: a message
// cannot be empty.
const LinkText = "🔗"

// sendLink sends a link item: its caption (or a link emoji) with one URL
// button, protected like any other message of the code.
func sendLink(ctx context.Context, t Telegram, chat int64, it code.PlanItem, protect bool) (tg.Message, error) {
	text := it.Caption
	if text == "" {
		text = LinkText
	}
	return t.SendMessageOpts(ctx, chat, text, tg.SendOpts{
		CaptionEntities: entities(it.Entities),
		ProtectContent:  protect,
		ReplyMarkup: &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{{
			{Text: it.Link.Text, URL: it.Link.URL},
		}}},
	})
}

// stops reports an error that sending the next thing would only repeat.
func stops(err error) bool {
	var api *tg.APIError
	return errors.As(err, &api) && (api.IsBlocked() || api.IsTooManyRequests())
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

func opts(it code.PlanItem, protect bool) tg.SendOpts {
	return tg.SendOpts{
		CaptionEntities:  entities(it.Entities),
		ProtectContent:   protect,
		ShowCaptionAbove: it.CaptionAbove,
		Cover:            it.Cover,
	}
}

func media(p code.Plan) []tg.InputMediaExt {
	out := make([]tg.InputMediaExt, len(p.Items))
	for i, it := range p.Items {
		m := tg.InputMediaExt{
			Type: string(it.Kind), Media: it.FileID, Caption: it.Caption,
			CaptionEntities: entities(it.Entities), Cover: it.Cover,
		}
		// Only photo and video take show_caption_above_media in a group.
		m.ShowCaptionAbove = it.CaptionAbove && (it.Kind == code.KindPhoto || it.Kind == code.KindVideo)
		out[i] = m
	}
	return out
}

// PreviewResult is one chat's outcome.
type PreviewResult struct {
	Chat int64
	Err  error
}

// Preview sends a code to each chat, without the signature. One chat failing
// (the bot is not an admin there) does not stop the others.
func Preview(ctx context.Context, t Telegram, chats []int64, c code.Code, s code.DeliverySettings, fingerprint string) []PreviewResult {
	r := code.Render(code.RenderInput{Code: c, Settings: s, Fingerprint: fingerprint, NoSignature: true})
	out := make([]PreviewResult, 0, len(chats))
	for _, chat := range chats {
		res := Send(ctx, t, chat, r, nil)
		out = append(out, PreviewResult{Chat: chat, Err: res.Err})
	}
	return out
}
