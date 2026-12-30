package poster

import (
	"bytes"
	"context"
	"sync"

	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

// fileIDs remembers each bot's own file id of a file it uploaded, so a banner
// that repeats is uploaded once. A file id never crosses bots.
type fileIDs struct {
	mu sync.Mutex
	m  map[fileKey]string
}

type fileKey struct {
	bot int64
	id  string
}

const maxFileIDs = 5000

func (f *fileIDs) get(bot int64, id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.m[fileKey{bot, id}]
}

func (f *fileIDs) put(bot int64, id, fileID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.m == nil || len(f.m) >= maxFileIDs {
		f.m = map[fileKey]string{}
	}
	f.m[fileKey{bot, id}] = fileID
}

func entities(c posterv1.Content) []tg.MessageEntity {
	out := make([]tg.MessageEntity, len(c.Entities))
	for i, e := range c.Entities {
		out[i] = tg.MessageEntity{Type: e.Type, Offset: e.Offset, Length: e.Length, URL: e.URL, Language: e.Language,
			CustomEmojiID: e.CustomEmojiID}
	}
	return out
}

// keyboard is the buttons, without their icons when icons is false.
func keyboard(rows [][]posterv1.Button, icons bool) *tg.InlineKeyboardMarkup {
	if len(rows) == 0 {
		return nil
	}
	kb := &tg.InlineKeyboardMarkup{}
	for _, row := range rows {
		var line []tg.InlineKeyboardButton
		for _, b := range row {
			btn := tg.InlineKeyboardButton{Text: b.Text, URL: b.URL, Style: b.Style}
			if icons {
				btn.IconCustomEmojiID = b.IconEmojiID
			}
			line = append(line, btn)
		}
		kb.InlineKeyboard = append(kb.InlineKeyboard, line)
	}
	return kb
}

func asked(c posterv1.Content, icons bool) sent {
	var s sent
	for _, e := range c.Entities {
		s.text = s.text || e.Type == posterv1.CustomEmojiType
	}
	for _, row := range c.Buttons {
		for _, b := range row {
			s.icons = s.icons || icons && b.IconEmojiID != ""
		}
	}
	return s
}

// transmit sends one message with one bot. A file is uploaded from the
// instance's chunks the first time, and by the bot's own file id after.
func (s *Service) transmit(ctx context.Context, b Bot, instance string, chat int64, c posterv1.Content, replyTo int64, icons bool) (tg.Message, error) {
	o := tg.SendOpts{CaptionEntities: entities(c), ReplyMarkup: keyboard(c.Buttons, icons), ReplyTo: replyTo}
	if c.Media == nil {
		return b.TG.SendMessageOpts(ctx, chat, c.Text, o)
	}
	cacheID := instance + "/" + c.Media.ID
	if fid := s.files.get(b.ID, cacheID); fid != "" {
		return b.TG.SendFileOpts(ctx, chat, c.Media.Kind, fid, c.Text, o)
	}
	data, err := s.media.get(instance, *c.Media)
	if err != nil {
		return tg.Message{}, err
	}
	m, err := b.TG.SendUpload(ctx, chat, tg.Upload{Kind: c.Media.Kind, Name: fileName(c.Media.Kind), Caption: c.Text,
		Content: bytes.NewReader(data), Opts: o})
	if err == nil {
		if fid := fileIDOf(m); fid != "" {
			s.files.put(b.ID, cacheID, fid)
		}
	}
	return m, err
}

func fileName(kind string) string {
	switch kind {
	case posterv1.KindPhoto:
		return "banner.jpg"
	case posterv1.KindVideo, posterv1.KindAnimation:
		return "banner.mp4"
	}
	return "banner.bin"
}

func fileIDOf(m tg.Message) string {
	switch {
	case len(m.Photo) > 0:
		return m.Photo[len(m.Photo)-1].FileID
	case m.Video != nil:
		return m.Video.FileID
	case m.Animation != nil:
		return m.Animation.FileID
	case m.Document != nil:
		return m.Document.FileID
	}
	return ""
}
